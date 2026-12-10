package accounts

import (
	"context"
	"errors"
	"testing"
	"time"

	"mcode/internal/providers/agy/quota"
)

func TestRefreshQuotaPrefersUsageOverSpawn(t *testing.T) {
	stubIsolatedLoginAvailable(t, true)
	for _, tc := range []struct {
		name         string
		usageErr     error
		wantSpawn    bool
		wantUsageHit bool
	}{
		{"usage 可用", nil, false, true},
		{"旧版 agy 回退拉起", ErrUsageUnsupported, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var spawnCalls []bool
			usageCalls := 0
			mgr, err := NewManager(Options{
				DataDir:  t.TempDir(),
				HostHome: t.TempDir(),
				QuotaProbe: func(_ context.Context, _ string, _, _ []string, spawn bool) (quota.Result, error) {
					spawnCalls = append(spawnCalls, spawn)
					if !spawn {
						return quota.Result{}, ErrNoQuotaProcess
					}
					return mockQuotaResult(), nil
				},
				UsageProbe: func(context.Context, []string, []string) (quota.Result, error) {
					usageCalls++
					if tc.usageErr != nil {
						return quota.Result{}, tc.usageErr
					}
					return mockQuotaResult(), nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			id := createTestAccountWithToken(t, mgr, "u@example.com", "tok", "rtok", time.Now().Add(time.Hour))
			if err := mgr.RefreshQuota(context.Background(), id); err != nil {
				t.Fatal(err)
			}
			if (usageCalls == 1) != tc.wantUsageHit {
				t.Fatalf("usageCalls = %d", usageCalls)
			}
			spawned := false
			for _, s := range spawnCalls {
				spawned = spawned || s
			}
			if spawned != tc.wantSpawn {
				t.Fatalf("spawnCalls = %v，wantSpawn = %v", spawnCalls, tc.wantSpawn)
			}
		})
	}
}

func TestAdoptTerminalLoginChecksLoginStatus(t *testing.T) {
	stubIsolatedLoginAvailable(t, true)
	newMgr := func(status func(context.Context, []string, []string) (string, error), probeEmail string, probed *bool) (*Manager, string) {
		mgr, err := NewManager(Options{
			DataDir:     t.TempDir(),
			HostHome:    t.TempDir(),
			LoginStatus: status,
			QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
				*probed = true
				res := mockQuotaResult()
				res.Email = probeEmail
				return res, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		id, _, _, err := mgr.TerminalLogin()
		if err != nil {
			t.Fatal(err)
		}
		return mgr, id
	}

	var probed bool
	mgr, id := newMgr(func(context.Context, []string, []string) (string, error) { return "", ErrNotLoggedIn }, "p@example.com", &probed)
	if _, err := mgr.AdoptTerminalLogin(context.Background(), id); err == nil || probed {
		t.Fatalf("未登录应直接报错且不探测：err=%v probed=%v", err, probed)
	}

	probed = false
	mgr, id = newMgr(func(context.Context, []string, []string) (string, error) { return "status@example.com", nil }, "", &probed)
	acc, err := mgr.AdoptTerminalLogin(context.Background(), id)
	if err != nil || acc.Email != "status@example.com" {
		t.Fatalf("探针无邮箱时应取 status 邮箱：acc=%+v err=%v", acc, err)
	}

	probed = false
	mgr, id = newMgr(func(context.Context, []string, []string) (string, error) { return "", ErrLoginStatusUnsupported }, "old@example.com", &probed)
	if acc, err := mgr.AdoptTerminalLogin(context.Background(), id); err != nil || acc.Email != "old@example.com" || !probed {
		t.Fatalf("旧版 agy 应回退探针：acc=%+v err=%v probed=%v", acc, err, probed)
	}

	boom := errors.New("boom")
	probed = false
	mgr, id = newMgr(func(context.Context, []string, []string) (string, error) { return "", boom }, "x@example.com", &probed)
	if _, err := mgr.AdoptTerminalLogin(context.Background(), id); !errors.Is(err, boom) || probed {
		t.Fatalf("其他错误应直接返回：err=%v probed=%v", err, probed)
	}
}
