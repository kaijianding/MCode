package accounts

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"mcode/internal/providers/agy/quota"
)

func TestSystemQuotaCredentialsReadOnly(t *testing.T) {
	oldKeychain := systemKeychainHasEntry
	t.Cleanup(func() { systemKeychainHasEntry = oldKeychain })
	systemKeychainHasEntry = func(context.Context) bool { return true }

	home := t.TempDir()
	var gotAccountID string
	var gotSpawn bool
	m, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: home,
		QuotaProbe: func(_ context.Context, accountID string, _, _ []string, spawn bool) (quota.Result, error) {
			gotAccountID = accountID
			gotSpawn = spawn
			return mockQuotaResult(), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.RefreshQuota(context.Background(), SystemAccountID); err != nil {
		t.Fatal(err)
	}
	if gotAccountID != SystemAccountID || !gotSpawn {
		t.Fatalf("unexpected probe call: accountID=%q spawn=%v", gotAccountID, gotSpawn)
	}
	acc, _ := m.Get(SystemAccountID)
	if acc.ProjectID != "mock-pid" {
		t.Fatalf("system quota result not persisted: %+v", acc)
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini")); !os.IsNotExist(err) {
		t.Fatalf("system quota refresh wrote to host home: %v", err)
	}
}

func TestQuotaRefreshDoesNotRecreateDeletedCredentials(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	m, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
			close(started)
			<-release
			return mockQuotaResult(), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	id := createTestAccountWithToken(t, m, "deleted@example.com", "expired", "refresh", time.Now().Add(-time.Hour))
	result := make(chan error, 1)
	go func() { result <- m.RefreshQuota(context.Background(), id) }()
	<-started
	removeErr := m.Remove(id)
	close(release)
	if removeErr != nil {
		t.Fatal(removeErr)
	}
	if err := <-result; !errors.Is(err, ErrAccountGone) {
		t.Fatalf("expected ErrAccountGone, got %v", err)
	}
	if _, err := os.Stat(m.accountDir(id)); !os.IsNotExist(err) {
		t.Fatalf("deleted credentials directory was recreated: %v", err)
	}
	if err := m.RefreshQuota(context.Background(), id); !errors.Is(err, ErrAccountGone) {
		t.Fatalf("debounce hid deletion: %v", err)
	}
}

func TestQuotaBatchAndDebouncePreserveErrors(t *testing.T) {
	m, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
			return quota.Result{}, errors.New("probe failed")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.RefreshQuota(context.Background(), ""); err == nil {
		t.Fatal("batch suppressed the probe error")
	}
	if err := m.RefreshQuota(context.Background(), SystemAccountID); err == nil {
		t.Fatal("debounce changed failure into success")
	}
	acc, _ := m.Get(SystemAccountID)
	if !acc.QuotaStale || acc.Status != StatusActive {
		t.Fatalf("probe failure should mark quota stale without disabling session: %+v", acc)
	}
}

func TestQuotaSessionLeavesSpentAccountAndSmartUsesWeeklyReset(t *testing.T) {
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	m, err := NewManager(Options{DataDir: t.TempDir(), HostHome: t.TempDir(), Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	a := createTestAccountWithToken(t, m, "a@example.com", "a", "r", now.Add(time.Hour))
	b := createTestAccountWithToken(t, m, "b@example.com", "b", "r", now.Add(time.Hour))
	m.mu.Lock()
	for i := range m.index.Accounts {
		acc := &m.index.Accounts[i]
		if acc.ID == SystemAccountID {
			acc.On = false
			continue
		}
		short, weekly := now.Add(time.Hour), now.Add(6*24*time.Hour)
		if acc.ID == b {
			short, weekly = now.Add(2*time.Hour), now.Add(24*time.Hour)
		}
		acc.QuotaReadAt = now.Format(time.RFC3339)
		acc.Quota = map[string]QuotaGroup{
			quota.GroupGemini:         {UsedPercent: 20, ResetAt: short.Format(time.RFC3339)},
			quota.GroupGemini + " 7d": {UsedPercent: 10, ResetAt: weekly.Format(time.RFC3339)},
		}
	}
	m.mu.Unlock()
	picked, _, _, err := m.Route("new", "gemini-3-flash", nil)
	if err != nil || picked != b {
		t.Fatalf("smart should prefer earlier weekly reset: %s, %v", picked, err)
	}
	m.mu.Lock()
	for i := range m.index.Accounts {
		if m.index.Accounts[i].ID == b {
			m.index.Accounts[i].Quota[quota.GroupGemini] = QuotaGroup{UsedPercent: 100}
		}
	}
	m.mu.Unlock()
	picked, _, _, err = m.Route("new", "gemini-3-flash", nil)
	if err != nil || picked != a {
		t.Fatalf("session stayed on exhausted account: %s, %v", picked, err)
	}
}

func TestQuotaActivePollAndSpawnSemantics(t *testing.T) {
	now := time.Now()
	var mu sync.Mutex
	var calls []struct {
		id    string
		env   []string
		args  []string
		spawn bool
	}

	m, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		Now:      func() time.Time { return now },
		QuotaProbe: func(_ context.Context, accountID string, env, args []string, spawn bool) (quota.Result, error) {
			mu.Lock()
			calls = append(calls, struct {
				id    string
				env   []string
				args  []string
				spawn bool
			}{
				id:    accountID,
				env:   append([]string(nil), env...),
				args:  append([]string(nil), args...),
				spawn: spawn,
			})
			mu.Unlock()
			return mockQuotaResult(), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	id := createTestAccountWithToken(t, m, "active@example.com", "valid", "r", now.Add(time.Hour))

	// 1. 手动 RefreshQuota 传 spawn=true，且 env/args 来自 buildRuntimeEnv（含 --gemini_dir=）
	if err := m.RefreshQuota(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if len(calls) != 1 || !calls[0].spawn || calls[0].id != id {
		t.Fatalf("expected 1 spawn=true call for %s, got %+v", id, calls)
	}
	wantGeminiArg := "--gemini_dir=" + filepath.Join(m.accountHomeDir(id), ".gemini")
	if !slices.Contains(calls[0].args, wantGeminiArg) {
		t.Fatalf("expected args to contain %q, got %v", wantGeminiArg, calls[0].args)
	}
	if !slices.Contains(calls[0].env, "HOME="+m.accountHomeDir(id)) {
		t.Fatalf("expected env to contain isolated HOME, got %v", calls[0].env)
	}
	mu.Unlock()

	// 2. 非活跃账号即使过了 1 分钟，轮询也不触发刷新
	now = now.Add(time.Minute)
	m.pollActiveQuota(context.Background())
	mu.Lock()
	if len(calls) != 1 {
		t.Fatalf("inactive account should not be polled, got %d calls", len(calls))
	}
	mu.Unlock()

	// 3. 活跃账号未满 1 分钟不触发，满 1 分钟后轮询传 spawn=false
	end := m.QuotaUse(id)
	now = now.Add(30 * time.Second)
	m.pollActiveQuota(context.Background())
	mu.Lock()
	if len(calls) != 2 || calls[1].spawn {
		t.Fatalf("expected active poll call with spawn=false, got %+v", calls)
	}
	mu.Unlock()

	// 刚刷新过，未满 1 分钟再次轮询不触发
	now = now.Add(30 * time.Second)
	m.pollActiveQuota(context.Background())
	mu.Lock()
	if len(calls) != 2 {
		t.Fatalf("expected no poll before 1m elapsed, got %d calls", len(calls))
	}
	mu.Unlock()
	end()
}

func TestStartQuotaPollerDoesNotPollOnStartup(t *testing.T) {
	var calls int32
	m, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
			atomic.AddInt32(&calls, 1)
			return mockQuotaResult(), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := m.StartQuotaPoller(ctx)
	time.Sleep(50 * time.Millisecond)
	cancel()
	<-done
	if atomic.LoadInt32(&calls) != 0 {
		t.Fatalf("StartQuotaPoller must not run full refresh on startup, got %d calls", calls)
	}
}

func TestEffectiveQuotaResetBoundary(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	q := QuotaGroup{UsedPercent: 100, ResetAt: now.Format(time.RFC3339)}
	if got := EffectiveQuota(q, now.Add(-time.Minute).Format(time.RFC3339), now); got.UsedPercent != 0 {
		t.Fatal("quota not reset at reset boundary")
	}
	if got := EffectiveQuota(q, "", now); got.UsedPercent != 100 {
		t.Fatal("unknown read time must not imply a reset")
	}
}
