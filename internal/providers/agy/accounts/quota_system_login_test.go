package accounts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mcode/internal/providers/agy/quota"
)

func stubSystemKeychainEntry(t *testing.T, present bool) {
	t.Helper()
	old := systemKeychainHasEntry
	t.Cleanup(func() { systemKeychainHasEntry = old })
	systemKeychainHasEntry = func(context.Context) bool { return present }
}

func TestRefreshQuotaSystemNotLoggedInSkipsProbe(t *testing.T) {
	stubSystemKeychainEntry(t, false)

	probeCalled := false
	mgr, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
			probeCalled = true
			return mockQuotaResult(), nil
		},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	err = mgr.RefreshQuota(context.Background(), SystemAccountID)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("RefreshQuota err = %v, want fs.ErrNotExist", err)
	}
	if probeCalled {
		t.Fatal("expected QuotaProbe not to be called when system is not logged in")
	}

	acc, ok := mgr.Get(SystemAccountID)
	if !ok {
		t.Fatal("system account not found")
	}
	if acc.Status != StatusActive {
		t.Fatalf("Status = %q, want %q", acc.Status, StatusActive)
	}
	if !acc.QuotaStale {
		t.Fatal("expected QuotaStale true")
	}
}

func TestRefreshQuotaSystemAuthErrorKeepsActive(t *testing.T) {
	stubSystemKeychainEntry(t, false)

	hostHome := t.TempDir()
	tokenPath := SystemTokenPath(hostHome)
	if err := os.MkdirAll(filepath.Dir(tokenPath), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(OAuthTokenFile{Token: OAuthTokenData{AccessToken: "access", RefreshToken: "refresh"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tokenPath, data, 0o600); err != nil {
		t.Fatal(err)
	}

	probeCalled := false
	mgr, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: hostHome,
		QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
			probeCalled = true
			return quota.Result{}, fmt.Errorf("%w: acp authenticate failed", ErrQuotaAuth)
		},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	err = mgr.RefreshQuota(context.Background(), SystemAccountID)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("RefreshQuota err = %v, want fs.ErrNotExist", err)
	}
	if !errors.Is(err, ErrQuotaAuth) {
		t.Fatalf("RefreshQuota err = %v, want ErrQuotaAuth", err)
	}
	if !probeCalled {
		t.Fatal("expected QuotaProbe to be called when host token file exists")
	}

	acc, ok := mgr.Get(SystemAccountID)
	if !ok {
		t.Fatal("system account not found")
	}
	if acc.Status != StatusActive {
		t.Fatalf("Status = %q, want %q", acc.Status, StatusActive)
	}
	if !acc.QuotaStale {
		t.Fatal("expected QuotaStale true")
	}
}

func TestRefreshQuotaIsolatedAuthErrorMarksInvalid(t *testing.T) {
	stubSystemKeychainEntry(t, false)

	mgr, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
			return quota.Result{}, fmt.Errorf("%w: acp authenticate failed", ErrQuotaAuth)
		},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	accID := createTestAccountWithToken(t, mgr, "iso-auth@example.com", "tok", "rtok", time.Now().Add(time.Hour))
	err = mgr.RefreshQuota(context.Background(), accID)
	if !errors.Is(err, ErrQuotaAuth) {
		t.Fatalf("RefreshQuota err = %v, want ErrQuotaAuth", err)
	}
	if errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("isolated account error should not wrap fs.ErrNotExist: %v", err)
	}

	acc, ok := mgr.Get(accID)
	if !ok {
		t.Fatalf("account %s not found", accID)
	}
	if acc.Status != StatusInvalid {
		t.Fatalf("Status = %q, want %q", acc.Status, StatusInvalid)
	}
	if !acc.QuotaStale {
		t.Fatal("expected QuotaStale true")
	}
}
