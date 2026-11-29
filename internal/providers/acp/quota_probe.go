package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"mcode/internal/harness"
	"mcode/internal/procattr"
	"mcode/internal/procutil"
	"mcode/internal/providers/loginenv"
)

// ErrAgyAuth 表示 agy ACP 进程执行 authenticate（oauth-personal）失败，通常为账号未登录或凭证失效。
var ErrAgyAuth = errors.New("acp: agy authenticate failed")

// WithAgyProcess 启动一个临时的 agy acp 进程，完成 initialize 与必要的 oauth-personal authenticate 后
// 将进程 PID 交给 fn 使用，并在回调返回后优雅终止进程。绝不发送 session/new 或 session/prompt。
func WithAgyProcess(ctx context.Context, binary string, args, extraEnv []string, fn func(pid int) error) error {
	if fn == nil {
		return errors.New("acp: WithAgyProcess callback is nil")
	}
	if binary == "" {
		binary = DefaultBinary(AgentAgy)
	}

	dir := filepath.Join(os.TempDir(), "mcode-acp-catalog")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	launchArgs := append(LaunchArgs(AgentAgy, harness.ModeSupervised), args...)
	cmd := procattr.HideWindow(exec.Command(binary, launchArgs...))
	setProcessGroup(cmd)
	cmd.WaitDelay = 3 * time.Second
	cmd.Dir = dir
	cmd.Env = buildEnv(loginenv.Environ(), dir, ExtraEnv(AgentAgy), extraEnv)
	stderrBuf := procutil.NewTailBuffer(4096)
	cmd.Stderr = stderrBuf

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return err
	}
	started := false
	defer func() {
		if !started {
			_ = stdin.Close()
			_ = stdout.Close()
		}
	}()

	if err := waitLaunchSlot(ctx); err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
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
			select {
			case <-done:
			case <-time.After(2 * time.Second):
			}
		}
	}()

	// 探测期间 Agent 不该发请求；万一发了一律拒绝，避免它卡在等待应答上。
	conn.SetRequestHandler(func(method string, _ json.RawMessage) (any, error) {
		return nil, fmt.Errorf("acp quota probe: %s not supported", method)
	})

	initParams := map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": false, "writeTextFile": false}, "terminal": false},
		"clientInfo":         map[string]any{"name": "mcode", "title": "mcode", "version": "1.0.0"},
	}
	var initResp acpInitializeResult
	if err := conn.Call(ctx, "initialize", initParams, &initResp); err != nil {
		return probeError("initialize", err, stderrBuf)
	}

	if slices.ContainsFunc(initResp.AuthMethods, func(method acpAuthMethod) bool {
		return method.ID == "oauth-personal" && method.Type != "terminal"
	}) {
		if err := conn.Call(ctx, "authenticate", map[string]any{"methodId": "oauth-personal"}, nil); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if tail := strings.TrimSpace(stderrBuf.String()); tail != "" {
				return fmt.Errorf("%w: %v (stderr: %s)", ErrAgyAuth, err, tail)
			}
			return fmt.Errorf("%w: %v", ErrAgyAuth, err)
		}
	}

	return fn(cmd.Process.Pid)
}
