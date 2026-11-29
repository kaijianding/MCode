package accounts

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mcode/internal/providers/agy/quota"
)

func stubIsolatedLoginAvailable(t *testing.T, available bool) {
	t.Helper()
	old := isolatedLoginAvailable
	t.Cleanup(func() { isolatedLoginAvailable = old })
	isolatedLoginAvailable = func(context.Context, string) bool { return available }
}

func TestRefreshQuotaIsolatedWithoutCredentialsSkipsProbe(t *testing.T) {
	stubIsolatedLoginAvailable(t, false)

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

	accID := createTestAccountWithToken(t, mgr, "missing-iso@example.com", "tok", "rtok", time.Now().Add(time.Hour))
	err = mgr.RefreshQuota(context.Background(), accID)
	if !errors.Is(err, ErrQuotaAuth) {
		t.Fatalf("RefreshQuota err = %v, want ErrQuotaAuth", err)
	}
	if !strings.Contains(err.Error(), "登录凭据缺失，请重新登录") {
		t.Fatalf("RefreshQuota err = %v, want missing credentials message", err)
	}
	if probeCalled {
		t.Fatal("expected QuotaProbe not to be called when isolated login is unavailable")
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

func TestAdoptTerminalLoginWithoutCredentialsSkipsProbe(t *testing.T) {
	stubIsolatedLoginAvailable(t, false)

	probeCalled := false
	mgr, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
			probeCalled = true
			return quota.Result{Email: "probe@example.com"}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	id, _, _, err := mgr.TerminalLogin()
	if err != nil {
		t.Fatalf("TerminalLogin: %v", err)
	}
	beforeCount := len(mgr.List())

	_, err = mgr.AdoptTerminalLogin(context.Background(), id)
	if err == nil {
		t.Fatal("expected AdoptTerminalLogin error when isolated login is unavailable")
	}
	if !strings.Contains(err.Error(), "未检测到 agy 登录，请先在终端用上方命令完成登录") {
		t.Fatalf("unexpected error: %v", err)
	}
	if probeCalled {
		t.Fatal("expected QuotaProbe not to be called when isolated login is unavailable")
	}
	if got := len(mgr.List()); got != beforeCount {
		t.Fatalf("account count = %d, want %d", got, beforeCount)
	}
	if _, ok := mgr.Get(id); ok {
		t.Fatalf("account %s should not be created", id)
	}
}

func TestIsolatedLoginAvailableTokenFile(t *testing.T) {
	oldGoos := goos
	t.Cleanup(func() { goos = oldGoos })
	goos = "darwin"

	if isolatedLoginAvailable(context.Background(), "") {
		t.Fatal("empty home should return false")
	}

	home := t.TempDir()
	if isolatedLoginAvailable(context.Background(), home) {
		t.Fatal("empty home dir without token file or keychain should return false")
	}

	tokenPath := SystemTokenPath(home)
	if err := os.MkdirAll(filepath.Dir(tokenPath), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(OAuthTokenFile{
		Token: OAuthTokenData{AccessToken: "access", RefreshToken: "refresh"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tokenPath, data, 0o600); err != nil {
		t.Fatal(err)
	}

	if !isolatedLoginAvailable(context.Background(), home) {
		t.Fatal("home with valid token file should return true")
	}
}
