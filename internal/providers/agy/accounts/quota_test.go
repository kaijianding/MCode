package accounts

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"mcode/internal/providers/agy/quota"
	"mcode/internal/providers/multiaccount"
)

func init() {
	quotaBatchWaitMin = 0
	quotaBatchWaitMax = 0
	quotaDebounceDuration = 15 * time.Second
}

func TestStartQuotaPollerDoneAfterCancel(t *testing.T) {
	mgr, err := NewManager(Options{DataDir: t.TempDir(), HostHome: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := mgr.StartQuotaPoller(ctx)
	select {
	case <-mgr.StartQuotaPoller(ctx):
	default:
		t.Fatal("重复启动应立即返回已关闭的 channel")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("轮询未退出")
	}
}

func TestRefreshFailureContextErrorsDoNotPersist(t *testing.T) {
	mgr, err := NewManager(Options{DataDir: t.TempDir(), HostHome: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		err := mgr.handleRefreshFailure("不存在", errors.Join(errors.New("包装"), cause), false)
		if !errors.Is(err, cause) {
			t.Fatalf("取消错误被修改: %v", err)
		}
	}
}

func mockQuotaResult() quota.Result {
	return quota.Result{
		ProjectID: "mock-pid",
		Tier:      "Pro Tier",
		Groups: map[string]quota.Bucket{
			quota.GroupGemini: {
				UsedPercent: 20.0,
				ResetAt:     time.Date(2026, 10, 17, 20, 0, 0, 0, time.UTC),
			},
			quota.GroupGemini + " 7d": {
				UsedPercent: 10.0,
				ResetAt:     time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC),
			},
		},
	}
}

func createTestAccountWithToken(t *testing.T, mgr *Manager, email, token, rtoken string, expiry time.Time) string {
	acc, err := mgr.mergeAndSaveAccount(OAuthTokenFile{
		AuthMethod: "consumer",
		Token: OAuthTokenData{
			AccessToken:  token,
			RefreshToken: rtoken,
			TokenType:    "Bearer",
			Expiry:       expiry,
		},
	}, email, "User "+email)
	if err != nil {
		t.Fatalf("failed to create test account: %v", err)
	}
	return acc.ID
}

// 1. RefreshQuota 写回 ProjectID / Tier / Quota / QuotaReadAt
func TestAccounts_RefreshQuotaSuccess(t *testing.T) {
	var calledSpawn atomic.Bool
	mgr, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		QuotaProbe: func(_ context.Context, _ string, _, _ []string, spawn bool) (quota.Result, error) {
			calledSpawn.Store(spawn)
			return mockQuotaResult(), nil
		},
	})
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}

	accID := createTestAccountWithToken(t, mgr, "user1@example.com", "valid-token", "valid-refresh", time.Now().Add(1*time.Hour))

	err = mgr.RefreshQuota(context.Background(), accID)
	if err != nil {
		t.Fatalf("RefreshQuota failed: %v", err)
	}
	if !calledSpawn.Load() {
		t.Fatal("expected RefreshQuota to pass spawn=true")
	}

	acc, ok := mgr.Get(accID)
	if !ok {
		t.Fatalf("account %s not found", accID)
	}

	if acc.ProjectID != "mock-pid" {
		t.Errorf("expected ProjectID mock-pid, got %s", acc.ProjectID)
	}
	if acc.Tier != "Pro Tier" {
		t.Errorf("expected Tier Pro Tier, got %s", acc.Tier)
	}
	if acc.QuotaReadAt == "" {
		t.Errorf("expected non-empty QuotaReadAt")
	}
	if acc.QuotaStale {
		t.Errorf("expected QuotaStale false")
	}

	g, ok := acc.Quota[quota.GroupGemini]
	if !ok {
		t.Fatalf("missing QuotaGroup %s", quota.GroupGemini)
	}
	if math.Abs(g.UsedPercent-20.0) > 1e-9 {
		t.Errorf("expected Gemini Models 5h used 20%%, got %f", g.UsedPercent)
	}
	if g.ResetAt != "2026-10-17T20:00:00Z" {
		t.Errorf("expected ResetAt RFC3339 2026-10-17T20:00:00Z, got %s", g.ResetAt)
	}
}

// 2. 失败时 QuotaStale=true 且保留旧数据
func TestAccounts_RefreshQuotaPreservesOldDataOnFailure(t *testing.T) {
	mgr, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
			return quota.Result{}, errors.New("probe error")
		},
	})
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}

	accID := createTestAccountWithToken(t, mgr, "user2@example.com", "token", "refresh", time.Now().Add(1*time.Hour))

	// 先注入旧的有效 Quota
	mgr.mu.Lock()
	for i := range mgr.index.Accounts {
		if mgr.index.Accounts[i].ID == accID {
			mgr.index.Accounts[i].Quota = map[string]QuotaGroup{
				quota.GroupGemini: {
					UsedPercent: 42.0,
					ResetAt:     "2026-10-17T12:00:00Z",
				},
			}
			mgr.index.Accounts[i].QuotaStale = false
			_ = mgr.saveIndexLocked()
			break
		}
	}
	mgr.mu.Unlock()

	err = mgr.RefreshQuota(context.Background(), accID)
	if err == nil {
		t.Fatalf("expected error from failed probe")
	}

	acc, _ := mgr.Get(accID)
	if !acc.QuotaStale {
		t.Errorf("expected QuotaStale to be true")
	}
	if acc.Status != StatusActive {
		t.Errorf("expected StatusActive, got %s", acc.Status)
	}
	if g, ok := acc.Quota[quota.GroupGemini]; !ok || math.Abs(g.UsedPercent-42.0) > 1e-9 {
		t.Errorf("expected preserved old Quota with 42%%, got %v", g)
	}
}

// 3. ErrQuotaAuth / ErrForbidden / ErrNoQuotaProcess / nil QuotaProbe 状态映射
func TestAccounts_RefreshQuotaErrorMappings(t *testing.T) {
	t.Run("auth failure marks StatusInvalid", func(t *testing.T) {
		mgr, err := NewManager(Options{
			DataDir:  t.TempDir(),
			HostHome: t.TempDir(),
			QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
				return quota.Result{}, errors.Join(ErrQuotaAuth, errors.New("not logged in"))
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		accID := createTestAccountWithToken(t, mgr, "auth@example.com", "tok", "rtok", time.Now().Add(time.Hour))
		if err := mgr.RefreshQuota(context.Background(), accID); !errors.Is(err, ErrQuotaAuth) {
			t.Fatalf("expected ErrQuotaAuth, got %v", err)
		}
		acc, _ := mgr.Get(accID)
		if acc.Status != StatusInvalid || !acc.QuotaStale {
			t.Fatalf("expected StatusInvalid + QuotaStale=true, got %+v", acc)
		}
	})

	t.Run("forbidden marks StatusForbidden", func(t *testing.T) {
		mgr, err := NewManager(Options{
			DataDir:  t.TempDir(),
			HostHome: t.TempDir(),
			QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
				return quota.Result{}, &quota.ForbiddenError{Reason: "违反服务条款 (TOS_VIOLATION)"}
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		accID := createTestAccountWithToken(t, mgr, "ban@example.com", "tok", "rtok", time.Now().Add(time.Hour))
		if err := mgr.RefreshQuota(context.Background(), accID); !errors.Is(err, quota.ErrForbidden) {
			t.Fatalf("expected ErrForbidden, got %v", err)
		}
		acc, _ := mgr.Get(accID)
		if acc.Status != StatusForbidden || !acc.QuotaStale || acc.StatusReason != "违反服务条款 (TOS_VIOLATION)" {
			t.Fatalf("unexpected forbidden account state: %+v", acc)
		}
	})

	t.Run("ErrNoQuotaProcess returns nil without stale or disk write", func(t *testing.T) {
		var calls int32
		mgr, err := NewManager(Options{
			DataDir:  t.TempDir(),
			HostHome: t.TempDir(),
			QuotaProbe: func(_ context.Context, _ string, _, _ []string, spawn bool) (quota.Result, error) {
				atomic.AddInt32(&calls, 1)
				if !spawn {
					return quota.Result{}, ErrNoQuotaProcess
				}
				return mockQuotaResult(), nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		accID := createTestAccountWithToken(t, mgr, "noproc@example.com", "tok", "rtok", time.Now().Add(time.Hour))
		indexPath := filepath.Join(mgr.opts.DataDir, accountsFileName)
		infoBefore, err := os.Stat(indexPath)
		if err != nil {
			t.Fatal(err)
		}

		if err := mgr.refreshQuotaWithMode(context.Background(), accID, false); err != nil {
			t.Fatalf("expected nil on ErrNoQuotaProcess, got %v", err)
		}
		acc, _ := mgr.Get(accID)
		if acc.QuotaStale || acc.QuotaReadAt != "" {
			t.Fatalf("ErrNoQuotaProcess must not mark stale or update QuotaReadAt: %+v", acc)
		}
		infoAfter, err := os.Stat(indexPath)
		if err != nil {
			t.Fatal(err)
		}
		if !infoAfter.ModTime().Equal(infoBefore.ModTime()) || infoAfter.Size() != infoBefore.Size() {
			t.Fatal("ErrNoQuotaProcess must not rewrite index file")
		}

		// 不受刚才跳过的轮询防抖影响，手动刷新立即生效。
		if err := mgr.RefreshQuota(context.Background(), accID); err != nil {
			t.Fatalf("RefreshQuota after ErrNoQuotaProcess failed: %v", err)
		}
		if atomic.LoadInt32(&calls) != 2 {
			t.Fatalf("expected 2 probe calls, got %d", calls)
		}
	})

	t.Run("nil QuotaProbe returns explicit error", func(t *testing.T) {
		mgr, err := NewManager(Options{DataDir: t.TempDir(), HostHome: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if err := mgr.RefreshQuota(context.Background(), SystemAccountID); err == nil {
			t.Fatal("expected explicit error when QuotaProbe is nil")
		}
	})
}

// 4. 15 秒防抖（同一账号 15 秒内重复调用直接返回 nil）
func TestAccounts_RefreshQuotaDebounce(t *testing.T) {
	var quotaCalls int32
	mgr, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
			atomic.AddInt32(&quotaCalls, 1)
			return mockQuotaResult(), nil
		},
	})
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}

	accID := createTestAccountWithToken(t, mgr, "user4@example.com", "token", "refresh", time.Now().Add(1*time.Hour))

	err = mgr.RefreshQuota(context.Background(), accID)
	if err != nil {
		t.Fatalf("first call failed: %v", err)
	}
	initialCalls := atomic.LoadInt32(&quotaCalls)

	err = mgr.RefreshQuota(context.Background(), accID)
	if err != nil {
		t.Fatalf("second call within debounce should return nil: %v", err)
	}
	secondCalls := atomic.LoadInt32(&quotaCalls)

	if secondCalls != initialCalls {
		t.Errorf("expected no additional probe calls within debounce window, calls: %d -> %d", initialCalls, secondCalls)
	}
}

// 5. 账号被删后不回写（防幽灵写入，返回 ErrAccountGone）
func TestAccounts_GhostWriteProtection(t *testing.T) {
	mgr, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}

	accID := createTestAccountWithToken(t, mgr, "deleted@example.com", "token", "refresh", time.Now().Add(1*time.Hour))

	if err := mgr.Remove(accID); err != nil {
		t.Fatalf("remove failed: %v", err)
	}

	err = mgr.RefreshQuota(context.Background(), accID)
	if !errors.Is(err, ErrAccountGone) {
		t.Errorf("expected ErrAccountGone, got %v", err)
	}
}

// 6. 两个账号额度不同时 Route 选中剩余额度更多的账号，以及乐观重置
func TestAccounts_RouteSelectionAndOptimisticReset(t *testing.T) {
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	mgr, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		Now:      func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}

	_ = mgr.SetRouting(multiaccount.Config{
		Strategy: multiaccount.StrategyUsage,
		Affinity: multiaccount.AffinityTurn,
	})

	accA := createTestAccountWithToken(t, mgr, "a@example.com", "tokenA", "rA", now.Add(1*time.Hour))
	accB := createTestAccountWithToken(t, mgr, "b@example.com", "tokenB", "rB", now.Add(1*time.Hour))

	mgr.mu.Lock()
	for i := range mgr.index.Accounts {
		if mgr.index.Accounts[i].ID == accA {
			mgr.index.Accounts[i].Quota = map[string]QuotaGroup{
				quota.GroupGemini: {UsedPercent: 80.0, ResetAt: "2026-10-17T15:00:00Z"},
			}
			mgr.index.Accounts[i].QuotaReadAt = "2026-10-17T11:00:00Z"
		}
		if mgr.index.Accounts[i].ID == accB {
			mgr.index.Accounts[i].Quota = map[string]QuotaGroup{
				quota.GroupGemini: {UsedPercent: 20.0, ResetAt: "2026-10-17T15:00:00Z"},
			}
			mgr.index.Accounts[i].QuotaReadAt = "2026-10-17T11:00:00Z"
		}
	}
	_ = mgr.saveIndexLocked()
	mgr.mu.Unlock()

	chosen, _, _, err := mgr.Route("conv-1", "gemini-1.5-flash", []string{SystemAccountID})
	if err != nil {
		t.Fatalf("Route failed: %v", err)
	}
	if chosen != accB {
		t.Errorf("expected accB (20%% used) to be chosen over accA (80%% used), got %s", chosen)
	}

	mgr.mu.Lock()
	for i := range mgr.index.Accounts {
		if mgr.index.Accounts[i].ID == accA {
			mgr.index.Accounts[i].Quota = map[string]QuotaGroup{
				quota.GroupGemini: {UsedPercent: 80.0, ResetAt: "2026-10-17T11:30:00Z"},
			}
			mgr.index.Accounts[i].QuotaReadAt = "2026-10-17T11:00:00Z"
		}
	}
	_ = mgr.saveIndexLocked()
	mgr.mu.Unlock()

	chosen, _, _, err = mgr.Route("conv-2", "gemini-1.5-flash", []string{SystemAccountID})
	if err != nil {
		t.Fatalf("Route failed: %v", err)
	}
	if chosen != accA {
		t.Errorf("expected accA (optimistically reset to 0%%) to be chosen, got %s", chosen)
	}
}
