package agy

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"mcode/internal/procattr"
	"mcode/internal/providers/acp"
	"mcode/internal/providers/agy/accounts"
	"mcode/internal/providers/agy/quota"
	"mcode/internal/providers/loginenv"
)

const (
	localQuotaPortPollInterval = 200 * time.Millisecond
	localQuotaPortWaitTimeout  = 15 * time.Second
	usageTimeout               = 30 * time.Second
	loginStatusTimeout         = 10 * time.Second
)

// ProbeQuota 查询指定账号的额度：优先复用该账号当前存活的 ACP 进程监听端口；
// 若无可用进程且 spawn=true，则临时拉起 agy acp 进程（只执行 initialize 与 authenticate）等待端口就绪后查询；
// 若 spawn=false 且无可用进程，则返回 accounts.ErrNoQuotaProcess。
func ProbeQuota(ctx context.Context, h *Harness, binary, accountID string, env, args []string, spawn bool) (quota.Result, error) {
	localClient := &quota.LocalClient{Env: env}
	var lastErr error
	var hadListeningPort bool

	if h != nil {
		for _, pid := range h.AccountACPPIDs(accountID) {
			ports, err := quota.ListenPorts(ctx, pid)
			if err != nil {
				lastErr = err
				continue
			}
			if len(ports) == 0 {
				continue
			}
			hadListeningPort = true
			res, err := localClient.Fetch(ctx, ports)
			if err == nil {
				return res, nil
			}
			if errors.Is(err, quota.ErrForbidden) {
				return quota.Result{}, err
			}
			lastErr = err
		}
	}

	if !spawn {
		if hadListeningPort && lastErr != nil {
			return quota.Result{}, lastErr
		}
		return quota.Result{}, accounts.ErrNoQuotaProcess
	}

	bin := lookupBinary(binary)

	var res quota.Result
	err := acp.WithAgyProcess(ctx, bin, args, env, func(pid int) error {
		ports, err := waitLocalQuotaPorts(ctx, pid)
		if err != nil {
			return err
		}
		res, err = localClient.Fetch(ctx, ports)
		return err
	})
	if err != nil {
		if errors.Is(err, acp.ErrAgyAuth) {
			return quota.Result{}, fmt.Errorf("%w: %w", accounts.ErrQuotaAuth, err)
		}
		return quota.Result{}, err
	}
	return res, nil
}

func lookupBinary(binary string) string {
	if binary == "" {
		binary = DefaultBinary
	}
	bin := resolveBinary(binary)
	if path, err := loginenv.LookPath(bin); err == nil {
		bin = path
	}
	return bin
}

// runAgyCommand 运行 agy 子命令：stdin 不接终端，带超时；--gemini_dir 等全局参数在 args 里，必须排在子命令前。
func runAgyCommand(ctx context.Context, binary string, env, args []string, timeout time.Duration) ([]byte, error) {
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := procattr.HideWindow(exec.CommandContext(cmdCtx, lookupBinary(binary), args...))
	cmd.Env = append(loginenv.Environ(), env...)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
	}
	return out, err
}

func exitCode(err error) (int, bool) {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), true
	}
	return 0, false
}

// ProbeUsage 用官方 `agy usage --output-format json` 读取额度，不拉起 acp。
// 旧版 agy 不认识 usage（退出码 2 或超时）时返回 accounts.ErrUsageUnsupported。
func ProbeUsage(ctx context.Context, binary string, env, args []string) (quota.Result, error) {
	out, err := runAgyCommand(ctx, binary, env, append(append([]string(nil), args...), "usage", "--output-format", "json"), usageTimeout)
	if err != nil {
		if code, ok := exitCode(err); ok && code == 2 {
			return quota.Result{}, accounts.ErrUsageUnsupported
		}
		return quota.Result{}, fmt.Errorf("agy usage: %w", err)
	}
	return quota.ParseUsageJSON(out)
}

// ParseLoginStatus 从 `Signed in as <email> (Google OAuth).` 中取邮箱。
func ParseLoginStatus(out string) string {
	_, rest, ok := strings.Cut(out, "Signed in as ")
	if !ok {
		return ""
	}
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

// RunLoginStatus 运行 `agy login --status`：退出码 0 已登录，1 未登录；
// 其他结果（旧版报未知参数、进入交互被超时杀掉）按不支持处理。
func RunLoginStatus(ctx context.Context, binary string, env, args []string) (string, error) {
	out, err := runAgyCommand(ctx, binary, env, append(append([]string(nil), args...), "login", "--status"), loginStatusTimeout)
	if err == nil {
		return ParseLoginStatus(string(out)), nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if code, ok := exitCode(err); ok && code == 1 {
		return "", accounts.ErrNotLoggedIn
	}
	return "", accounts.ErrLoginStatusUnsupported
}

func waitLocalQuotaPorts(ctx context.Context, pid int) ([]int, error) {
	waitCtx, cancel := context.WithTimeout(ctx, localQuotaPortWaitTimeout)
	defer cancel()

	var lastErr error
	if ports, err := quota.ListenPorts(waitCtx, pid); err == nil && len(ports) > 0 {
		return ports, nil
	} else if err != nil {
		lastErr = err
	}

	ticker := time.NewTicker(localQuotaPortPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-waitCtx.Done():
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if lastErr != nil {
				return nil, fmt.Errorf("agy: wait local quota port on pid %d: %w", pid, lastErr)
			}
			return nil, fmt.Errorf("agy: timed out waiting for local quota port on pid %d", pid)
		case <-ticker.C:
			ports, err := quota.ListenPorts(waitCtx, pid)
			if err == nil && len(ports) > 0 {
				return ports, nil
			}
			if err != nil {
				lastErr = err
			}
		}
	}
}
