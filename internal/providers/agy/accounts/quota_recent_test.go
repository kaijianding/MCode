package accounts

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"mcode/internal/providers/agy/quota"
)

func lastUsedOf(t *testing.T, m *Manager, id string) string {
	t.Helper()
	acc, ok := m.Get(id)
	if !ok {
		t.Fatalf("account %s missing", id)
	}
	return acc.LastUsedAt
}

func TestQuotaUseRecordsLastUsed(t *testing.T) {
	now := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	opts := Options{DataDir: dir, HostHome: t.TempDir(), Now: func() time.Time { return now }}
	m, err := NewManager(opts)
	if err != nil {
		t.Fatal(err)
	}
	id := createTestAccountWithToken(t, m, "used@example.com", "a", "r", now.Add(time.Hour))

	end := m.QuotaUse(id)
	if got, want := lastUsedOf(t, m, id), now.Format(time.RFC3339); got != want {
		t.Fatalf("LastUsedAt after QuotaUse = %q, want %q", got, want)
	}
	reloaded, err := NewManager(opts)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := lastUsedOf(t, reloaded, id), now.Format(time.RFC3339); got != want {
		t.Fatalf("LastUsedAt not persisted: %q, want %q", got, want)
	}

	now = now.Add(10 * time.Minute)
	end()
	if got, want := lastUsedOf(t, m, id), now.Format(time.RFC3339); got != want {
		t.Fatalf("LastUsedAt after release = %q, want %q", got, want)
	}

	// 账号不在索引里时什么也不做。
	m.QuotaUse("missing")()
}

func TestRefreshRecentQuota(t *testing.T) {
	now := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	var probed []string
	m, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		Now:      func() time.Time { return now },
		QuotaProbe: func(_ context.Context, id string, _, _ []string, _ bool) (quota.Result, error) {
			mu.Lock()
			probed = append(probed, id)
			mu.Unlock()
			return mockQuotaResult(), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	exp := now.Add(time.Hour)
	a := createTestAccountWithToken(t, m, "a@example.com", "a", "r", exp)
	b := createTestAccountWithToken(t, m, "b@example.com", "b", "r", exp)
	c := createTestAccountWithToken(t, m, "c@example.com", "c", "r", exp)
	d := createTestAccountWithToken(t, m, "d@example.com", "d", "r", exp)

	endC := m.QuotaUse(c)
	defer endC()
	set := map[string]string{
		a: now.Add(-time.Hour).Format(time.RFC3339),
		b: now.Add(-48 * time.Hour).Format(time.RFC3339),
		c: "",
		d: "not-a-time",
	}
	m.mu.Lock()
	for i := range m.index.Accounts {
		if v, ok := set[m.index.Accounts[i].ID]; ok {
			m.index.Accounts[i].LastUsedAt = v
		}
	}
	m.mu.Unlock()

	take := func() []string {
		mu.Lock()
		defer mu.Unlock()
		got := slices.Clone(probed)
		probed = nil
		slices.Sort(got)
		return got
	}

	_ = m.RefreshRecentQuota(context.Background())
	want := []string{a, c}
	slices.Sort(want)
	if got := take(); !slices.Equal(got, want) {
		t.Fatalf("RefreshRecentQuota probed %v, want %v", got, want)
	}

	// 越过 15s 防抖后，手动刷新仍覆盖全部有效账号。
	now = now.Add(time.Minute)
	_ = m.RefreshQuota(context.Background(), "")
	got := take()
	for _, id := range []string{a, b, c, d} {
		if !slices.Contains(got, id) {
			t.Fatalf("RefreshQuota(\"\") probed %v, missing %s", got, id)
		}
	}
}
