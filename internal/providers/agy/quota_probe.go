package agy

import (
	"context"
	"errors"
	"fmt"
	"time"

	"mcode/internal/providers/acp"
	"mcode/internal/providers/agy/accounts"
	"mcode/internal/providers/agy/quota"
	"mcode/internal/providers/loginenv"
)

const (
	localQuotaPortPollInterval = 200 * time.Millisecond
	localQuotaPortWaitTimeout  = 15 * time.Second
)

// ProbeQuota 查询指定账号的额度：优先复用该账号当前存活的 ACP 进程监听端口；
// 若无可用进程且 spawn=true，则临时拉起 agy acp 进程（只执行 initialize 与 authenticate）等待端口就绪后查询；
// 若 spawn=false 且无可用进程，则返回 accounts.ErrNoQuotaProcess。
func ProbeQuota(ctx context.Context, h *Harness, binary, accountID string, env, args []string, spawn bool) (quota.Result, error) {
	localClient := &quota.LocalClient{}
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

	bin := binary
	if bin == "" {
		bin = DefaultBinary
	}
	bin = resolveBinary(bin)
	if path, err := loginenv.LookPath(bin); err == nil {
		bin = path
	}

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
