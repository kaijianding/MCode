package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"mcode/internal/config"
	"mcode/internal/kanban"
	"mcode/internal/mcp"
	"mcode/internal/openartifact"
	"mcode/internal/openartifact/noderuntime"
	"mcode/internal/remote"
	"mcode/internal/remote/wire"
	"mcode/internal/store"
)

func TestOpenArtifactHostDeliverWake(t *testing.T) {
	fake := newFakeWakeBackend()
	fake.threads["thread-wake-1"] = wire.ThreadSummary{ID: "thread-wake-1"}
	a := &App{}
	a.oa.wakeBackend = fake
	host := openArtifactHost{app: a}
	rawWake := "<<<UNTRUSTED-DATA-abc>>>\n请处理批注\n<<<END-UNTRUSTED-DATA-abc>>>"
	if session, err := host.DeliverWake(openartifact.WakeRequest{ThreadID: "thread-wake-1", Text: rawWake}); err != nil || session != "" {
		t.Fatalf("DeliverWake = %q, %v", session, err)
	}
	if len(fake.hostEvents) != 1 || fake.hostEvents[0].id != "thread-wake-1" || fake.hostEvents[0].text != rawWake {
		t.Fatalf("DeliverWake 未按原文转发: %+v", fake.hostEvents)
	}

	backend := remote.NewMemoryBackend(remote.NewStreamHub(remote.StreamHubOptions{}))
	t.Cleanup(backend.Close)
	aBackend := &App{backend: backend}
	hostBackend := openArtifactHost{app: aBackend}
	if _, err := hostBackend.DeliverWake(openartifact.WakeRequest{ThreadID: "missing-thread", Text: rawWake}); err == nil {
		t.Fatal("会话不存在时 DeliverWake 应返回错误")
	}

	const realThreadID = "thread-wake-real"
	backend.AddThread(wire.ThreadSummary{ID: realThreadID, Title: "OA wake"}, nil)
	if _, err := hostBackend.DeliverWake(openartifact.WakeRequest{ThreadID: realThreadID, Text: rawWake}); err != nil {
		t.Fatalf("真实后端 DeliverWake 失败: %v", err)
	}
	page, err := backend.ThreadHistory(context.Background(), wire.HistoryParams{ThreadID: realThreadID})
	if err != nil {
		t.Fatalf("ThreadHistory 失败: %v", err)
	}
	if len(page.Messages) == 0 || page.Messages[0].Text != rawWake {
		t.Fatalf("真实后端未按原文投递: %#v", page.Messages)
	}
}

func TestOpenArtifactHostOpenURL(t *testing.T) {
	a := &App{}
	host := openArtifactHost{app: a}
	if host.OpenURL("t1", "http://127.0.0.1:4800/a/1") {
		t.Fatal("未注入 OpenPreviewNewTab 时应返回 false")
	}

	a.OpenPreviewNewTab = func(threadID, url string) error {
		return errors.New("window not visible")
	}
	if host.OpenURL("t1", "http://127.0.0.1:4800/a/1") {
		t.Fatal("OpenPreviewNewTab 返回错误时应返回 false")
	}

	var gotThread, gotURL string
	a.OpenPreviewNewTab = func(threadID, url string) error {
		gotThread = threadID
		gotURL = url
		return nil
	}
	if !host.OpenURL("t1", "http://127.0.0.1:4800/a/1") {
		t.Fatal("OpenPreviewNewTab 成功时应返回 true")
	}
	if gotThread != "t1" || gotURL != "http://127.0.0.1:4800/a/1" {
		t.Fatalf("OpenPreviewNewTab 参数不匹配: thread=%q url=%q", gotThread, gotURL)
	}
}

func TestOpenArtifactCloseUnregistersToolsAndClearsSkill(t *testing.T) {
	dataDir := t.TempDir()
	cfg := config.Defaults()
	cfg.OpenArtifact.Enabled = true
	if err := config.Save(dataDir, cfg); err != nil {
		t.Fatalf("config.Save 失败: %v", err)
	}

	mcpSrv := mcp.New(mcp.Options{})
	a := &App{
		dataDir: dataDir,
		mcp:     mcpSrv,
	}
	a.oa.gen = 1
	a.applyOpenArtifactStartResult(1, nil, nil, []openartifact.ToolDefinition{
		{
			Name:        "Artifact",
			Description: "Artifact tool",
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		},
		{
			Name:        "ArtifactData",
			Description: "Artifact data tool",
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		},
	}, "## open-artifact skill", nil)

	if a.OpenArtifactSkill() != "## open-artifact skill" {
		t.Fatalf("skill 缓存未设置: %q", a.OpenArtifactSkill())
	}
	if !mcpHasTool(t, mcpSrv, "Artifact") || !mcpHasTool(t, mcpSrv, "ArtifactData") {
		t.Fatal("启动后 MCP 应包含 Artifact 与 ArtifactData")
	}

	if err := a.SetOpenArtifactEnabled(false); err != nil {
		t.Fatalf("SetOpenArtifactEnabled(false) 失败: %v", err)
	}
	loaded, err := config.Load(dataDir)
	if err != nil {
		t.Fatalf("config.Load 失败: %v", err)
	}
	if loaded.OpenArtifact.Enabled {
		t.Fatal("配置应已更新为 disabled")
	}
	if a.OpenArtifactSkill() != "" {
		t.Fatalf("关闭后应清空 skill 文本, 实际: %q", a.OpenArtifactSkill())
	}
	if mcpHasTool(t, mcpSrv, "Artifact") || mcpHasTool(t, mcpSrv, "ArtifactData") {
		t.Fatal("关闭后应从 MCP 注销 Artifact 与 ArtifactData")
	}

	// 验证重新注册后调用 closeOpenArtifact 也会注销工具并清空 skill。
	a.oa.gen++
	gen := a.oa.gen
	a.applyOpenArtifactStartResult(gen, nil, nil, []openartifact.ToolDefinition{
		{
			Name:        "Artifact",
			Description: "Artifact tool",
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		},
	}, "## skill again", nil)
	if a.OpenArtifactSkill() == "" {
		t.Fatal("重新注册后 skill 应非空")
	}
	if !mcpHasTool(t, mcpSrv, "Artifact") {
		t.Fatal("重新注册后 MCP 应包含 Artifact")
	}
	a.closeOpenArtifact()
	if a.OpenArtifactSkill() != "" {
		t.Fatalf("closeOpenArtifact 后应清空 skill, 实际: %q", a.OpenArtifactSkill())
	}
	if mcpHasTool(t, mcpSrv, "Artifact") {
		t.Fatal("closeOpenArtifact 后应从 MCP 注销 Artifact")
	}
	if len(a.oa.toolNames) != 0 {
		t.Fatalf("closeOpenArtifact 后 toolNames 应为空, 实际: %v", a.oa.toolNames)
	}
}

func mcpHasTool(t *testing.T, srv *mcp.Server, target string) bool {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/list",
		"params":  map[string]any{},
	})
	if err != nil {
		t.Fatalf("marshal tools/list failed: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+srv.Token())
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("tools/list 状态码期望 200, 实际 %d", rec.Code)
	}
	var res struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal tools/list failed: %v", err)
	}
	for _, tool := range res.Result.Tools {
		if tool.Name == target {
			return true
		}
	}
	return false
}

// ---- 懒启动、缓存、预热、手动更新 ----

// TestOpenArtifactHelperProcess 作为假 open-artifact harness 子进程运行，行为由环境变量控制。
func TestOpenArtifactHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_OA_APP_HELPER") != "1" {
		return
	}
	if p := os.Getenv("OA_HELPER_STARTLOG"); p != "" {
		if f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			_, _ = f.WriteString("start\n")
			_ = f.Close()
		}
	}
	if os.Getenv("OA_HELPER_MODE") == "exit" {
		os.Exit(1)
	}
	delay, _ := time.ParseDuration(os.Getenv("OA_HELPER_DELAY"))
	var wmu sync.Mutex
	reply := func(id json.RawMessage, result any) {
		data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
		wmu.Lock()
		_, _ = os.Stdout.Write(append(data, '\n'))
		wmu.Unlock()
	}
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(sc.Bytes(), &msg) != nil || msg.Method == "" {
			continue
		}
		switch msg.Method {
		case "hello":
			// 异步延迟回复，保证 stdin 关闭后进程能立刻退出。
			go func(id json.RawMessage) {
				time.Sleep(delay)
				reply(id, map[string]any{"protocol": 1, "features": []string{"inbox.return", "shell.command", "shell.event", "view.open"}})
			}(msg.ID)
		case "subscribe":
			reply(msg.ID, map[string]any{"ok": true})
			// OA_HELPER_EMIT_CHANGED=1 时，订阅成功后推一条 artifacts/changed 事件。
			if os.Getenv("OA_HELPER_EMIT_CHANGED") == "1" {
				data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "event", "params": map[string]any{"type": "artifacts/changed", "id": "a1"}})
				wmu.Lock()
				_, _ = os.Stdout.Write(append(data, '\n'))
				wmu.Unlock()
			}
		case "shell.command":
			if p := os.Getenv("OA_HELPER_CMDLOG"); p != "" {
				if f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
					_, _ = f.Write(append(append([]byte(nil), msg.Params...), '\n'))
					_ = f.Close()
				}
			}
			reply(msg.ID, map[string]any{"ok": true})
		case "embed.origins":
			reply(msg.ID, map[string]any{"entries": []any{map[string]any{"origin": os.Getenv("OA_HELPER_ORIGIN"), "kind": "daemon"}}})
		case "view.open":
			var vp struct {
				URL string `json:"url"`
			}
			_ = json.Unmarshal(msg.Params, &vp)
			id := strings.TrimPrefix(vp.URL, "open-artifact://artifact/")
			reply(msg.ID, map[string]any{"url": vp.URL, "view_url": "http://127.0.0.1:4800/a/" + id, "embed_url": "http://127.0.0.1:4800/a/" + id + "?oa_view=t1"})
		case "tools.list":
			// OA_HELPER_VIEW 非空时，假 daemon 在宿主就绪后（tools.list 只会在就绪后发出）告诉它这个视图里的 Shell 已加载。
			if view := os.Getenv("OA_HELPER_VIEW"); view != "" {
				data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": "d1", "method": "shell.event",
					"params": map[string]any{"view": view, "session": nil, "event": map[string]any{"openArtifact": "shell_hello"}}})
				wmu.Lock()
				_, _ = os.Stdout.Write(append(data, '\n'))
				wmu.Unlock()
			}
			reply(msg.ID, map[string]any{"tools": []any{
				map[string]any{"name": "Artifact", "description": "live", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"action": map[string]any{"type": "string"}}}},
			}})
		case "skill.get":
			reply(msg.ID, map[string]any{"body": "live-skill"})
		case "session.attach":
			if p := os.Getenv("OA_HELPER_ATTACHLOG"); p != "" {
				var ap struct {
					Session string `json:"session"`
				}
				_ = json.Unmarshal(msg.Params, &ap)
				if f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
					_, _ = f.WriteString(ap.Session + "\n")
					_ = f.Close()
				}
			}
			reply(msg.ID, map[string]any{"key": "k", "inbox": []any{}})
		case "tools.call":
			reply(msg.ID, map[string]any{"ok": true})
		case "session.status":
			if p := os.Getenv("OA_HELPER_STATUSLOG"); p != "" {
				var sp struct {
					Session string `json:"session"`
					Status  string `json:"status"`
				}
				_ = json.Unmarshal(msg.Params, &sp)
				if f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
					_, _ = f.WriteString(sp.Session + ":" + sp.Status + "\n")
					_ = f.Close()
				}
			}
			reply(msg.ID, map[string]any{"ok": true})
		default:
			reply(msg.ID, map[string]any{})
		}
	}
	os.Exit(0)
}

type openArtifactFixture struct {
	a        *App
	srv      *mcp.Server
	dataDir  string
	startLog string
}

func (f *openArtifactFixture) starts(t *testing.T) int {
	t.Helper()
	data, err := os.ReadFile(f.startLog)
	if err != nil {
		return 0
	}
	return strings.Count(string(data), "start\n")
}

func (f *openArtifactFixture) writeCache(t *testing.T, version string) {
	t.Helper()
	err := openartifact.SaveCache(f.a.openArtifactCachePath(), openartifact.Cache{
		Version: version,
		Tools: []openartifact.ToolDefinition{
			{Name: "Artifact", Description: "cached", InputSchema: json.RawMessage(`{"type":"object","properties":{"action":{"type":"string"}}}`)},
		},
		Skill: "cached-skill",
	})
	if err != nil {
		t.Fatalf("写缓存失败: %v", err)
	}
}

func (f *openArtifactFixture) config(t *testing.T) config.Config {
	t.Helper()
	cfg, err := config.Load(f.dataDir)
	if err != nil {
		t.Fatalf("config.Load 失败: %v", err)
	}
	return cfg
}

func (f *openArtifactFixture) callArtifact(t *testing.T) (string, bool) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "Artifact", "arguments": map[string]any{"action": "list"}},
	})
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(mcp.WorkDirHeader, t.TempDir())
	rec := httptest.NewRecorder()
	f.srv.ServeThread(rec, req, "thread-oa")
	var res struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("解析 tools/call 响应失败: %v: %s", err, rec.Body.String())
	}
	text := ""
	if len(res.Result.Content) > 0 {
		text = res.Result.Content[0].Text
	}
	return text, res.Result.IsError
}

// waitFor 轮询等待条件成立；仅用于断言后台 goroutine 的最终状态。
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("等待超时: %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func newOpenArtifactFixture(t *testing.T, mut func(*config.Config), helperEnv ...string) *openArtifactFixture {
	t.Helper()
	dataDir := t.TempDir()
	cfg := config.Defaults()
	cfg.OpenArtifact.Enabled = true
	if mut != nil {
		mut(&cfg)
	}
	if err := config.Save(dataDir, cfg); err != nil {
		t.Fatalf("config.Save 失败: %v", err)
	}
	// MCP 调用需要能把会话解析到项目，因此登记一个项目和会话。
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.UpsertProject(context.Background(), store.Project{ID: "proj-oa", Name: "oa", Path: t.TempDir()}); err != nil {
		t.Fatalf("插入测试项目失败: %v", err)
	}
	if err := st.CreateThread(context.Background(), store.Thread{ID: "thread-oa", ProjectID: "proj-oa", Title: "oa", Provider: "memory"}); err != nil {
		t.Fatalf("登记测试会话失败: %v", err)
	}
	srv := mcp.New(mcp.Options{Store: st})
	f := &openArtifactFixture{a: &App{dataDir: dataDir, mcp: srv}, srv: srv, dataDir: dataDir, startLog: filepath.Join(t.TempDir(), "starts.log")}
	f.a.oa.detectNode = func(context.Context, string) noderuntime.Status { return noderuntime.Status{OK: true} }
	f.a.oa.commandFactory = func(ctx context.Context) (*exec.Cmd, error) {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestOpenArtifactHelperProcess$")
		cmd.Env = append(os.Environ(), "GO_WANT_OA_APP_HELPER=1", "OA_HELPER_STARTLOG="+f.startLog)
		cmd.Env = append(cmd.Env, helperEnv...)
		return cmd, nil
	}
	t.Cleanup(f.a.closeOpenArtifact)
	return f
}

func TestOpenArtifactActivateWithValidCacheDoesNotStartProcess(t *testing.T) {
	f := newOpenArtifactFixture(t, nil)
	f.writeCache(t, openartifact.CLIVersion)

	f.a.activateOpenArtifact(f.config(t))

	if !mcpHasTool(t, f.srv, "Artifact") {
		t.Fatal("有有效缓存时应注册缓存里的工具")
	}
	if f.a.OpenArtifactSkill() != "cached-skill" {
		t.Fatalf("skill 应取自缓存, 实际 %q", f.a.OpenArtifactSkill())
	}
	if f.a.OpenArtifactStarting() {
		t.Fatal("Prewarm=false 且有缓存时不应启动进程")
	}
	if ready, _ := f.a.OpenArtifactState(); ready {
		t.Fatal("进程不应就绪")
	}
	if n := f.starts(t); n != 0 {
		t.Fatalf("不应启动进程, 实际启动 %d 次", n)
	}
}

func TestOpenArtifactLazyStartOnToolCallStartsOnce(t *testing.T) {
	f := newOpenArtifactFixture(t, nil, "OA_HELPER_DELAY=300ms")
	f.writeCache(t, openartifact.CLIVersion)
	f.a.activateOpenArtifact(f.config(t))

	var wg sync.WaitGroup
	type result struct {
		text    string
		isError bool
	}
	results := make([]result, 2)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			text, isErr := f.callArtifact(t)
			results[i] = result{text, isErr}
		}()
	}
	wg.Wait()

	for i, r := range results {
		if r.isError || !strings.Contains(r.text, `"ok":true`) {
			t.Fatalf("第 %d 次调用应成功: %+v", i, r)
		}
	}
	if n := f.starts(t); n != 1 {
		t.Fatalf("并发调用只应启动 1 次进程, 实际 %d 次", n)
	}
	// 进程就绪后再调用不再启动。
	if _, isErr := f.callArtifact(t); isErr {
		t.Fatal("就绪后调用应成功")
	}
	if n := f.starts(t); n != 1 {
		t.Fatalf("就绪后不应再启动, 实际 %d 次", n)
	}
}

func TestOpenArtifactActivateWithoutCacheStartsAndWritesCache(t *testing.T) {
	f := newOpenArtifactFixture(t, nil)

	f.a.activateOpenArtifact(f.config(t))
	waitFor(t, "桥接就绪", func() bool { ready, _ := f.a.OpenArtifactState(); return ready })

	waitFor(t, "缓存写出", func() bool { _, ok := openartifact.LoadCache(f.a.openArtifactCachePath()); return ok })
	c, _ := openartifact.LoadCache(f.a.openArtifactCachePath())
	if c.Version != openartifact.CLIVersion || c.Skill != "live-skill" || len(c.Tools) != 1 || c.Tools[0].Name != "Artifact" {
		t.Fatalf("缓存内容不符: %+v", c)
	}
	if filepath.Base(filepath.Dir(f.a.openArtifactCachePath())) != "open-artifact" {
		t.Fatalf("缓存路径应在 open-artifact 目录下: %s", f.a.openArtifactCachePath())
	}
	if f.a.OpenArtifactSkill() != "live-skill" {
		t.Fatalf("skill 应取自进程, 实际 %q", f.a.OpenArtifactSkill())
	}
}

func TestOpenArtifactCacheVersionMismatchIsIgnored(t *testing.T) {
	f := newOpenArtifactFixture(t, nil)
	f.writeCache(t, "0.0.1")

	f.a.activateOpenArtifact(f.config(t))
	waitFor(t, "桥接就绪", func() bool { ready, _ := f.a.OpenArtifactState(); return ready })

	if n := f.starts(t); n != 1 {
		t.Fatalf("缓存版本不符应视为无效并启动进程, 实际启动 %d 次", n)
	}
	waitFor(t, "缓存按有效版本刷新", func() bool {
		c, ok := openartifact.LoadCache(f.a.openArtifactCachePath())
		return ok && c.Version == openartifact.CLIVersion
	})
	if f.a.OpenArtifactSkill() != "live-skill" {
		t.Fatalf("不应使用过期缓存的 skill, 实际 %q", f.a.OpenArtifactSkill())
	}
}

func TestOpenArtifactPrewarmStartsOnActivate(t *testing.T) {
	f := newOpenArtifactFixture(t, func(cfg *config.Config) { cfg.OpenArtifact.Prewarm = true })
	f.writeCache(t, openartifact.CLIVersion)

	f.a.activateOpenArtifact(f.config(t))
	if f.a.OpenArtifactSkill() != "cached-skill" {
		t.Fatal("预热开启时仍应先用缓存注册 skill")
	}
	waitFor(t, "桥接就绪", func() bool { ready, _ := f.a.OpenArtifactState(); return ready })
	if n := f.starts(t); n != 1 {
		t.Fatalf("Prewarm=true 应启动 1 次进程, 实际 %d 次", n)
	}
}

func TestOpenArtifactSetPrewarmStartsWhenEnabled(t *testing.T) {
	f := newOpenArtifactFixture(t, nil)
	f.writeCache(t, openartifact.CLIVersion)
	f.a.activateOpenArtifact(f.config(t))
	if f.starts(t) != 0 {
		t.Fatal("激活后不应启动进程")
	}

	if err := f.a.SetOpenArtifactPrewarm(true); err != nil {
		t.Fatalf("SetOpenArtifactPrewarm(true) 失败: %v", err)
	}
	if !f.config(t).OpenArtifact.Prewarm {
		t.Fatal("Prewarm 应已写入配置")
	}
	waitFor(t, "桥接就绪", func() bool { ready, _ := f.a.OpenArtifactState(); return ready })

	if err := f.a.SetOpenArtifactPrewarm(false); err != nil {
		t.Fatalf("SetOpenArtifactPrewarm(false) 失败: %v", err)
	}
	if f.config(t).OpenArtifact.Prewarm {
		t.Fatal("Prewarm 应已关闭")
	}
	if ready, _ := f.a.OpenArtifactState(); !ready {
		t.Fatal("关闭预热不应终止运行中的进程")
	}
}

func TestOpenArtifactEnsureWaiterReturnsWhenStopped(t *testing.T) {
	// 进程握手被延迟，等待方阻塞在 ensure 上；此时 stop 必须唤醒它。
	f := newOpenArtifactFixture(t, nil, "OA_HELPER_DELAY=5s")
	f.writeCache(t, openartifact.CLIVersion)
	f.a.activateOpenArtifact(f.config(t))

	errCh := make(chan error, 1)
	go func() {
		_, err := f.a.ensureOpenArtifactBridge(context.Background())
		errCh <- err
	}()
	waitFor(t, "进入启动中", f.a.OpenArtifactStarting)

	f.a.stopOpenArtifact()
	select {
	case err := <-errCh:
		if !errors.Is(err, openartifact.ErrNotReady) {
			t.Fatalf("stop 后等待方应返回 ErrNotReady, 实际 %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stop 后等待方仍被阻塞")
	}

	// stop 之后新的调用不得再拉起进程。
	startsBefore := f.starts(t)
	if _, err := f.a.ensureOpenArtifactBridge(context.Background()); err == nil {
		t.Fatal("功能已停止时 ensure 应返回错误")
	}
	if f.starts(t) != startsBefore {
		t.Fatal("功能已停止时不应启动进程")
	}
}

func TestOpenArtifactEnsureWaiterReturnsOnClose(t *testing.T) {
	f := newOpenArtifactFixture(t, nil, "OA_HELPER_DELAY=5s")
	f.writeCache(t, openartifact.CLIVersion)
	f.a.activateOpenArtifact(f.config(t))

	errCh := make(chan error, 1)
	go func() {
		_, err := f.a.ensureOpenArtifactBridge(context.Background())
		errCh <- err
	}()
	waitFor(t, "进入启动中", f.a.OpenArtifactStarting)

	f.a.closeOpenArtifact()
	select {
	case err := <-errCh:
		if err == nil {
			t.Fatal("close 后等待方应返回错误")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("close 后等待方仍被阻塞")
	}
}

func TestOpenArtifactEnsureHonorsContextCancel(t *testing.T) {
	f := newOpenArtifactFixture(t, nil, "OA_HELPER_DELAY=5s")
	f.writeCache(t, openartifact.CLIVersion)
	f.a.activateOpenArtifact(f.config(t))

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := f.a.ensureOpenArtifactBridge(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("ctx 超时应返回 DeadlineExceeded, 实际 %v", err)
	}
}

func TestOpenArtifactEnsureReportsStartFailure(t *testing.T) {
	f := newOpenArtifactFixture(t, nil, "OA_HELPER_MODE=exit")
	f.writeCache(t, openartifact.CLIVersion)
	f.a.activateOpenArtifact(f.config(t))

	if _, err := f.a.ensureOpenArtifactBridge(context.Background()); err == nil {
		t.Fatal("进程启动失败时 ensure 应返回错误")
	}
	if f.a.OpenArtifactStarting() {
		t.Fatal("启动失败后 starting 应复位")
	}
	if _, isErr := f.callArtifact(t); !isErr {
		t.Fatal("桥接不可用时工具调用应返回错误")
	}
}

func TestOpenArtifactUpdateNoNewerVersion(t *testing.T) {
	f := newOpenArtifactFixture(t, nil)
	f.writeCache(t, openartifact.CLIVersion)
	f.a.activateOpenArtifact(f.config(t))
	f.a.oa.latestVersion = func(context.Context, string, []string) (string, error) { return openartifact.CLIVersion, nil }

	version, updated, err := f.a.UpdateOpenArtifact(context.Background())
	if err != nil || updated || version != openartifact.CLIVersion {
		t.Fatalf("得到 (%q, %v, %v), 期望 (%q, false, nil)", version, updated, err, openartifact.CLIVersion)
	}
	if f.config(t).OpenArtifact.Version != "" {
		t.Fatal("没有更新时不应写入配置版本")
	}
	if f.starts(t) != 0 {
		t.Fatal("没有更新时不应重启进程")
	}
}

func TestOpenArtifactUpdateSuccessWritesConfigAndCache(t *testing.T) {
	f := newOpenArtifactFixture(t, nil)
	f.writeCache(t, openartifact.CLIVersion)
	f.a.activateOpenArtifact(f.config(t))
	f.a.oa.latestVersion = func(context.Context, string, []string) (string, error) { return "99.0.0", nil }

	version, updated, err := f.a.UpdateOpenArtifact(context.Background())
	if err != nil || !updated || version != "99.0.0" {
		t.Fatalf("得到 (%q, %v, %v), 期望 (99.0.0, true, nil)", version, updated, err)
	}
	if got := f.config(t).OpenArtifact.Version; got != "99.0.0" {
		t.Fatalf("配置版本应为 99.0.0, 实际 %q", got)
	}
	if f.a.OpenArtifactVersion() != "99.0.0" {
		t.Fatalf("有效版本应为 99.0.0, 实际 %q", f.a.OpenArtifactVersion())
	}
	waitFor(t, "缓存刷新为新版本", func() bool {
		c, ok := openartifact.LoadCache(f.a.openArtifactCachePath())
		return ok && c.Version == "99.0.0"
	})
}

func TestOpenArtifactUpdateFailureRollsBackConfig(t *testing.T) {
	// 先用 CLIVersion 的缓存激活；更新到新版本后，进程启动失败。
	f := newOpenArtifactFixture(t, nil, "OA_HELPER_MODE=exit")
	f.writeCache(t, openartifact.CLIVersion)
	f.a.activateOpenArtifact(f.config(t))
	f.a.oa.latestVersion = func(context.Context, string, []string) (string, error) { return "99.0.0", nil }

	version, updated, err := f.a.UpdateOpenArtifact(context.Background())
	if err == nil || updated {
		t.Fatalf("启动失败应返回错误且 updated=false, 实际 (%q, %v, %v)", version, updated, err)
	}
	if version != openartifact.CLIVersion {
		t.Fatalf("失败时应返回旧版本 %q, 实际 %q", openartifact.CLIVersion, version)
	}
	if got := f.config(t).OpenArtifact.Version; got != "" {
		t.Fatalf("配置版本应回退为空, 实际 %q", got)
	}
	if f.a.OpenArtifactVersion() != openartifact.CLIVersion {
		t.Fatalf("有效版本应回到内置版本, 实际 %q", f.a.OpenArtifactVersion())
	}
	if f.a.OpenArtifactSkill() != "cached-skill" {
		t.Fatalf("应按旧版本缓存重新激活, skill=%q", f.a.OpenArtifactSkill())
	}
	if !mcpHasTool(t, f.srv, "Artifact") {
		t.Fatal("回退后应重新注册旧版本缓存里的工具")
	}
}

func TestOpenArtifactUpdateWhenFeatureDisabledOnlyWritesConfig(t *testing.T) {
	f := newOpenArtifactFixture(t, func(cfg *config.Config) { cfg.OpenArtifact.Enabled = false })
	f.a.activateOpenArtifact(f.config(t))
	f.a.oa.latestVersion = func(context.Context, string, []string) (string, error) { return "99.0.0", nil }

	version, updated, err := f.a.UpdateOpenArtifact(context.Background())
	if err != nil || !updated || version != "99.0.0" {
		t.Fatalf("得到 (%q, %v, %v), 期望 (99.0.0, true, nil)", version, updated, err)
	}
	if f.config(t).OpenArtifact.Version != "99.0.0" || f.starts(t) != 0 {
		t.Fatal("功能未启用时只应写配置、不启动进程")
	}
}

func TestOpenArtifactUpdateRequiresNode(t *testing.T) {
	f := newOpenArtifactFixture(t, nil)
	f.a.oa.detectNode = func(context.Context, string) noderuntime.Status { return noderuntime.Status{} }
	if _, updated, err := f.a.UpdateOpenArtifact(context.Background()); err == nil || updated {
		t.Fatalf("Node 不可用时应返回错误, 实际 updated=%v err=%v", updated, err)
	}
}

// ---- 作品列表、打开、主题、说明裁剪 ----

func TestOpenArtifactListFiltersByWorkspace(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"artifacts":[
			{"id":"old","title":"旧","root":"/w/p/old","project":"/w/p","updatedAt":"2026-12-01T01:00:00Z"},
			{"id":"new","title":"新","root":"/w/p/new","project":"/w/p","updatedAt":"2026-12-01T02:00:00Z"},
			{"id":"other","title":"别处","root":"/w/q/x","project":"/w/q","updatedAt":"2026-12-01T03:00:00Z"}]}`))
	}))
	defer srv.Close()
	f := newOpenArtifactFixture(t, nil, "OA_HELPER_ORIGIN="+srv.URL)
	f.writeCache(t, openartifact.CLIVersion)
	f.a.activateOpenArtifact(f.config(t))

	got, err := f.a.OpenArtifactList(context.Background(), "/w/p")
	if err != nil {
		t.Fatalf("OpenArtifactList 失败: %v", err)
	}
	if len(got) != 2 || got[0].ID != "new" || got[1].ID != "old" {
		t.Fatalf("应只含 /w/p 的作品并按更新时间降序: %+v", got)
	}
	if all, err := f.a.OpenArtifactList(context.Background(), ""); err != nil || len(all) != 3 {
		t.Fatalf("cwd 为空应返回全部: %+v, %v", all, err)
	}
}

func TestOpenArtifactListAndOpenRequireEnabled(t *testing.T) {
	a := &App{}
	if _, err := a.OpenArtifactList(context.Background(), "/w"); !errors.Is(err, openartifact.ErrNotReady) {
		t.Fatalf("未启用时 OpenArtifactList 应返回 ErrNotReady，实际 %v", err)
	}
	if err := a.OpenArtifactOpen(context.Background(), "t1", "a1"); !errors.Is(err, openartifact.ErrNotReady) {
		t.Fatalf("未启用时 OpenArtifactOpen 应返回 ErrNotReady，实际 %v", err)
	}
}

func TestOpenArtifactOpenUsesPreviewTab(t *testing.T) {
	f := newOpenArtifactFixture(t, nil)
	f.writeCache(t, openartifact.CLIVersion)
	f.a.activateOpenArtifact(f.config(t))

	if err := f.a.OpenArtifactOpen(context.Background(), "t1", "a/b"); err == nil {
		t.Fatal("非法作品 ID 应被拒绝")
	}
	if err := f.a.OpenArtifactOpen(context.Background(), "t1", "art-9"); err == nil {
		t.Fatal("未注入 OpenPreviewNewTab 时应返回错误")
	}
	var gotThread, gotURL string
	f.a.OpenPreviewNewTab = func(threadID, url string) error {
		gotThread, gotURL = threadID, url
		return nil
	}
	if err := f.a.OpenArtifactOpen(context.Background(), "t1", "art-9"); err != nil {
		t.Fatalf("OpenArtifactOpen 失败: %v", err)
	}
	if gotThread != "t1" || gotURL != "http://127.0.0.1:4800/a/art-9?oa_view=t1" {
		t.Fatalf("应带票据的 embed_url 打开预览标签页: thread=%q url=%q", gotThread, gotURL)
	}
}

// readThemes 读取假 daemon 记录的 shell.command，返回每条的 theme.scheme（无主题为空串）。
func readThemes(t *testing.T, path string) []string {
	t.Helper()
	data, _ := os.ReadFile(path)
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var c struct {
			Command struct {
				Theme struct {
					Scheme string `json:"scheme"`
					Accent string `json:"accent"`
				} `json:"theme"`
			} `json:"command"`
		}
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			t.Fatalf("解析 shell.command 记录失败: %v: %s", err, line)
		}
		out = append(out, c.Command.Theme.Scheme+c.Command.Theme.Accent)
	}
	return out
}

func TestOpenArtifactThemeSavedBeforeStartIsAppliedOnStart(t *testing.T) {
	cmdLog := filepath.Join(t.TempDir(), "cmd.log")
	f := newOpenArtifactFixture(t, nil, "OA_HELPER_VIEW=v1", "OA_HELPER_CMDLOG="+cmdLog)
	f.a.SetOpenArtifactTheme(true, "#112233") // 桥接尚不存在：只保存
	f.a.activateOpenArtifact(f.config(t))     // 没有缓存：启动进程

	// 假 daemon 在启动流程后期报 shell_hello；启动流程里的 SetTheme 必须让 host_hello 带上主题。
	waitFor(t, "最终 host_hello 带主题", func() bool {
		themes := readThemes(t, cmdLog)
		return len(themes) > 0 && themes[len(themes)-1] == "dark#112233"
	})
}

func TestOpenArtifactThemeChangeResendsToReadyBridge(t *testing.T) {
	cmdLog := filepath.Join(t.TempDir(), "cmd.log")
	f := newOpenArtifactFixture(t, nil, "OA_HELPER_VIEW=v1", "OA_HELPER_CMDLOG="+cmdLog)
	f.a.activateOpenArtifact(f.config(t))
	waitFor(t, "首条 host_hello", func() bool { return len(readThemes(t, cmdLog)) == 1 })

	f.a.SetOpenArtifactTheme(false, "")
	waitFor(t, "切到浅色后重发", func() bool {
		themes := readThemes(t, cmdLog)
		return len(themes) == 2 && themes[1] == "light"
	})
	f.a.SetOpenArtifactTheme(false, "") // 未变化不重发
	f.a.SetOpenArtifactTheme(true, "not-a-color")
	time.Sleep(100 * time.Millisecond)
	if n := len(readThemes(t, cmdLog)); n != 2 {
		t.Fatalf("主题未变化或非法时不应重发，命令数 = %d", n)
	}
}

func TestOpenArtifactSkillTrimsNewTypeButTypesKeepGrid(t *testing.T) {
	a := &App{}
	a.oa.skill = "# Make\n\n## A new type: `/open-artifact new-type`\n\nask for new-type.\n\n## Installed types\n\n- `slides`: Slides (deck). Decks.\n"
	if got := a.OpenArtifactSkill(); strings.Contains(got, "new-type") || !strings.Contains(got, "## Installed types") {
		t.Fatalf("给 agent 的说明应去掉「做新类型」段: %q", got)
	}
	types := a.OpenArtifactTypes()
	if len(types) != 1 || types[0].ID != "slides" {
		t.Fatalf("类型网格应从未裁剪的原文解析: %+v", types)
	}
}

func TestOpenArtifactHostOpenExternal(t *testing.T) {
	a := &App{}
	host := openArtifactHost{app: a}
	var got string
	a.oa.openExternal = func(url string) error { got = url; return nil }
	if !host.OpenExternal("https://example.com/x") || got != "https://example.com/x" {
		t.Fatalf("OpenExternal 应交给系统打开: ok, got=%q", got)
	}
	a.oa.openExternal = func(string) error { return errors.New("no browser") }
	if host.OpenExternal("https://example.com/x") {
		t.Fatal("系统打开失败时应返回 false")
	}
	if (openArtifactHost{}).OpenExternal("https://example.com") {
		t.Fatal("没有应用实例时应返回 false")
	}
}

type fakeOpenArtifactProvider struct {
	listItems   []openartifact.ArtifactSummary
	listErr     error
	listCwd     string
	openErr     error
	openThread  string
	openArtID   string
	themeCalled int
	themeDark   bool
	themeAccent string
	enabled     bool
}

func (f *fakeOpenArtifactProvider) OpenArtifactNodeStatus(context.Context) noderuntime.Status {
	return noderuntime.Status{}
}
func (f *fakeOpenArtifactProvider) DownloadOpenArtifactNode(context.Context, func(done, total int64)) (noderuntime.Status, error) {
	return noderuntime.Status{}, nil
}
func (f *fakeOpenArtifactProvider) SetOpenArtifactEnabled(bool) error { return nil }
func (f *fakeOpenArtifactProvider) SetOpenArtifactPrewarm(bool) error { return nil }
func (f *fakeOpenArtifactProvider) OpenArtifactVersion() string       { return "" }
func (f *fakeOpenArtifactProvider) OpenArtifactStarting() bool        { return false }
func (f *fakeOpenArtifactProvider) UpdateOpenArtifact(context.Context) (string, bool, error) {
	return "", false, nil
}
func (f *fakeOpenArtifactProvider) OpenArtifactState() (bool, error) { return false, nil }
func (f *fakeOpenArtifactProvider) OpenArtifactList(_ context.Context, cwd string) ([]openartifact.ArtifactSummary, error) {
	f.listCwd = cwd
	return f.listItems, f.listErr
}
func (f *fakeOpenArtifactProvider) OpenArtifactOpen(_ context.Context, threadID, artifactID string) error {
	f.openThread = threadID
	f.openArtID = artifactID
	return f.openErr
}
func (f *fakeOpenArtifactProvider) SetOpenArtifactTheme(dark bool, accentHex string) {
	f.themeCalled++
	f.themeDark = dark
	f.themeAccent = accentHex
}
func (f *fakeOpenArtifactProvider) OpenArtifactTypes() []openartifact.ArtifactType { return nil }
func (f *fakeOpenArtifactProvider) OpenArtifactEnabled() bool                      { return f.enabled }

func TestClientOpenArtifactProviderNil(t *testing.T) {
	for _, c := range []*Client{nil, {}} {
		if _, err := c.OpenArtifactList(context.Background(), ""); !errors.Is(err, openartifact.ErrNotReady) {
			t.Fatalf("provider 为 nil 时 OpenArtifactList 应返回 ErrNotReady，实际 %v", err)
		}
		if err := c.OpenArtifactOpen(context.Background(), "t1", "a1"); !errors.Is(err, openartifact.ErrNotReady) {
			t.Fatalf("provider 为 nil 时 OpenArtifactOpen 应返回 ErrNotReady，实际 %v", err)
		}
		c.SetOpenArtifactTheme(true, "#112233")
	}

	c := &Client{}
	p := &fakeOpenArtifactProvider{
		listItems: []openartifact.ArtifactSummary{{ID: "a1", Title: "作品"}},
	}
	c.SetOpenArtifact(p)
	defer c.SetOpenArtifact(nil)

	items, err := c.OpenArtifactList(context.Background(), "/repo")
	if err != nil || len(items) != 1 || p.listCwd != "/repo" {
		t.Fatalf("OpenArtifactList 转发异常: items=%+v err=%v cwd=%q", items, err, p.listCwd)
	}
	if err := c.OpenArtifactOpen(context.Background(), "t1", "a1"); err != nil || p.openThread != "t1" || p.openArtID != "a1" {
		t.Fatalf("OpenArtifactOpen 转发异常: err=%v thread=%q art=%q", err, p.openThread, p.openArtID)
	}
	c.SetOpenArtifactTheme(true, "#0a84ff")
	if p.themeCalled != 1 || !p.themeDark || p.themeAccent != "#0a84ff" {
		t.Fatalf("SetOpenArtifactTheme 转发异常: %+v", p)
	}
}

func TestOpenArtifactEnabledFollowsConfigAndSetter(t *testing.T) {
	f := newOpenArtifactFixture(t, nil)
	if f.a.OpenArtifactEnabled() {
		t.Fatal("尚未激活时应为未启用")
	}
	f.writeCache(t, openartifact.CLIVersion)
	f.a.activateOpenArtifact(f.config(t))
	if !f.a.OpenArtifactEnabled() {
		t.Fatal("按已启用配置激活后应为启用")
	}

	changed := 0
	f.a.OnOpenArtifactEnabledChanged = func() { changed++ }
	if err := f.a.SetOpenArtifactEnabled(false); err != nil {
		t.Fatalf("SetOpenArtifactEnabled(false) 失败: %v", err)
	}
	if f.a.OpenArtifactEnabled() || changed != 1 {
		t.Fatalf("关闭后应为未启用且回调一次: enabled=%v changed=%d", f.a.OpenArtifactEnabled(), changed)
	}
	if err := f.a.SetOpenArtifactEnabled(true); err != nil {
		t.Fatalf("SetOpenArtifactEnabled(true) 失败: %v", err)
	}
	if !f.a.OpenArtifactEnabled() || changed != 2 {
		t.Fatalf("开启后应为启用且回调两次: enabled=%v changed=%d", f.a.OpenArtifactEnabled(), changed)
	}
}

func TestOpenArtifactEnabledNotChangedOnSaveFailure(t *testing.T) {
	a := &App{}
	changed := false
	a.OnOpenArtifactEnabledChanged = func() { changed = true }
	if err := a.SetOpenArtifactEnabled(true); err == nil {
		t.Fatal("数据目录未配置时应返回错误")
	}
	if a.OpenArtifactEnabled() || changed {
		t.Fatal("保存失败时不得更新启用状态或触发回调")
	}
}

func TestOpenArtifactEnabledClientForwarding(t *testing.T) {
	var nilClient *Client
	if nilClient.OpenArtifactEnabled() || (&Client{}).OpenArtifactEnabled() {
		t.Fatal("provider 为 nil 时应返回 false")
	}
	c := &Client{}
	p := &fakeOpenArtifactProvider{enabled: true}
	c.SetOpenArtifact(p)
	defer c.SetOpenArtifact(nil)
	if !c.OpenArtifactEnabled() {
		t.Fatal("应透传 provider 的启用状态")
	}
}

func TestOpenArtifactArtifactsChangedCallback(t *testing.T) {
	got := make(chan struct{}, 4)
	f := newOpenArtifactFixture(t, nil, "OA_HELPER_EMIT_CHANGED=1")
	f.a.OnOpenArtifactsChanged = func() { got <- struct{}{} }
	f.a.activateOpenArtifact(f.config(t))
	select {
	case <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("daemon 推送 artifacts/changed 后应调用 OnOpenArtifactsChanged")
	}
	if ready, _ := f.a.OpenArtifactState(); !ready {
		t.Fatal("桥接应已就绪")
	}
}

func TestOpenArtifactArtifactsChangedSurvivesBridgeRestart(t *testing.T) {
	got := make(chan struct{}, 8)
	// Prewarm=true：第二次激活有缓存时仍会启动进程。
	f := newOpenArtifactFixture(t, func(cfg *config.Config) { cfg.OpenArtifact.Prewarm = true }, "OA_HELPER_EMIT_CHANGED=1")
	f.a.OnOpenArtifactsChanged = func() { got <- struct{}{} }
	f.a.activateOpenArtifact(f.config(t))
	wait := func(what string) {
		t.Helper()
		select {
		case <-got:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: 应收到作品变化回调", what)
		}
	}
	wait("首次启动")
	f.a.stopOpenArtifact()
	f.a.activateOpenArtifact(f.config(t))
	wait("重启后")
}

// ---- 线程运行态上报 ----

type openArtifactStatusFixture struct {
	*openArtifactFixture
	hub       *remote.StreamHub
	statusLog string
}

func newOpenArtifactStatusFixture(t *testing.T) *openArtifactStatusFixture {
	t.Helper()
	statusLog := filepath.Join(t.TempDir(), "status.log")
	f := newOpenArtifactFixture(t, nil, "OA_HELPER_STATUSLOG="+statusLog)
	f.writeCache(t, openartifact.CLIVersion)
	hub := remote.NewStreamHub(remote.StreamHubOptions{})
	backend := remote.NewMemoryBackend(hub)
	t.Cleanup(backend.Close)
	backend.AddProject(wire.ProjectSummary{ID: "proj-st", Name: "st", Path: t.TempDir()})
	backend.AddThread(wire.ThreadSummary{ID: "thread-st", ProjectID: "proj-st", Title: "st"}, nil)
	f.a.backend = backend
	remove := hub.AddObserver(f.a.observeOpenArtifactThread)
	t.Cleanup(remove)
	f.a.activateOpenArtifact(f.config(t))
	return &openArtifactStatusFixture{openArtifactFixture: f, hub: hub, statusLog: statusLog}
}

func (f *openArtifactStatusFixture) publish(running bool) {
	f.hub.Publish("thread-st", nil, nil, wire.ThreadSummary{ID: "thread-st", IsRunning: running})
}

func (f *openArtifactStatusFixture) statuses() []string {
	data, _ := os.ReadFile(f.statusLog)
	return strings.Fields(string(data))
}

func (f *openArtifactStatusFixture) waitStatuses(t *testing.T, want ...string) {
	t.Helper()
	waitFor(t, "上报 "+strings.Join(want, ","), func() bool { return len(f.statuses()) >= len(want) })
	if got := f.statuses(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("上报记录 = %v，期望 %v", got, want)
	}
}

func (f *openArtifactStatusFixture) waitIdle(t *testing.T) {
	t.Helper()
	waitFor(t, "后台上报循环结束", func() bool {
		f.a.oa.statusMu.Lock()
		defer f.a.oa.statusMu.Unlock()
		return len(f.a.oa.statusBusy) == 0
	})
}

func TestOpenArtifactSessionStatusReportsTransitionsOnce(t *testing.T) {
	f := newOpenArtifactStatusFixture(t)
	if _, err := f.a.ensureOpenArtifactBridge(context.Background()); err != nil {
		t.Fatalf("启动桥接失败: %v", err)
	}

	f.publish(true)
	f.waitStatuses(t, "thread-st:running")
	f.waitIdle(t)
	// 同状态重复事件（hub 在 SwarmBusy 等字段变化时也会再发）不应重复上报。
	f.publish(true)
	f.hub.Publish("thread-st", nil, nil, wire.ThreadSummary{ID: "thread-st", IsRunning: true, SwarmBusy: true})
	f.waitIdle(t)
	f.waitStatuses(t, "thread-st:running")

	f.publish(false)
	f.waitStatuses(t, "thread-st:running", "thread-st:idle")
	f.waitIdle(t)
	f.publish(false)
	f.waitIdle(t)
	f.waitStatuses(t, "thread-st:running", "thread-st:idle")
}

func TestOpenArtifactSessionStatusFirstIdleIsNotReported(t *testing.T) {
	f := newOpenArtifactStatusFixture(t)
	if _, err := f.a.ensureOpenArtifactBridge(context.Background()); err != nil {
		t.Fatalf("启动桥接失败: %v", err)
	}
	f.publish(false)
	f.waitIdle(t)
	if got := f.statuses(); len(got) != 0 {
		t.Fatalf("从未运行过的线程不应上报: %v", got)
	}
}

func TestOpenArtifactSessionStatusSkipsWhenBridgeNotReady(t *testing.T) {
	f := newOpenArtifactStatusFixture(t)
	// 有缓存的 activate 不启动进程，桥接此时不存在。
	f.publish(true)
	f.waitIdle(t)
	f.publish(false)
	f.waitIdle(t)
	if n := f.starts(t); n != 0 {
		t.Fatalf("上报状态不应启动桥接，实际启动 %d 次", n)
	}
	if got := f.statuses(); len(got) != 0 {
		t.Fatalf("桥接未就绪时不应上报: %v", got)
	}
}

func TestOpenArtifactSessionStatusFinalStateWinsUnderRapidToggles(t *testing.T) {
	f := newOpenArtifactStatusFixture(t)
	if _, err := f.a.ensureOpenArtifactBridge(context.Background()); err != nil {
		t.Fatalf("启动桥接失败: %v", err)
	}
	for range 20 {
		f.publish(true)
		f.publish(false)
	}
	f.waitIdle(t)
	got := f.statuses()
	if len(got) == 0 || got[len(got)-1] != "thread-st:idle" {
		t.Fatalf("最后一次上报应为 idle: %v", got)
	}
}

func TestOpenArtifactAttachOwnersOnBridgeStart(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"artifacts":[
			{"id":"a1","root":"/r/1","owner":{"harness":"mcode","session":"thread-live-1"}},
			{"id":"a2","root":"/r/2","owner":{"harness":"mcode","session":"thread-live-1"}},
			{"id":"a3","root":"/r/3","owner":{"harness":"claude","session":"thread-other"}},
			{"id":"a4","root":"/r/4","owner":{"harness":"mcode","session":"thread-deleted"}},
			{"id":"a5","root":"/r/5","owner":null},
			{"id":"a6","root":"/r/6","owner":{"harness":"mcode","session":"thread-live-2"}}
		]}`))
	}))
	defer srv.Close()

	attachLog := filepath.Join(t.TempDir(), "attach.log")
	statusLog := filepath.Join(t.TempDir(), "status.log")
	f := newOpenArtifactFixture(t, nil,
		"OA_HELPER_ORIGIN="+srv.URL,
		"OA_HELPER_ATTACHLOG="+attachLog,
		"OA_HELPER_STATUSLOG="+statusLog,
	)

	backend := remote.NewMemoryBackend(remote.NewStreamHub(remote.StreamHubOptions{}))
	t.Cleanup(backend.Close)
	backend.AddProject(wire.ProjectSummary{ID: "proj-oa", Name: "oa", Path: t.TempDir()})
	backend.AddThread(wire.ThreadSummary{ID: "thread-live-1", ProjectID: "proj-oa", Title: "live-1"}, nil)
	backend.AddThread(wire.ThreadSummary{ID: "thread-live-2", ProjectID: "proj-oa", Title: "live-2"}, nil)
	backend.AddThread(wire.ThreadSummary{ID: "thread-other", ProjectID: "proj-oa", Title: "other"}, nil)
	f.a.backend = backend
	f.a.oa.statusMu.Lock()
	f.a.oa.running = map[string]bool{"thread-live-2": true}
	f.a.oa.statusMu.Unlock()

	f.a.activateOpenArtifact(f.config(t))

	readFields := func(path string) []string {
		data, _ := os.ReadFile(path)
		return strings.Fields(string(data))
	}
	waitFor(t, "登记全部有效历史作品会话", func() bool {
		return len(readFields(statusLog)) >= 2
	})

	attaches := readFields(attachLog)
	if strings.Join(attaches, ",") != "thread-live-1,thread-live-2" {
		t.Fatalf("session.attach 记录 = %v，期望 [thread-live-1 thread-live-2]", attaches)
	}
	statuses := readFields(statusLog)
	if strings.Join(statuses, ",") != "thread-live-1:idle,thread-live-2:running" {
		t.Fatalf("session.status 记录 = %v，期望 [thread-live-1:idle thread-live-2:running]", statuses)
	}
}

func TestOpenArtifactAttachOwnersOnBridgeRestart(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"artifacts":[{"id":"a1","root":"/r/1","owner":{"harness":"mcode","session":"thread-live-1"}}]}`))
	}))
	defer srv.Close()

	attachLog := filepath.Join(t.TempDir(), "attach.log")
	statusLog := filepath.Join(t.TempDir(), "status.log")
	f := newOpenArtifactFixture(t, func(cfg *config.Config) { cfg.OpenArtifact.Prewarm = true },
		"OA_HELPER_ORIGIN="+srv.URL,
		"OA_HELPER_ATTACHLOG="+attachLog,
		"OA_HELPER_STATUSLOG="+statusLog,
	)

	backend := remote.NewMemoryBackend(remote.NewStreamHub(remote.StreamHubOptions{}))
	t.Cleanup(backend.Close)
	backend.AddProject(wire.ProjectSummary{ID: "proj-oa", Name: "oa", Path: t.TempDir()})
	backend.AddThread(wire.ThreadSummary{ID: "thread-live-1", ProjectID: "proj-oa", Title: "live-1"}, nil)
	f.a.backend = backend

	readFields := func(path string) []string {
		data, _ := os.ReadFile(path)
		return strings.Fields(string(data))
	}

	f.a.activateOpenArtifact(f.config(t))
	waitFor(t, "首次启动登记", func() bool { return len(readFields(statusLog)) >= 1 })

	f.a.stopOpenArtifact()
	f.a.activateOpenArtifact(f.config(t))
	waitFor(t, "重启后再次登记", func() bool { return len(readFields(statusLog)) >= 2 })

	if got := readFields(attachLog); len(got) != 2 || got[0] != "thread-live-1" || got[1] != "thread-live-1" {
		t.Fatalf("重启后 session.attach 记录 = %v，期望两次 thread-live-1", got)
	}
	if got := readFields(statusLog); len(got) != 2 || got[0] != "thread-live-1:idle" || got[1] != "thread-live-1:idle" {
		t.Fatalf("重启后 session.status 记录 = %v，期望两次 thread-live-1:idle", got)
	}
}

type fakeHostEvent struct{ id, text string }

// fakeWakeBackend 是 openArtifactWakeBackend 的替身：记录每次调用。
type fakeWakeBackend struct {
	mu         sync.Mutex
	threads    map[string]wire.ThreadSummary
	workDir    string
	startErr   error
	sendErrFor map[string]error
	starts     []kanban.SessionRequest
	hostEvents []fakeHostEvent
	notices    []fakeHostEvent
}

func newFakeWakeBackend() *fakeWakeBackend {
	return &fakeWakeBackend{threads: map[string]wire.ThreadSummary{}, sendErrFor: map[string]error{}}
}

func (f *fakeWakeBackend) GetThread(_ context.Context, id string) (wire.ThreadSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.threads[id]; ok {
		return s, nil
	}
	return wire.ThreadSummary{}, errors.New("not found")
}

func (f *fakeWakeBackend) ThreadWorkDir(string) (string, bool) { return f.workDir, f.workDir != "" }

func (f *fakeWakeBackend) StartSession(_ context.Context, req kanban.SessionRequest) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starts = append(f.starts, req)
	if f.startErr != nil {
		return "", f.startErr
	}
	id := "thread-new"
	f.threads[id] = wire.ThreadSummary{ID: id, ProjectID: req.ProjectID, Title: req.Title}
	return id, nil
}

func (f *fakeWakeBackend) SendHostEvent(_ context.Context, id, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.sendErrFor[id]; err != nil {
		return err
	}
	if _, ok := f.threads[id]; !ok {
		return errors.New("not found")
	}
	f.hostEvents = append(f.hostEvents, fakeHostEvent{id, text})
	return nil
}

func (f *fakeWakeBackend) AppendNotice(id, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notices = append(f.notices, fakeHostEvent{id, text})
	return nil
}

func TestOpenArtifactHandoverDecision(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }
	ptr := func(s string) *string { return &s }
	cold := wire.ThreadSummary{ID: "t", ContextUsedTokens: 150_000, UpdatedAt: ago(2 * time.Hour)}

	for _, tc := range []struct {
		name       string
		mutate     func(*wire.ThreadSummary)
		idle, ctxK int
		want       bool
	}{
		{"全部满足", func(*wire.ThreadSummary) {}, 60, 100, true},
		{"上下文不够", func(s *wire.ThreadSummary) { s.ContextUsedTokens = 99_999 }, 60, 100, false},
		{"上下文刚好够", func(s *wire.ThreadSummary) { s.ContextUsedTokens = 100_000 }, 60, 100, true},
		{"空闲不够久", func(s *wire.ThreadSummary) { s.UpdatedAt = ago(59 * time.Minute) }, 60, 100, false},
		{"最近用户消息更晚", func(s *wire.ThreadSummary) { s.LastUserMessageAt = ptr(ago(10 * time.Minute)) }, 60, 100, false},
		{"最近用户消息更早时取 UpdatedAt", func(s *wire.ThreadSummary) { s.LastUserMessageAt = ptr(ago(5 * time.Hour)) }, 60, 100, true},
		{"正在运行", func(s *wire.ThreadSummary) { s.IsRunning = true }, 60, 100, false},
		{"idle=0 不转交", func(*wire.ThreadSummary) {}, 0, 100, false},
		{"UpdatedAt 解析失败", func(s *wire.ThreadSummary) { s.UpdatedAt = "昨天" }, 60, 100, false},
		{"LastUserMessageAt 解析失败", func(s *wire.ThreadSummary) { s.LastUserMessageAt = ptr("x") }, 60, 100, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sum := cold
			tc.mutate(&sum)
			if got := shouldHandoverOpenArtifactWake(sum, now, tc.idle, tc.ctxK); got != tc.want {
				t.Fatalf("shouldHandover = %v, want %v", got, tc.want)
			}
		})
	}
}

func newHandoverApp(t *testing.T, fake *fakeWakeBackend, idle int) *App {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.OpenArtifact.HandoverIdleMinutes = idle
	if err := config.Save(dir, cfg); err != nil {
		t.Fatalf("config.Save 失败: %v", err)
	}
	model := "m1"
	fake.workDir = "/work/proj"
	fake.threads["thread-old"] = wire.ThreadSummary{
		ID: "thread-old", ProjectID: "proj-1", Title: "旧会话", Provider: "claude", Model: &model,
		ContextUsedTokens: 200_000, UpdatedAt: time.Now().Add(-3 * time.Hour).UTC().Format(time.RFC3339),
	}
	a := &App{dataDir: dir}
	a.oa.wakeBackend = fake
	return a
}

var handoverReq = openartifact.WakeRequest{ThreadID: "thread-old", Text: "改一下标题", ArtifactID: "a1", ArtifactTitle: "季度报告"}

func TestOpenArtifactHandoverStartsNewThread(t *testing.T) {
	fake := newFakeWakeBackend()
	a := newHandoverApp(t, fake, 60)

	session, err := a.deliverOpenArtifactWake(context.Background(), handoverReq)
	if err != nil || session != "thread-new" {
		t.Fatalf("session=%q err=%v，期望转到 thread-new", session, err)
	}
	if len(fake.starts) != 1 {
		t.Fatalf("StartSession 次数 = %d", len(fake.starts))
	}
	got := fake.starts[0]
	if got.ProjectID != "proj-1" || got.WorkDir != "/work/proj" || got.Title != "作品：季度报告" || got.Provider != "claude" || got.Model != "m1" || got.Prompt != "" {
		t.Fatalf("StartSession 参数不对: %+v", got)
	}
	if len(fake.hostEvents) != 1 || fake.hostEvents[0].id != "thread-new" ||
		!strings.Contains(fake.hostEvents[0].text, "open-artifact://artifact/a1") ||
		!strings.Contains(fake.hostEvents[0].text, "taking over") ||
		!strings.Contains(fake.hostEvents[0].text, "Artifact read") ||
		!strings.Contains(fake.hostEvents[0].text, "旧会话") ||
		!strings.HasSuffix(fake.hostEvents[0].text, "改一下标题") {
		t.Fatalf("新会话应收到带开场说明的消息: %+v", fake.hostEvents)
	}
	if len(fake.notices) != 1 || fake.notices[0].id != "thread-old" || !strings.Contains(fake.notices[0].text, "季度报告") {
		t.Fatalf("原会话应收到提示: %+v", fake.notices)
	}
}

func TestOpenArtifactHandoverTitleFallsBackToID(t *testing.T) {
	fake := newFakeWakeBackend()
	a := newHandoverApp(t, fake, 60)
	req := handoverReq
	req.ArtifactTitle = " "
	if _, err := a.deliverOpenArtifactWake(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if fake.starts[0].Title != "作品：a1" {
		t.Fatalf("标题为空应用作品 id: %q", fake.starts[0].Title)
	}
}

func TestOpenArtifactHandoverSkipped(t *testing.T) {
	for _, tc := range []struct {
		name   string
		idle   int
		mutate func(*fakeWakeBackend)
		req    func(*openartifact.WakeRequest)
	}{
		{"idle=0", 0, func(*fakeWakeBackend) {}, func(*openartifact.WakeRequest) {}},
		{"上下文小", 60, func(f *fakeWakeBackend) {
			s := f.threads["thread-old"]
			s.ContextUsedTokens = 1000
			f.threads["thread-old"] = s
		}, func(*openartifact.WakeRequest) {}},
		{"已归档", 60, func(f *fakeWakeBackend) {
			s := f.threads["thread-old"]
			s.IsArchived = true
			f.threads["thread-old"] = s
		}, func(*openartifact.WakeRequest) {}},
		{"无作品 id（收件箱重投递）", 60, func(*fakeWakeBackend) {}, func(r *openartifact.WakeRequest) { r.ArtifactID = "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeWakeBackend()
			a := newHandoverApp(t, fake, tc.idle)
			tc.mutate(fake)
			req := handoverReq
			tc.req(&req)
			session, err := a.deliverOpenArtifactWake(context.Background(), req)
			if err != nil || session != "" {
				t.Fatalf("session=%q err=%v，期望送回原线程", session, err)
			}
			if len(fake.starts) != 0 || len(fake.notices) != 0 {
				t.Fatalf("不应新建线程或写提示: starts=%d notices=%d", len(fake.starts), len(fake.notices))
			}
			if len(fake.hostEvents) != 1 || fake.hostEvents[0].id != "thread-old" || fake.hostEvents[0].text != "改一下标题" {
				t.Fatalf("应只给原线程发原文: %+v", fake.hostEvents)
			}
		})
	}
}

func TestOpenArtifactHandoverMissingThreadReturnsError(t *testing.T) {
	fake := newFakeWakeBackend()
	a := newHandoverApp(t, fake, 60)
	req := handoverReq
	req.ThreadID = "gone"
	if session, err := a.deliverOpenArtifactWake(context.Background(), req); err == nil || session != "" {
		t.Fatalf("线程不存在应返回错误: session=%q err=%v", session, err)
	}
	if len(fake.starts) != 0 {
		t.Fatal("线程不存在不应转交")
	}
}

func TestOpenArtifactHandoverFallsBackWhenStartFails(t *testing.T) {
	fake := newFakeWakeBackend()
	a := newHandoverApp(t, fake, 60)
	fake.startErr = errors.New("boom")
	session, err := a.deliverOpenArtifactWake(context.Background(), handoverReq)
	if err != nil || session != "" {
		t.Fatalf("session=%q err=%v，StartSession 失败应退回原线程", session, err)
	}
	if len(fake.hostEvents) != 1 || fake.hostEvents[0].id != "thread-old" || fake.hostEvents[0].text != "改一下标题" {
		t.Fatalf("消息应送回原线程: %+v", fake.hostEvents)
	}
}

func TestOpenArtifactHandoverFallsBackWhenNewThreadSendFails(t *testing.T) {
	fake := newFakeWakeBackend()
	a := newHandoverApp(t, fake, 60)
	fake.sendErrFor["thread-new"] = errors.New("boom")
	session, err := a.deliverOpenArtifactWake(context.Background(), handoverReq)
	if err != nil || session != "" {
		t.Fatalf("session=%q err=%v，新线程投递失败应退回原线程", session, err)
	}
	if len(fake.hostEvents) != 1 || fake.hostEvents[0].id != "thread-old" || len(fake.notices) != 0 {
		t.Fatalf("消息应送回原线程且不写转交提示: events=%+v notices=%+v", fake.hostEvents, fake.notices)
	}
}
