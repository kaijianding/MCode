package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"mcode/internal/config"
	"mcode/internal/kanban"
	"mcode/internal/locale"
	"mcode/internal/mcp"
	"mcode/internal/openartifact"
	"mcode/internal/openartifact/noderuntime"
	"mcode/internal/providers/loginenv"
	"mcode/internal/remote/wire"
)

const openArtifactCallTimeout = 30 * time.Second

// errOpenArtifactStopped 表示功能未启用或已关闭，等待启动的调用方据此返回。
var errOpenArtifactStopped = fmt.Errorf("openartifact: 功能未启用或已关闭: %w", openartifact.ErrNotReady)

type openArtifactState struct {
	mu          sync.Mutex
	bridge      *openartifact.Bridge
	startCancel context.CancelFunc
	starting    bool
	// done 在 starting 期间非空，本次启动结束（就绪、失败或被 stop）时关闭，供等待方阻塞。
	done chan struct{}
	// active 表示功能已启用（activate 后、stop 前）；未启用时不得懒启动桥接进程。
	active         bool
	closed         bool
	gen            uint64
	err            error
	skill          string
	toolNames      []string
	removeListener func()
	// removeObserver 注销挂在 StreamHub 上的线程运行状态观察者。
	removeObserver func()
	// version 是当前有效的 @open-artifact/cli 版本；为空时按内置版本处理。
	version string
	// updateMu 串行化手动更新。
	updateMu sync.Mutex
	// enabled 是内存里的 cfg.OpenArtifact.Enabled：启动与 activate 时按配置同步，设置页修改后更新，界面渲染时直接读，不碰文件。
	enabled atomic.Bool

	// statusMu 保护以下三张表：running 记线程最近一次观察到的运行态（缺省即空闲），
	// pendingStatus 是待上报的最新状态，statusBusy 标记该线程已有后台上报循环，保证同一线程按序上报。
	statusMu      sync.Mutex
	running       map[string]bool
	pendingStatus map[string]string
	statusBusy    map[string]bool

	// theme 是界面最近一次上报的主题；themeMu 串行化「读取已保存主题并下发」，避免快速切换时旧值覆盖新值。
	theme   openArtifactTheme
	themeMu sync.Mutex

	// 以下字段是测试缝，生产环境为空。
	wakeBackend    openArtifactWakeBackend
	openExternal   func(url string) error
	commandFactory func(ctx context.Context) (*exec.Cmd, error)
	detectNode     func(ctx context.Context, runtimesDir string) noderuntime.Status
	latestVersion  func(ctx context.Context, nodeBinDir string, env []string) (string, error)
}

// finishStartLocked 结束本次启动并唤醒所有等待方；调用方必须持有 mu。
func (s *openArtifactState) finishStartLocked() {
	s.starting = false
	if s.done != nil {
		close(s.done)
		s.done = nil
	}
}

type openArtifactTheme struct {
	set    bool
	dark   bool
	accent string
}

type openArtifactHost struct {
	app *App
}

func (h openArtifactHost) DeliverWake(req openartifact.WakeRequest) (string, error) {
	if h.app == nil {
		return "", errors.New(locale.T("appOpenArtifactAppUnavailable"))
	}
	return h.app.deliverOpenArtifactWake(context.Background(), req)
}

func (h openArtifactHost) OpenURL(threadID, targetURL string) bool {
	if h.app == nil {
		return false
	}
	return h.app.openOpenArtifactURL(threadID, targetURL)
}

func (h openArtifactHost) OpenExternal(targetURL string) bool {
	if h.app == nil {
		return false
	}
	open := h.app.oa.openExternal
	if open == nil {
		open = mygo.Shell.OpenExternal
	}
	if err := open(targetURL); err != nil {
		log.Printf("openartifact: 打开系统浏览器失败: %v", err)
		return false
	}
	return true
}

func (a *App) openArtifactRuntimesDir() string {
	if strings.TrimSpace(a.dataDir) == "" {
		return ""
	}
	return filepath.Join(a.dataDir, "runtimes")
}

// OpenArtifactNodeStatus 探测并返回可用于 open-artifact 的 Node.js 运行时状态。
func (a *App) OpenArtifactNodeStatus(ctx context.Context) noderuntime.Status {
	if ctx == nil {
		ctx = context.Background()
	}
	return noderuntime.Detect(ctx, a.openArtifactRuntimesDir())
}

// DownloadOpenArtifactNode 下载并校验托管的 Node.js LTS 运行时到数据目录。
func (a *App) DownloadOpenArtifactNode(ctx context.Context, progress func(done, total int64)) (noderuntime.Status, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	runtimesDir := a.openArtifactRuntimesDir()
	if runtimesDir == "" {
		return noderuntime.Status{}, errors.New(locale.T("appOpenArtifactDataDirMissing"))
	}
	return noderuntime.Download(ctx, runtimesDir, progress)
}

// SetOpenArtifactEnabled 保存 open-artifact 启用配置，并立即启动或关闭桥接。
func (a *App) SetOpenArtifactEnabled(enabled bool) error {
	if strings.TrimSpace(a.dataDir) == "" {
		return errors.New(locale.T("appOpenArtifactDataDirMissing"))
	}
	var snapshot config.Config
	if err := config.Update(a.dataDir, func(cfg *config.Config) error {
		cfg.OpenArtifact.Enabled = enabled
		snapshot = *cfg
		return nil
	}); err != nil {
		return err
	}
	if a.client != nil {
		a.client.notifyConfigChanged()
	}
	if enabled {
		a.activateOpenArtifact(snapshot)
	} else {
		a.stopOpenArtifact()
	}
	a.oa.enabled.Store(enabled)
	if fn := a.OnOpenArtifactEnabledChanged; fn != nil {
		fn()
	}
	return nil
}

// OpenArtifactEnabled 返回 OpenArtifact 是否启用；读内存里已加载的配置，不读文件，可在渲染时调用。
func (a *App) OpenArtifactEnabled() bool {
	return a.oa.enabled.Load()
}

// SetOpenArtifactPrewarm 保存「启动时预热」开关；开启且功能已启用时立即后台预热。
// 关闭预热不会终止正在运行的进程。
func (a *App) SetOpenArtifactPrewarm(enabled bool) error {
	if strings.TrimSpace(a.dataDir) == "" {
		return errors.New(locale.T("appOpenArtifactDataDirMissing"))
	}
	var featureOn bool
	if err := config.Update(a.dataDir, func(cfg *config.Config) error {
		cfg.OpenArtifact.Prewarm = enabled
		featureOn = cfg.OpenArtifact.Enabled
		return nil
	}); err != nil {
		return err
	}
	if a.client != nil {
		a.client.notifyConfigChanged()
	}
	if enabled && featureOn {
		a.startOpenArtifact()
	}
	return nil
}

// OpenArtifactVersion 返回当前有效的 @open-artifact/cli 版本。
func (a *App) OpenArtifactVersion() string {
	a.oa.mu.Lock()
	defer a.oa.mu.Unlock()
	return a.openArtifactVersionLocked()
}

// OpenArtifactStarting 返回桥接进程当前是否正在启动。
func (a *App) OpenArtifactStarting() bool {
	a.oa.mu.Lock()
	defer a.oa.mu.Unlock()
	return a.oa.starting
}

func (a *App) openArtifactVersionLocked() string {
	if a.oa.version == "" {
		return openartifact.CLIVersion
	}
	return a.oa.version
}

// openArtifactCachePath 返回工具定义与 skill 的缓存文件路径；数据目录为空时返回空串。
func (a *App) openArtifactCachePath() string {
	if strings.TrimSpace(a.dataDir) == "" {
		return ""
	}
	return filepath.Join(a.dataDir, "open-artifact", "cache.json")
}

// activateOpenArtifact 按配置同步有效版本，并在功能启用时激活：
// 有当前版本的有效缓存就直接用缓存注册工具与 skill，不启动进程（Prewarm 开启时再后台预热）；
// 没有有效缓存时启动进程，以填充缓存。
func (a *App) activateOpenArtifact(cfg config.Config) {
	a.oa.enabled.Store(cfg.OpenArtifact.Enabled)
	version := openartifact.EffectiveCLIVersion(cfg.OpenArtifact.Version)
	var cache openartifact.Cache
	cacheOK := false
	if cfg.OpenArtifact.Enabled {
		if path := a.openArtifactCachePath(); path != "" {
			if c, ok := openartifact.LoadCache(path); ok && c.Version == version && len(c.Tools) > 0 {
				cache, cacheOK = c, true
			}
		}
	}

	a.oa.mu.Lock()
	defer a.oa.mu.Unlock()
	if a.oa.closed {
		return
	}
	a.oa.version = version
	if !cfg.OpenArtifact.Enabled {
		return
	}
	a.oa.active = true
	if cacheOK {
		a.unregisterOpenArtifactToolsLocked()
		a.oa.toolNames = a.registerOpenArtifactToolsLocked(cache.Tools)
		a.oa.skill = cache.Skill
	}
	if !cacheOK || cfg.OpenArtifact.Prewarm {
		a.beginOpenArtifactStartLocked()
	}
}

// UpdateOpenArtifact 查询 npm 上的最新 @open-artifact/cli 版本；更新的话切换过去并重启桥接。
// 新版本启动失败时回退配置并按旧版本重新激活。等待上限由 ctx 决定。
func (a *App) UpdateOpenArtifact(ctx context.Context) (version string, updated bool, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(a.dataDir) == "" {
		return "", false, errors.New(locale.T("appOpenArtifactDataDirMissing"))
	}
	a.oa.updateMu.Lock()
	defer a.oa.updateMu.Unlock()

	current := a.OpenArtifactVersion()
	st := a.detectOpenArtifactNode(ctx, a.openArtifactRuntimesDir())
	if !st.OK {
		return current, false, errors.New(locale.T("appOpenArtifactNodeMissing", "version", noderuntime.MinVersion))
	}
	query := a.oa.latestVersion
	if query == nil {
		query = openartifact.LatestCLIVersion
	}
	latest, err := query(ctx, noderuntime.BinDir(st), loginenv.Environ())
	if err != nil {
		return current, false, err
	}
	if !openartifact.IsNewerVersion(latest, current) {
		return current, false, nil
	}

	var snapshot config.Config
	var prevConfigured string // 回退用：配置里原本的版本，可能为空
	if err := config.Update(a.dataDir, func(cfg *config.Config) error {
		prevConfigured = cfg.OpenArtifact.Version
		cfg.OpenArtifact.Version = latest
		snapshot = *cfg
		return nil
	}); err != nil {
		return current, false, err
	}
	if a.client != nil {
		a.client.notifyConfigChanged()
	}
	a.stopOpenArtifact()
	a.activateOpenArtifact(snapshot)
	if !snapshot.OpenArtifact.Enabled {
		return latest, true, nil
	}
	if _, startErr := a.ensureOpenArtifactBridge(ctx); startErr != nil {
		var restored config.Config
		if revertErr := config.Update(a.dataDir, func(cfg *config.Config) error {
			// 用户在等待期间改过版本时不覆盖。
			if cfg.OpenArtifact.Version == latest {
				cfg.OpenArtifact.Version = prevConfigured
			}
			restored = *cfg
			return nil
		}); revertErr != nil {
			log.Printf("openartifact: 回退版本配置失败: %v", revertErr)
			restored = snapshot
			restored.OpenArtifact.Version = prevConfigured
		}
		if a.client != nil {
			a.client.notifyConfigChanged()
		}
		a.stopOpenArtifact()
		a.activateOpenArtifact(restored)
		return current, false, fmt.Errorf("%s: %w", locale.T("appOpenArtifactUpdateFailed", "latest", latest, "current", current), startErr)
	}
	return latest, true, nil
}

// OpenArtifactState 返回 open-artifact 桥接当前是否就绪以及最近一次启动错误。
func (a *App) OpenArtifactState() (ready bool, err error) {
	a.oa.mu.Lock()
	bridge := a.oa.bridge
	lastErr := a.oa.err
	a.oa.mu.Unlock()
	if bridge != nil && bridge.Ready() {
		return true, lastErr
	}
	return false, lastErr
}

// OpenArtifactList 返回与 cwd 相关的作品，按更新时间降序；cwd 为空时返回全部。
func (a *App) OpenArtifactList(ctx context.Context, cwd string) ([]openartifact.ArtifactSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	bridge, err := a.ensureOpenArtifactBridge(ctx)
	if err != nil {
		return nil, err
	}
	items, err := bridge.ListArtifacts(ctx)
	if err != nil {
		return nil, err
	}
	return openartifact.FilterArtifactsForWorkspace(items, cwd), nil
}

// OpenArtifactOpen 在会话所在窗口的右侧浏览器新标签页打开一个作品。
func (a *App) OpenArtifactOpen(ctx context.Context, threadID, artifactID string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	bridge, err := a.ensureOpenArtifactBridge(ctx)
	if err != nil {
		return err
	}
	target, err := bridge.ViewOpen(ctx, artifactID)
	if err != nil {
		return err
	}
	open := a.OpenPreviewNewTab
	if open == nil {
		return errors.New(locale.T("appOpenArtifactPreviewUnavailable"))
	}
	return open(threadID, target)
}

// SetOpenArtifactTheme 保存界面主题（accentHex 为 #rrggbb 或空）；桥接就绪时立即下发，
// 桥接稍后启动或重启时在启动流程里下发。失败只记日志。
func (a *App) SetOpenArtifactTheme(dark bool, accentHex string) {
	a.oa.mu.Lock()
	if a.oa.closed {
		a.oa.mu.Unlock()
		return
	}
	a.oa.theme = openArtifactTheme{set: true, dark: dark, accent: accentHex}
	bridge := a.oa.bridge
	a.oa.mu.Unlock()
	if bridge == nil || !bridge.Ready() {
		return
	}
	go a.applyOpenArtifactTheme(bridge)
}

// applyOpenArtifactTheme 把已保存的主题下发给桥接；没有保存过主题时不做事。
func (a *App) applyOpenArtifactTheme(bridge *openartifact.Bridge) {
	a.oa.themeMu.Lock()
	defer a.oa.themeMu.Unlock()
	a.oa.mu.Lock()
	theme := a.oa.theme
	a.oa.mu.Unlock()
	if !theme.set {
		return
	}
	scheme := "light"
	if theme.dark {
		scheme = "dark"
	}
	ctx, cancel := context.WithTimeout(context.Background(), openArtifactCallTimeout)
	defer cancel()
	if err := bridge.SetTheme(ctx, scheme, theme.accent); err != nil {
		log.Printf("openartifact: 设置主题失败: %v", err)
	}
}

// ensureOpenArtifactBridge 返回就绪的桥接；没有就绪桥接时触发启动并等待本次启动结束。
// 并发调用共用同一次启动；stop、close 或 ctx 取消时立即返回错误。
func (a *App) ensureOpenArtifactBridge(ctx context.Context) (*openartifact.Bridge, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	a.oa.mu.Lock()
	if a.oa.closed || !a.oa.active {
		a.oa.mu.Unlock()
		return nil, errOpenArtifactStopped
	}
	done := a.beginOpenArtifactStartLocked()
	a.oa.mu.Unlock()

	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	a.oa.mu.Lock()
	bridge, lastErr, stopped := a.oa.bridge, a.oa.err, a.oa.closed || !a.oa.active
	a.oa.mu.Unlock()
	switch {
	case bridge != nil && bridge.Ready():
		return bridge, nil
	case stopped:
		return nil, errOpenArtifactStopped
	case lastErr != nil:
		return nil, lastErr
	default:
		return nil, openartifact.ErrNotReady
	}
}

// callOpenArtifactTool 是注册到 MCP 的工具入口：按需启动桥接后转发调用。
func (a *App) callOpenArtifactTool(ctx context.Context, threadID, cwd, name string, args json.RawMessage) (json.RawMessage, error) {
	bridge, err := a.ensureOpenArtifactBridge(ctx)
	if err != nil {
		return nil, err
	}
	return bridge.CallTool(ctx, threadID, cwd, name, args)
}

func (a *App) detectOpenArtifactNode(ctx context.Context, runtimesDir string) noderuntime.Status {
	if a.oa.detectNode != nil {
		return a.oa.detectNode(ctx, runtimesDir)
	}
	return noderuntime.Detect(ctx, runtimesDir)
}

// OpenArtifactSkill 返回给 agent 的入口 skill 正文（去掉「做新类型」一段）；未就绪时返回空串。
func (a *App) OpenArtifactSkill() string {
	return openartifact.TrimSkillForGuidance(a.openArtifactSkillRaw())
}

// openArtifactSkillRaw 返回未裁剪的入口 skill 原文，类型网格从它解析。
func (a *App) openArtifactSkillRaw() string {
	a.oa.mu.Lock()
	defer a.oa.mu.Unlock()
	if a.oa.closed {
		return ""
	}
	return a.oa.skill
}

// OpenArtifactTypes 解析并返回当前已安装的 open-artifact 交付物类型列表；未就绪时返回空切片。
func (a *App) OpenArtifactTypes() []openartifact.ArtifactType {
	if a == nil {
		return nil
	}
	return openartifact.ParseInstalledTypes(a.openArtifactSkillRaw())
}

func (a *App) startOpenArtifact() {
	a.oa.mu.Lock()
	a.beginOpenArtifactStartLocked()
	a.oa.mu.Unlock()
}

// beginOpenArtifactStartLocked 在需要时启动桥接，返回本次启动的完成通道；
// 功能未启用、已关闭或已有就绪桥接时返回 nil。调用方必须持有 mu。
func (a *App) beginOpenArtifactStartLocked() <-chan struct{} {
	if a.oa.closed || !a.oa.active {
		return nil
	}
	if a.oa.starting {
		return a.oa.done
	}
	var stale *openartifact.Bridge
	if a.oa.bridge != nil {
		if a.oa.bridge.Ready() {
			return nil
		}
		// 进程已退出的旧桥接，重启前释放。
		stale = a.oa.bridge
		a.oa.bridge = nil
	}
	if a.oa.startCancel != nil {
		a.oa.startCancel()
	}
	a.oa.gen++
	gen := a.oa.gen
	ctx, cancel := context.WithCancel(context.Background())
	a.oa.startCancel = cancel
	a.oa.starting = true
	a.oa.done = make(chan struct{})
	a.oa.err = nil
	runtimesDir := a.openArtifactRuntimesDir()
	version := a.openArtifactVersionLocked()
	done := a.oa.done

	go func() {
		if stale != nil {
			_ = stale.Close()
		}
		a.runOpenArtifactStart(ctx, cancel, gen, runtimesDir, version)
	}()
	return done
}

func (a *App) runOpenArtifactStart(ctx context.Context, cancel context.CancelFunc, gen uint64, runtimesDir, version string) {
	defer cancel()

	st := a.detectOpenArtifactNode(ctx, runtimesDir)
	if ctx.Err() != nil {
		a.finishOpenArtifactStartErr(gen, nil, nil)
		return
	}
	if !st.OK {
		err := errors.New(locale.T("appOpenArtifactNodeMissing", "version", noderuntime.MinVersion))
		log.Printf("%v", err)
		a.finishOpenArtifactStartErr(gen, nil, err)
		return
	}

	bridge := openartifact.New(openartifact.Options{
		NodeBinDir: noderuntime.BinDir(st),
		Env:        loginenv.Environ(),
		Host:       openArtifactHost{app: a},
		Logf:       log.Printf,
		// 每次事件时才读回调字段，桥接重启后仍有效。
		ArtifactsChanged: func() {
			if fn := a.OnOpenArtifactsChanged; fn != nil {
				fn()
			}
		},

		CLIVersion:     version,
		CommandFactory: a.oa.commandFactory,
	})

	a.oa.mu.Lock()
	if a.oa.gen != gen || a.oa.closed || ctx.Err() != nil {
		// gen 不同说明 stop 已收尾或新一轮启动已接手，此时不能动 starting 与 done。
		if a.oa.gen == gen {
			a.oa.finishStartLocked()
		}
		a.oa.mu.Unlock()
		return
	}
	a.oa.bridge = bridge
	a.oa.mu.Unlock()

	if err := bridge.Start(ctx); err != nil {
		log.Printf("openartifact: 启动桥接失败: %v", err)
		_ = bridge.Close()
		a.finishOpenArtifactStartErr(gen, bridge, err)
		return
	}

	a.applyOpenArtifactTheme(bridge)
	go a.attachOpenArtifactOwners(bridge)

	listCtx, listCancel := context.WithTimeout(ctx, openArtifactCallTimeout)
	tools, err := bridge.ListTools(listCtx)
	listCancel()
	if err != nil {
		log.Printf("openartifact: 获取工具列表失败: %v", err)
		_ = bridge.Close()
		a.finishOpenArtifactStartErr(gen, bridge, err)
		return
	}

	skillCtx, skillCancel := context.WithTimeout(ctx, openArtifactCallTimeout)
	skillText, skillErr := bridge.Skill(skillCtx)
	skillCancel()
	if skillErr != nil {
		log.Printf("openartifact: 获取 skill 失败: %v", skillErr)
	}

	a.applyOpenArtifactStartResult(gen, ctx.Err(), bridge, tools, skillText, skillErr)
}

func (a *App) finishOpenArtifactStartErr(gen uint64, bridge *openartifact.Bridge, err error) {
	a.oa.mu.Lock()
	defer a.oa.mu.Unlock()
	if a.oa.gen != gen {
		return
	}
	if bridge != nil && a.oa.bridge == bridge {
		a.oa.bridge = nil
	}
	if !a.oa.closed && err != nil {
		a.oa.err = err
	}
	a.oa.finishStartLocked()
}

func (a *App) applyOpenArtifactStartResult(gen uint64, ctxErr error, bridge *openartifact.Bridge, tools []openartifact.ToolDefinition, skillText string, skillErr error) {
	a.oa.mu.Lock()
	if a.oa.gen != gen || a.oa.closed || ctxErr != nil {
		if bridge != nil && a.oa.bridge == bridge {
			a.oa.bridge = nil
		}
		if a.oa.gen == gen {
			a.oa.finishStartLocked()
		}
		a.oa.mu.Unlock()
		if bridge != nil {
			_ = bridge.Close()
		}
		return
	}

	if bridge != nil {
		a.oa.bridge = bridge
	}
	// 先注销旧工具，再注册进程实际返回的工具，避免新版本移除的工具残留。
	a.unregisterOpenArtifactToolsLocked()
	a.oa.toolNames = a.registerOpenArtifactToolsLocked(tools)
	cachePath := ""
	if skillErr == nil {
		a.oa.skill = skillText
		cachePath = a.openArtifactCachePath()
	} else {
		a.oa.err = skillErr
	}
	cache := openartifact.Cache{Version: a.openArtifactVersionLocked(), Tools: tools, Skill: skillText}
	a.oa.finishStartLocked()
	a.oa.mu.Unlock()
	if cachePath != "" {
		if err := openartifact.SaveCache(cachePath, cache); err != nil {
			log.Printf("openartifact: 写入工具缓存失败: %v", err)
		}
	}
}

func (a *App) unregisterOpenArtifactToolsLocked() {
	if a.mcp != nil {
		for _, name := range a.oa.toolNames {
			a.mcp.UnregisterTool(name)
		}
	}
	a.oa.toolNames = nil
}

// registerOpenArtifactToolsLocked 注册工具；调用闭包不绑定具体桥接，调用时再按需启动。
func (a *App) registerOpenArtifactToolsLocked(tools []openartifact.ToolDefinition) []string {
	if a.mcp == nil {
		return nil
	}
	names := make([]string, 0, len(tools))
	for _, def := range tools {
		if strings.TrimSpace(def.Name) == "" {
			continue
		}
		a.mcp.RegisterTool(mcp.OpenArtifactToolDefinition(def, a.callOpenArtifactTool))
		names = append(names, def.Name)
	}
	return names
}

func (a *App) stopOpenArtifact() {
	a.stopOpenArtifactInternal(false)
}

func (a *App) closeOpenArtifact() {
	a.stopOpenArtifactInternal(true)
}

func (a *App) stopOpenArtifactInternal(closing bool) {
	a.oa.mu.Lock()
	if closing {
		a.oa.closed = true
	}
	a.oa.gen++
	cancel := a.oa.startCancel
	a.oa.startCancel = nil
	a.oa.active = false
	a.oa.finishStartLocked()
	bridge := a.oa.bridge
	a.oa.bridge = nil
	a.oa.err = nil
	a.oa.skill = ""
	toolNames := a.oa.toolNames
	a.oa.toolNames = nil
	var removeListener, removeObserver func()
	if closing {
		removeListener = a.oa.removeListener
		a.oa.removeListener = nil
		removeObserver = a.oa.removeObserver
		a.oa.removeObserver = nil
	}
	a.oa.mu.Unlock()

	if removeListener != nil {
		removeListener()
	}
	if removeObserver != nil {
		removeObserver()
	}
	if cancel != nil {
		cancel()
	}
	if a.mcp != nil {
		for _, name := range toolNames {
			a.mcp.UnregisterTool(name)
		}
	}
	if bridge != nil {
		_ = bridge.Close()
	}
}

// openArtifactWakeBackend 是作品消息投递用到的后端能力；*remote.MemoryBackend 实现它，测试可替换。
type openArtifactWakeBackend interface {
	GetThread(ctx context.Context, threadID string) (wire.ThreadSummary, error)
	ThreadWorkDir(threadID string) (string, bool)
	StartSession(ctx context.Context, req kanban.SessionRequest) (string, error)
	SendHostEvent(ctx context.Context, threadID, text string) error
	AppendNotice(threadID, text string) error
}

func (a *App) openArtifactWakeBackend() openArtifactWakeBackend {
	if a.oa.wakeBackend != nil {
		return a.oa.wakeBackend
	}
	if a.backend == nil {
		return nil
	}
	return a.backend
}

// deliverOpenArtifactWake 把作品页消息送进线程；原线程上下文很大且已冷（提示缓存失效）时，
// 改在同项目新开线程接手，返回新线程 id，daemon 据此把作品 owner 转过去。
func (a *App) deliverOpenArtifactWake(ctx context.Context, req openartifact.WakeRequest) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	be := a.openArtifactWakeBackend()
	if be == nil {
		return "", errors.New(locale.T("appOpenArtifactBackendUnavailable"))
	}
	// 取不到或已归档的线程不转交，照旧送原线程（不存在时由 SendHostEvent 报错，消息进收件箱）。
	if req.ArtifactID != "" {
		if sum, err := be.GetThread(ctx, req.ThreadID); err == nil && !sum.IsArchived && a.openArtifactShouldHandover(sum) {
			if session := a.handoverOpenArtifactWake(ctx, be, sum, req); session != "" {
				return session, nil
			}
		}
	}
	return "", be.SendHostEvent(ctx, req.ThreadID, req.Text)
}

// openArtifactShouldHandover 按设置页当前值判断；配置读不出来时不转交。
func (a *App) openArtifactShouldHandover(sum wire.ThreadSummary) bool {
	if strings.TrimSpace(a.dataDir) == "" {
		return false
	}
	cfg, err := config.Load(a.dataDir)
	if err != nil {
		return false
	}
	return shouldHandoverOpenArtifactWake(sum, time.Now(), cfg.OpenArtifact.HandoverIdleMinutes, cfg.OpenArtifact.HandoverMinContextK)
}

// shouldHandoverOpenArtifactWake：线程不在运行、上下文达到 minContextK 千 token，且距最近活动超过 idleMinutes 分钟。
// idleMinutes 为 0 表示不转交；时间解析失败按不转交处理。
func shouldHandoverOpenArtifactWake(sum wire.ThreadSummary, now time.Time, idleMinutes, minContextK int) bool {
	if idleMinutes <= 0 || sum.IsRunning || sum.ContextUsedTokens < int64(minContextK)*1000 {
		return false
	}
	last, err := time.Parse(time.RFC3339, sum.UpdatedAt)
	if err != nil {
		return false
	}
	if sum.LastUserMessageAt != nil && *sum.LastUserMessageAt != "" {
		t, err := time.Parse(time.RFC3339, *sum.LastUserMessageAt)
		if err != nil {
			return false
		}
		if t.After(last) {
			last = t
		}
	}
	return now.Sub(last) > time.Duration(idleMinutes)*time.Minute
}

// handoverOpenArtifactWake 在原线程的项目里新开线程接手消息，返回新线程 id；
// 新建或投递失败返回空串，调用方退回原线程，不丢消息。
func (a *App) handoverOpenArtifactWake(ctx context.Context, be openArtifactWakeBackend, orig wire.ThreadSummary, req openartifact.WakeRequest) string {
	title := strings.TrimSpace(req.ArtifactTitle)
	if title == "" {
		title = req.ArtifactID
	}
	origTitle := strings.TrimSpace(orig.Title)
	if origTitle == "" {
		origTitle = orig.ID
	}
	sr := kanban.SessionRequest{ProjectID: orig.ProjectID, Title: locale.T("appArtifactThreadTitle", "title", title), Provider: orig.Provider}
	sr.WorkDir, _ = be.ThreadWorkDir(orig.ID)
	if orig.Model != nil {
		sr.Model = *orig.Model
	}
	newID, err := be.StartSession(ctx, sr)
	if err != nil {
		log.Printf("openartifact: 转新会话失败，改送原会话 (%s): %v", orig.ID, err)
		return ""
	}
	intro := fmt.Sprintf("This artifact open-artifact://artifact/%s was created by session %s, and you are taking over in this new session. Call Artifact read first to inspect its current content.\n\n%s", req.ArtifactID, origTitle, req.Text)
	if err := be.SendHostEvent(ctx, newID, intro); err != nil {
		log.Printf("openartifact: 新会话投递失败，改送原会话 (%s -> %s): %v", orig.ID, newID, err)
		return ""
	}
	if err := be.AppendNotice(orig.ID, locale.T("appOpenArtifactHandoverNotice", "title", title, "chat", sr.Title)); err != nil {
		log.Printf("openartifact: 写入转交提示失败 (%s): %v", orig.ID, err)
	}
	a.registerOpenArtifactThread(newID)
	return newID
}

// registerOpenArtifactThread 经状态上报队列让 daemon 登记新线程（附着并上报当前运行态），与观察者的上报按序合并。
func (a *App) registerOpenArtifactThread(threadID string) {
	s := &a.oa
	s.statusMu.Lock()
	status := "idle"
	if s.running[threadID] {
		status = "running"
	}
	start := s.queueStatusLocked(threadID, status)
	s.statusMu.Unlock()
	if start {
		go a.drainOpenArtifactStatus(threadID)
	}
}

// queueStatusLocked 记下线程待上报的最新状态；返回 true 表示调用方要启动上报循环。调用方须持有 statusMu。
func (s *openArtifactState) queueStatusLocked(threadID, status string) bool {
	if s.pendingStatus == nil {
		s.pendingStatus = make(map[string]string)
		s.statusBusy = make(map[string]bool)
	}
	s.pendingStatus[threadID] = status
	start := !s.statusBusy[threadID]
	s.statusBusy[threadID] = true
	return start
}

func (a *App) openOpenArtifactURL(threadID, targetURL string) bool {
	fn := a.OpenPreviewNewTab
	if fn == nil {
		return false
	}
	if err := fn(threadID, targetURL); err != nil {
		log.Printf("openartifact: 打开预览标签页失败 (%s): %v", threadID, err)
		return false
	}
	return true
}

func (a *App) handleOpenArtifactThreadsChanged(tc wire.ThreadsChanged) {
	seen := make(map[string]bool)
	for _, th := range tc.Threads {
		if th.IsArchived && th.ID != "" && !seen[th.ID] {
			seen[th.ID] = true
			a.detachOpenArtifactThread(th.ID)
		}
	}
	for _, id := range tc.RemovedThreadIDs {
		if id != "" && !seen[id] {
			seen[id] = true
			a.detachOpenArtifactThread(id)
		}
	}
}

func (a *App) detachOpenArtifactThread(threadID string) {
	threadID = strings.TrimSpace(threadID)
	if threadID == "" {
		return
	}
	a.oa.mu.Lock()
	bridge := a.oa.bridge
	closed := a.oa.closed
	a.oa.mu.Unlock()
	if closed || bridge == nil || !bridge.Ready() {
		return
	}
	go func(b *openartifact.Bridge, tid string) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := b.Detach(ctx, tid); err != nil && !errors.Is(err, openartifact.ErrNotReady) {
			log.Printf("openartifact: detach 会话失败 (%s): %v", tid, err)
		}
	}(bridge, threadID)
}

// observeOpenArtifactThread 是 StreamHub 观察者：线程运行态真正切换时，把 running / idle 上报给 daemon，
// daemon 才会把会话当作在线并立即投递消息。必须立即返回，上报在后台按线程串行进行。
func (a *App) observeOpenArtifactThread(_ string, method string, params any) {
	if method != "thread.summary" {
		return
	}
	sum, ok := params.(wire.ThreadSummary)
	if !ok || sum.ID == "" {
		return
	}
	status := "idle"
	if sum.IsRunning {
		status = "running"
	}

	s := &a.oa
	s.statusMu.Lock()
	if s.running[sum.ID] == sum.IsRunning {
		s.statusMu.Unlock()
		return
	}
	if s.running == nil {
		s.running = make(map[string]bool)
	}
	if sum.IsRunning {
		s.running[sum.ID] = true
	} else {
		delete(s.running, sum.ID) // 缺省即空闲，表不会随线程数增长
	}
	start := s.queueStatusLocked(sum.ID, status)
	s.statusMu.Unlock()

	if start {
		go a.drainOpenArtifactStatus(sum.ID)
	}
}

// drainOpenArtifactStatus 逐个上报该线程待发的最新状态，直到没有新的为止；期间的中间状态被合并。
func (a *App) drainOpenArtifactStatus(threadID string) {
	s := &a.oa
	for {
		s.statusMu.Lock()
		status, ok := s.pendingStatus[threadID]
		if !ok {
			delete(s.statusBusy, threadID)
			s.statusMu.Unlock()
			return
		}
		delete(s.pendingStatus, threadID)
		s.statusMu.Unlock()
		a.reportOpenArtifactStatus(threadID, status)
	}
}

// reportOpenArtifactStatus 只在桥接已存在且就绪时上报，不会为此启动桥接。
func (a *App) reportOpenArtifactStatus(threadID, status string) {
	a.oa.mu.Lock()
	bridge, closed := a.oa.bridge, a.oa.closed
	a.oa.mu.Unlock()
	if closed || bridge == nil || !bridge.Ready() || a.backend == nil {
		return
	}
	cwd, ok := a.backend.ThreadWorkDir(threadID)
	if !ok || cwd == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := bridge.SetSessionStatus(ctx, threadID, cwd, status); err != nil && !errors.Is(err, openartifact.ErrNotReady) {
		log.Printf("openartifact: 上报会话状态失败 (%s, %s): %v", threadID, status, err)
	}
}

// attachOpenArtifactOwners 在桥接就绪后把 owner 为 mcode 且对应线程仍存在的历史作品会话登记到 daemon；
// 运行态读 statusMu 保护的 running 表（缺省即 idle），避免历史作品在作品页显示离线。
func (a *App) attachOpenArtifactOwners(bridge *openartifact.Bridge) {
	if a == nil || bridge == nil || !bridge.Ready() || a.backend == nil {
		return
	}
	a.oa.mu.Lock()
	closed := a.oa.closed
	a.oa.mu.Unlock()
	if closed {
		return
	}

	listCtx, cancel := context.WithTimeout(context.Background(), openArtifactCallTimeout)
	items, err := bridge.ListArtifacts(listCtx)
	cancel()
	if err != nil {
		if !errors.Is(err, openartifact.ErrNotReady) {
			log.Printf("openartifact: 读取作品列表失败: %v", err)
		}
		return
	}

	seen := make(map[string]bool)
	for _, it := range items {
		session := strings.TrimSpace(it.OwnerSession)
		if it.OwnerHarness != "mcode" || session == "" || seen[session] {
			continue
		}
		seen[session] = true

		a.oa.mu.Lock()
		closed = a.oa.closed
		curBridge := a.oa.bridge
		a.oa.mu.Unlock()
		if closed || (curBridge != nil && curBridge != bridge) || !bridge.Ready() {
			return
		}

		cwd, ok := a.backend.ThreadWorkDir(session)
		if !ok || cwd == "" {
			continue
		}
		a.oa.statusMu.Lock()
		running := a.oa.running[session]
		a.oa.statusMu.Unlock()
		status := "idle"
		if running {
			status = "running"
		}

		callCtx, callCancel := context.WithTimeout(context.Background(), openArtifactCallTimeout)
		err := bridge.SetSessionStatus(callCtx, session, cwd, status)
		callCancel()
		if err != nil {
			if errors.Is(err, openartifact.ErrNotReady) {
				return
			}
			log.Printf("openartifact: 登记作品会话状态失败 (%s, %s): %v", session, status, err)
		}
	}
}
