package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"mcode/internal/harness"
	"mcode/internal/procattr"
	"mcode/internal/procutil"
	"mcode/internal/providers/loginenv"
)

// ProbedModel 是 Agent 在 session/new 应答里广告的一个模型（ACP models.availableModels）。
type ProbedModel struct {
	ID            string
	Name          string
	Description   string
	Efforts       []string
	DefaultEffort string
	Current       bool // 会话开局时 Agent 自己选中的模型
}

// ProbeModels 使用当前供应商配置的可执行文件读取目录。
func (h *Harness) ProbeModels(ctx context.Context) ([]ProbedModel, error) {
	bin, err := loginenv.LookPath(h.opts.Binary)
	if err != nil {
		return nil, err
	}
	return probeModels(ctx, h.opts.Agent, bin, h.opts.DisableLaunchSpacing, h.opts.Env...)
}

// ProbeModels 启动一次 ACP 会话只为读取模型目录：
// initialize、在临时目录 session/new，读出应答里的 models 后结束进程。
// 后台读取目录不触发登录（不调用 authenticate）。
func ProbeModels(ctx context.Context, agent Agent, binary string) ([]ProbedModel, error) {
	return probeModels(ctx, agent, binary, false)
}

func probeModels(ctx context.Context, agent Agent, binary string, disableLaunchSpacing bool, extraEnv ...string) ([]ProbedModel, error) {
	if binary == "" {
		binary = DefaultBinary(agent)
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	dir := filepath.Join(os.TempDir(), "mcode-acp-catalog")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}

	cmd := procattr.HideWindow(exec.Command(binary, LaunchArgs(agent, harness.ModeSupervised)...))
	setProcessGroup(cmd)
	cmd.Dir = dir
	cmd.Env = buildEnv(loginenv.Environ(), dir, ExtraEnv(agent), extraEnv)
	stderrBuf := procutil.NewTailBuffer(4096)
	cmd.Stderr = stderrBuf
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	started := false
	defer func() {
		if !started {
			_ = stdin.Close()
			_ = stdout.Close()
		}
	}()
	if !disableLaunchSpacing {
		if err := waitLaunchSlot(ctx); err != nil {
			return nil, err
		}
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	started = true
	conn := NewConn(stdout, stdin)
	defer func() {
		_ = conn.Close()
		_ = killProcessGroup(cmd, syscall.SIGTERM)
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = killProcessGroup(cmd, syscall.SIGKILL)
		}
	}()
	// 探测期间 Agent 不该发请求；万一发了一律拒绝，避免它卡在等待应答上。
	conn.SetRequestHandler(func(method string, _ json.RawMessage) (any, error) {
		return nil, fmt.Errorf("acp probe: %s not supported", method)
	})

	initParams := map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": false, "writeTextFile": false}, "terminal": false},
		"clientInfo":         map[string]any{"name": "mcode", "title": "mcode", "version": "1.0.0"},
	}
	if err := conn.Call(ctx, "initialize", initParams, nil); err != nil {
		return nil, probeError("initialize", err, stderrBuf)
	}

	var res struct {
		SessionID string `json:"sessionId"`
		Models    *struct {
			CurrentModelID  string `json:"currentModelId"`
			AvailableModels []struct {
				ModelID     string `json:"modelId"`
				Name        string `json:"name"`
				Description string `json:"description"`
			} `json:"availableModels"`
		} `json:"models"`
		ConfigOptions []map[string]any `json:"configOptions"`
	}
	if err := conn.Call(ctx, "session/new", map[string]any{"cwd": dir, "mcpServers": []any{}}, &res); err != nil {
		return nil, probeError("session/new", err, stderrBuf)
	}
	var out []ProbedModel
	if res.Models != nil {
		out = make([]ProbedModel, 0, len(res.Models.AvailableModels))
		for _, m := range res.Models.AvailableModels {
			if strings.TrimSpace(m.ModelID) == "" {
				continue
			}
			out = append(out, ProbedModel{
				ID:          m.ModelID,
				Name:        m.Name,
				Description: m.Description,
				Current:     m.ModelID == res.Models.CurrentModelID,
			})
		}
	}
	if len(out) > 0 {
		return out, nil
	}
	out = configOptionModels(res.ConfigOptions)
	if len(out) == 0 {
		return out, nil
	}
	modelConfigID, initialModel := selectACPModelOption(res.ConfigOptions)
	effortConfigID, initialEffort, initialEfforts := selectACPEffortOption(res.ConfigOptions)
	if effortConfigID != "" && len(initialEfforts) > 0 {
		ordered := orderedEfforts(initialEfforts)
		for i := range out {
			if out[i].Current {
				out[i].Efforts = ordered
				out[i].DefaultEffort = initialEffort
			}
		}
	}
	if effortConfigID != "" && res.SessionID != "" && modelConfigID != "" {
		switched := false
		defer func() {
			if !switched {
				return
			}
			// Vibe 会把模型与推理强度写进全局配置，探测结束前必须切回初始值。
			restoreCtx, restoreCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer restoreCancel()
			if initialModel != "" {
				_ = conn.Call(restoreCtx, "session/set_config_option", map[string]any{
					"sessionId": res.SessionID,
					"configId":  modelConfigID,
					"value":     initialModel,
				}, nil)
			}
			if initialEffort != "" {
				_ = conn.Call(restoreCtx, "session/set_config_option", map[string]any{
					"sessionId": res.SessionID,
					"configId":  effortConfigID,
					"value":     initialEffort,
				}, nil)
			}
		}()
		for i := range out {
			if out[i].Current {
				continue
			}
			switched = true
			var setRes struct {
				ConfigOptions []map[string]any `json:"configOptions"`
			}
			if err := conn.Call(ctx, "session/set_config_option", map[string]any{
				"sessionId": res.SessionID,
				"configId":  modelConfigID,
				"value":     out[i].ID,
			}, &setRes); err != nil {
				continue
			}
			if _, curEffort, efforts := selectACPEffortOption(setRes.ConfigOptions); len(efforts) > 0 {
				out[i].Efforts = orderedEfforts(efforts)
				out[i].DefaultEffort = curEffort
			}
		}
	}
	return out, nil
}

func selectACPModelOption(options []map[string]any) (id, current string) {
	for _, option := range options {
		optID, _ := option["id"].(string)
		category, _ := option["category"].(string)
		if optID != "model" && category != "model" {
			continue
		}
		cur, _ := option["currentValue"].(string)
		return optID, cur
	}
	return "", ""
}

// configOptionModels 从 session/new 的 configOptions 中提取模型列表（支持平铺与一层分组）。
func configOptionModels(options []map[string]any) []ProbedModel {
	for _, option := range options {
		id, _ := option["id"].(string)
		category, _ := option["category"].(string)
		if id != "model" && category != "model" {
			continue
		}
		current, _ := option["currentValue"].(string)
		var out []ProbedModel
		for _, item := range flattenACPOptionItems(option) {
			val, _ := item["value"].(string)
			if strings.TrimSpace(val) == "" {
				continue
			}
			name, _ := item["name"].(string)
			desc, _ := item["description"].(string)
			out = append(out, ProbedModel{
				ID:          val,
				Name:        name,
				Description: desc,
				Current:     val == current,
			})
		}
		return out
	}
	return nil
}

func asOptionMaps(v any) []map[string]any {
	switch items := v.(type) {
	case []any:
		out := make([]map[string]any, 0, len(items))
		for _, item := range items {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	case []map[string]any:
		return items
	}
	return nil
}

func probeError(step string, err error, stderr *procutil.TailBuffer) error {
	if tail := strings.TrimSpace(stderr.String()); tail != "" {
		return fmt.Errorf("acp probe %s: %w (stderr: %s)", step, err, tail)
	}
	return fmt.Errorf("acp probe %s: %w", step, err)
}
