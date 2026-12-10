package accounts

import (
	"context"
	"errors"
	"testing"
	"time"

	"mcode/internal/providers/agy/quota"
)

func TestRefreshQuotaFallsBackToUsage(t *testing.T) {
	stubIsolatedLoginAvailable(t, true)
	acpFail := errors.New("acp boom")
	usageRes := mockQuotaResult()
	usageRes.Email = "usage@example.com"
	for _, tc := range []struct {
		name      string
		acpErr    error
		usageErr  error
		wantUsage bool
		wantErr   error
	}{
		{"ACP 成功不调 usage", nil, nil, false, nil},
		{"ACP 普通错误 usage 成功", acpFail, nil, true, nil},
		{"usage 不支持返回 ACP 错误", acpFail, ErrUsageUnsupported, true, acpFail},
		{"ACP 认证失败不调 usage", ErrQuotaAuth, nil, false, ErrQuotaAuth},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var spawnCalls []bool
			usageCalls := 0
			mgr, err := NewManager(Options{
				DataDir:  t.TempDir(),
				HostHome: t.TempDir(),
				QuotaProbe: func(_ context.Context, _ string, _, _ []string, spawn bool) (quota.Result, error) {
					spawnCalls = append(spawnCalls, spawn)
					if tc.acpErr != nil {
						return quota.Result{}, tc.acpErr
					}
					return mockQuotaResult(), nil
				},
				UsageProbe: func(context.Context, []string, []string) (quota.Result, error) {
					usageCalls++
					if tc.usageErr != nil {
						return quota.Result{}, tc.usageErr
					}
					return usageRes, nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			id := createTestAccountWithToken(t, mgr, "u@example.com", "tok", "rtok", time.Now().Add(time.Hour))
			err = mgr.RefreshQuota(context.Background(), id)
			if tc.wantErr == nil && err != nil {
				t.Fatal(err)
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v，want %v", err, tc.wantErr)
			}
			if (usageCalls == 1) != tc.wantUsage {
				t.Fatalf("usageCalls = %d", usageCalls)
			}
			if len(spawnCalls) != 1 || !spawnCalls[0] {
				t.Fatalf("应只调一次 QuotaProbe(spawn=true)：%v", spawnCalls)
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
