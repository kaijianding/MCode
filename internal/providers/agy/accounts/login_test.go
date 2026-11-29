package accounts

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"mcode/internal/providers/agy/quota"
)

func stubLoginDeps(t *testing.T) {
	t.Helper()
	oldPrepare := prepareKeychain
	oldSysCheck := systemKeychainHasEntry
	t.Cleanup(func() {
		prepareKeychain = oldPrepare
		systemKeychainHasEntry = oldSysCheck
	})
	prepareKeychain = func(string) error { return nil }
	systemKeychainHasEntry = func(context.Context) bool { return false }
}

func envValue(env []string, key string) string {
	prefix := key + "="
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			return strings.TrimPrefix(entry, prefix)
		}
	}
	return ""
}

func TestManagerLoginNewAccount(t *testing.T) {
	stubLoginDeps(t)
	fixedNow := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	resetAt := time.Date(2026, 11, 29, 15, 0, 0, 0, time.UTC)

	var gotID string
	var gotArgs []string
	var gotSpawn bool
	mgr, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		Now:      func() time.Time { return fixedNow },
		QuotaProbe: func(_ context.Context, accountID string, _ []string, args []string, spawn bool) (quota.Result, error) {
			gotID = accountID
			gotArgs = slices.Clone(args)
			gotSpawn = spawn
			return quota.Result{
				Email:     "oneclick@example.com",
				Name:      "OneClick User",
				ProjectID: "proj-login",
				Tier:      "Google AI Pro",
				Groups: map[string]quota.Bucket{
					quota.GroupGemini: {UsedPercent: 18.5, ResetAt: resetAt},
				},
			}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}

	acc, err := mgr.Login(context.Background(), "")
	if err != nil {
		t.Fatalf("Login failed: %v", err)
	}
	if !gotSpawn {
		t.Fatalf("QuotaProbe spawn = false, want true")
	}
	if gotID == "" || acc.ID != gotID {
		t.Fatalf("acc.ID = %q, want %q", acc.ID, gotID)
	}
	wantGeminiArg := "--gemini_dir=" + filepath.Join(mgr.accountHomeDir(acc.ID), ".gemini")
	if !slices.Contains(gotArgs, wantGeminiArg) {
		t.Errorf("QuotaProbe args = %v, want containing %q", gotArgs, wantGeminiArg)
	}
	if acc.Email != "oneclick@example.com" || acc.Name != "OneClick User" {
		t.Errorf("unexpected email/name: %+v", acc)
	}
	if acc.ProjectID != "proj-login" || acc.Tier != "Google AI Pro" {
		t.Errorf("unexpected project/tier: %+v", acc)
	}
	if acc.QuotaReadAt != fixedNow.Format(time.RFC3339) {
		t.Errorf("QuotaReadAt = %q, want %q", acc.QuotaReadAt, fixedNow.Format(time.RFC3339))
	}
	if g, ok := acc.Quota[quota.GroupGemini]; !ok || g.UsedPercent != 18.5 || g.ResetAt != resetAt.Format(time.RFC3339) {
		t.Errorf("unexpected Quota[%q]: %+v (ok=%v)", quota.GroupGemini, g, ok)
	}
	if _, err := os.Stat(mgr.accountDir(acc.ID)); err != nil {
		t.Errorf("expected account dir to exist: %v", err)
	}
	if len(mgr.List()) != 2 {
		t.Errorf("expected 2 accounts, got %d", len(mgr.List()))
	}
}

func TestManagerLoginAuthErrorCleansTempDir(t *testing.T) {
	stubLoginDeps(t)
	var probedID string
	var gotSpawn bool
	mgr, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		QuotaProbe: func(_ context.Context, accountID string, _ []string, _ []string, spawn bool) (quota.Result, error) {
			probedID = accountID
			gotSpawn = spawn
			return quota.Result{}, fmt.Errorf("%w: authenticate failed", ErrQuotaAuth)
		},
	})
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}
	beforeCount := len(mgr.List())

	_, err = mgr.Login(context.Background(), "")
	if err == nil {
		t.Fatal("expected error when QuotaProbe returns ErrQuotaAuth")
	}
	if !gotSpawn {
		t.Errorf("QuotaProbe spawn = false, want true")
	}
	if !errors.Is(err, ErrQuotaAuth) {
		t.Errorf("expected wrapped ErrQuotaAuth, got %v", err)
	}
	if !strings.Contains(err.Error(), "agy 登录未完成") {
		t.Errorf("unexpected error message: %v", err)
	}
	if probedID == "" {
		t.Fatal("expected QuotaProbe to receive tempID")
	}
	if _, statErr := os.Stat(mgr.accountDir(probedID)); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("expected temp dir %s removed, got err=%v", mgr.accountDir(probedID), statErr)
	}
	if len(mgr.List()) != beforeCount {
		t.Errorf("expected account count %d, got %d", beforeCount, len(mgr.List()))
	}
}

func TestManagerLoginCancelCleansTempDir(t *testing.T) {
	stubLoginDeps(t)
	started := make(chan string, 1)
	mgr, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		QuotaProbe: func(ctx context.Context, accountID string, _ []string, _ []string, spawn bool) (quota.Result, error) {
			if !spawn {
				return quota.Result{}, errors.New("expected spawn=true")
			}
			started <- accountID
			<-ctx.Done()
			return quota.Result{}, ctx.Err()
		},
	})
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}
	beforeCount := len(mgr.List())

	ctx, cancel := context.WithCancel(context.Background())
	type result struct {
		err error
	}
	done := make(chan result, 1)
	go func() {
		_, err := mgr.Login(ctx, "")
		done <- result{err: err}
	}()

	tempID := <-started
	cancel()

	res := <-done
	if !errors.Is(res.err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", res.err)
	}
	if _, statErr := os.Stat(mgr.accountDir(tempID)); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("expected temp dir %s removed, got err=%v", mgr.accountDir(tempID), statErr)
	}
	if len(mgr.List()) != beforeCount {
		t.Errorf("expected account count %d, got %d", beforeCount, len(mgr.List()))
	}
}

func TestManagerLoginTimeoutCleansTempDir(t *testing.T) {
	stubLoginDeps(t)
	oldTimeout := loginTimeout
	loginTimeout = 25 * time.Millisecond
	t.Cleanup(func() { loginTimeout = oldTimeout })

	var probedID string
	mgr, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		QuotaProbe: func(ctx context.Context, accountID string, _ []string, _ []string, _ bool) (quota.Result, error) {
			probedID = accountID
			<-ctx.Done()
			return quota.Result{}, ctx.Err()
		},
	})
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}

	_, err = mgr.Login(context.Background(), "")
	if err == nil || !strings.Contains(err.Error(), "登录超时") {
		t.Fatalf("expected timeout message, got %v", err)
	}
	if _, statErr := os.Stat(mgr.accountDir(probedID)); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("expected temp dir %s removed, got err=%v", mgr.accountDir(probedID), statErr)
	}
}

func TestManagerLoginReloginEmailMismatchCleansTempDir(t *testing.T) {
	stubLoginDeps(t)
	var probedID string
	var gotSpawn bool
	mgr, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		QuotaProbe: func(_ context.Context, accountID string, _ []string, _ []string, spawn bool) (quota.Result, error) {
			probedID = accountID
			gotSpawn = spawn
			return quota.Result{Email: "other@example.com", Name: "Other"}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}

	existing, err := mgr.mergeAndSaveAccount(OAuthTokenFile{
		AuthMethod: "consumer",
		Token:      OAuthTokenData{AccessToken: "old-token"},
	}, "target@example.com", "Target")
	if err != nil {
		t.Fatalf("mergeAndSaveAccount failed: %v", err)
	}
	beforeCount := len(mgr.List())

	_, err = mgr.Login(context.Background(), existing.ID)
	if !errors.Is(err, ErrReloginEmailMismatch) {
		t.Fatalf("expected ErrReloginEmailMismatch, got %v", err)
	}
	if !gotSpawn {
		t.Errorf("QuotaProbe spawn = false, want true")
	}
	if _, statErr := os.Stat(mgr.accountDir(probedID)); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("expected temp dir %s removed, got err=%v", mgr.accountDir(probedID), statErr)
	}
	if len(mgr.List()) != beforeCount {
		t.Errorf("expected account count %d, got %d", beforeCount, len(mgr.List()))
	}
}

func TestManagerLoginReloginSameEmailMergesIntoTarget(t *testing.T) {
	stubLoginDeps(t)
	resetAt := time.Date(2026, 11, 29, 17, 0, 0, 0, time.UTC)
	wantKeychain := []byte("relogin-keychain-db")

	var probedID string
	var gotSpawn bool
	mgr, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		QuotaProbe: func(_ context.Context, accountID string, env []string, _ []string, spawn bool) (quota.Result, error) {
			probedID = accountID
			gotSpawn = spawn
			homeDir := envValue(env, "HOME")
			if homeDir == "" {
				return quota.Result{}, errors.New("missing HOME in env")
			}
			kcPath := filepath.Join(homeDir, "Library", "Keychains", "account.keychain-db")
			if err := os.MkdirAll(filepath.Dir(kcPath), dirPerm0700); err != nil {
				return quota.Result{}, err
			}
			if err := os.WriteFile(kcPath, wantKeychain, filePerm0600); err != nil {
				return quota.Result{}, err
			}
			return quota.Result{
				Email: "SAME@example.com",
				Name:  "Updated Name",
				Tier:  "Google AI Ultra",
				Groups: map[string]quota.Bucket{
					quota.GroupGemini: {UsedPercent: 33, ResetAt: resetAt},
				},
			}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}

	existing, err := mgr.mergeAndSaveAccount(OAuthTokenFile{
		AuthMethod: "consumer",
		Token:      OAuthTokenData{AccessToken: "old-token"},
	}, "same@example.com", "")
	if err != nil {
		t.Fatalf("mergeAndSaveAccount failed: %v", err)
	}
	beforeCount := len(mgr.List())

	acc, err := mgr.Login(context.Background(), existing.ID)
	if err != nil {
		t.Fatalf("Login relogin failed: %v", err)
	}
	if !gotSpawn {
		t.Errorf("QuotaProbe spawn = false, want true")
	}
	if acc.ID != existing.ID {
		t.Fatalf("acc.ID = %q, want %q", acc.ID, existing.ID)
	}
	if len(mgr.List()) != beforeCount {
		t.Fatalf("expected account count %d, got %d", beforeCount, len(mgr.List()))
	}
	if _, statErr := os.Stat(mgr.accountDir(probedID)); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("expected temp dir %s removed, got err=%v", mgr.accountDir(probedID), statErr)
	}
	dstKeychain := filepath.Join(mgr.accountHomeDir(existing.ID), "Library", "Keychains", "account.keychain-db")
	gotKeychain, err := os.ReadFile(dstKeychain)
	if err != nil {
		t.Fatalf("read dst keychain: %v", err)
	}
	if string(gotKeychain) != string(wantKeychain) {
		t.Errorf("dst keychain = %q, want %q", gotKeychain, wantKeychain)
	}
	if acc.Name != "Updated Name" || acc.Tier != "Google AI Ultra" {
		t.Errorf("unexpected metadata: %+v", acc)
	}
	if g := acc.Quota[quota.GroupGemini]; g.UsedPercent != 33 {
		t.Errorf("expected quota 33, got %+v", g)
	}
}

func TestManagerLoginErrors(t *testing.T) {
	stubLoginDeps(t)

	t.Run("system account", func(t *testing.T) {
		mgr, err := NewManager(Options{
			DataDir:  t.TempDir(),
			HostHome: t.TempDir(),
			QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
				return quota.Result{Email: "sys@example.com"}, nil
			},
		})
		if err != nil {
			t.Fatalf("NewManager failed: %v", err)
		}
		if _, err := mgr.Login(context.Background(), SystemAccountID); err == nil {
			t.Fatal("expected error for system account")
		}
	})

	t.Run("missing target account", func(t *testing.T) {
		called := false
		mgr, err := NewManager(Options{
			DataDir:  t.TempDir(),
			HostHome: t.TempDir(),
			QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
				called = true
				return quota.Result{Email: "a@example.com"}, nil
			},
		})
		if err != nil {
			t.Fatalf("NewManager failed: %v", err)
		}
		_, err = mgr.Login(context.Background(), "missing-id")
		if !errors.Is(err, ErrAccountNotFound) {
			t.Fatalf("expected ErrAccountNotFound, got %v", err)
		}
		if called {
			t.Fatal("QuotaProbe should not be called when targetID does not exist")
		}
	})

	t.Run("nil QuotaProbe", func(t *testing.T) {
		mgr, err := NewManager(Options{DataDir: t.TempDir(), HostHome: t.TempDir()})
		if err != nil {
			t.Fatalf("NewManager failed: %v", err)
		}
		if _, err := mgr.Login(context.Background(), ""); err == nil {
			t.Fatal("expected error when QuotaProbe is nil")
		}
	})

	t.Run("empty email cleans temp dir", func(t *testing.T) {
		var probedID string
		mgr, err := NewManager(Options{
			DataDir:  t.TempDir(),
			HostHome: t.TempDir(),
			QuotaProbe: func(_ context.Context, accountID string, _ []string, _ []string, _ bool) (quota.Result, error) {
				probedID = accountID
				return quota.Result{}, nil
			},
		})
		if err != nil {
			t.Fatalf("NewManager failed: %v", err)
		}
		if _, err := mgr.Login(context.Background(), ""); err == nil {
			t.Fatal("expected error when probe returns empty email")
		}
		if _, statErr := os.Stat(mgr.accountDir(probedID)); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("expected temp dir %s removed, got err=%v", mgr.accountDir(probedID), statErr)
		}
	})
}
