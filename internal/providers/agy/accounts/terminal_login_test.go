package accounts

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"mcode/internal/providers/agy/quota"
)

func TestAdoptTerminalLoginUsesProbeWithoutTokenFile(t *testing.T) {
	stubIsolatedLoginAvailable(t, true)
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
				Email:     "probe@example.com",
				Name:      "Probe User",
				ProjectID: "proj-1",
				Tier:      "Google AI Pro",
				Groups: map[string]quota.Bucket{
					quota.GroupGemini: {UsedPercent: 12.5, ResetAt: resetAt},
				},
			}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}

	id, _, _, err := mgr.TerminalLogin()
	if err != nil {
		t.Fatalf("TerminalLogin failed: %v", err)
	}

	acc, err := mgr.AdoptTerminalLogin(context.Background(), id)
	if err != nil {
		t.Fatalf("AdoptTerminalLogin failed: %v", err)
	}

	if gotID != id {
		t.Errorf("QuotaProbe accountID = %q, want %q", gotID, id)
	}
	if !gotSpawn {
		t.Errorf("QuotaProbe spawn = false, want true")
	}
	wantGeminiArg := "--gemini_dir=" + filepath.Join(mgr.accountHomeDir(id), ".gemini")
	if !slices.Contains(gotArgs, wantGeminiArg) {
		t.Errorf("QuotaProbe args = %v, want containing %q", gotArgs, wantGeminiArg)
	}

	if acc.ID != id {
		t.Errorf("acc.ID = %q, want %q", acc.ID, id)
	}
	if acc.Email != "probe@example.com" {
		t.Errorf("acc.Email = %q, want probe@example.com", acc.Email)
	}
	if acc.Name != "Probe User" {
		t.Errorf("acc.Name = %q, want Probe User", acc.Name)
	}
	if acc.Tier != "Google AI Pro" || acc.ProjectID != "proj-1" {
		t.Errorf("unexpected tier/project: tier=%q project=%q", acc.Tier, acc.ProjectID)
	}
	if acc.QuotaStale {
		t.Errorf("expected QuotaStale=false")
	}
	if acc.QuotaReadAt != fixedNow.Format(time.RFC3339) {
		t.Errorf("QuotaReadAt = %q, want %q", acc.QuotaReadAt, fixedNow.Format(time.RFC3339))
	}
	g, ok := acc.Quota[quota.GroupGemini]
	if !ok || g.UsedPercent != 12.5 || g.ResetAt != resetAt.Format(time.RFC3339) {
		t.Errorf("unexpected Quota[%q]: %+v (ok=%v)", quota.GroupGemini, g, ok)
	}
}

func TestAdoptTerminalLoginNotLoggedIn(t *testing.T) {
	stubIsolatedLoginAvailable(t, true)
	mgr, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
			return quota.Result{}, ErrQuotaAuth
		},
	})
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}

	id, _, _, err := mgr.TerminalLogin()
	if err != nil {
		t.Fatalf("TerminalLogin failed: %v", err)
	}
	beforeCount := len(mgr.List())

	_, err = mgr.AdoptTerminalLogin(context.Background(), id)
	if err == nil {
		t.Fatal("expected error when QuotaProbe returns ErrQuotaAuth")
	}
	if !errors.Is(err, ErrQuotaAuth) {
		t.Errorf("expected wrapped ErrQuotaAuth, got %v", err)
	}
	if !strings.Contains(err.Error(), "未检测到 agy 登录") {
		t.Errorf("unexpected error message: %v", err)
	}
	if got := len(mgr.List()); got != beforeCount {
		t.Errorf("expected account count %d, got %d", beforeCount, got)
	}
}

func TestAdoptTerminalLoginDuplicateCopiesKeychain(t *testing.T) {
	stubIsolatedLoginAvailable(t, true)
	resetAt := time.Date(2026, 11, 29, 16, 0, 0, 0, time.UTC)
	mgr, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
			return quota.Result{
				Email: "dup@example.com",
				Name:  "Dup User",
				Tier:  "Google AI Ultra",
				Groups: map[string]quota.Bucket{
					quota.GroupGemini: {UsedPercent: 25, ResetAt: resetAt},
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
	}, "dup@example.com", "")
	if err != nil {
		t.Fatalf("mergeAndSaveAccount failed: %v", err)
	}

	tempID, _, _, err := mgr.TerminalLogin()
	if err != nil {
		t.Fatalf("TerminalLogin failed: %v", err)
	}
	srcKeychain := filepath.Join(mgr.accountHomeDir(tempID), "Library", "Keychains", "account.keychain-db")
	if err := os.MkdirAll(filepath.Dir(srcKeychain), dirPerm0700); err != nil {
		t.Fatalf("mkdir src keychains: %v", err)
	}
	wantKeychain := []byte("mock-keychain-db-bytes")
	if err := os.WriteFile(srcKeychain, wantKeychain, filePerm0600); err != nil {
		t.Fatalf("write src keychain: %v", err)
	}

	acc, err := mgr.AdoptTerminalLogin(context.Background(), tempID)
	if err != nil {
		t.Fatalf("AdoptTerminalLogin failed: %v", err)
	}
	if acc.ID != existing.ID {
		t.Errorf("acc.ID = %q, want %q", acc.ID, existing.ID)
	}
	if acc.Name != "Dup User" || acc.Tier != "Google AI Ultra" {
		t.Errorf("unexpected updated account metadata: name=%q tier=%q", acc.Name, acc.Tier)
	}
	if g := acc.Quota[quota.GroupGemini]; g.UsedPercent != 25 {
		t.Errorf("expected copied quota 25, got %v", g)
	}

	dstKeychain := filepath.Join(mgr.accountHomeDir(existing.ID), "Library", "Keychains", "account.keychain-db")
	gotKeychain, err := os.ReadFile(dstKeychain)
	if err != nil {
		t.Fatalf("read dst keychain: %v", err)
	}
	if string(gotKeychain) != string(wantKeychain) {
		t.Errorf("dst keychain = %q, want %q", gotKeychain, wantKeychain)
	}

	dstLoginLink := filepath.Join(filepath.Dir(dstKeychain), "login.keychain-db")
	target, err := os.Readlink(dstLoginLink)
	if err != nil {
		t.Fatalf("readlink login.keychain-db: %v", err)
	}
	if target != "account.keychain-db" {
		t.Errorf("login.keychain-db target = %q, want account.keychain-db", target)
	}

	if _, err := os.Stat(mgr.accountDir(tempID)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected temp dir %s removed, got err=%v", mgr.accountDir(tempID), err)
	}

	dupCount := 0
	for _, a := range mgr.List() {
		if strings.EqualFold(a.Email, "dup@example.com") {
			dupCount++
		}
	}
	if dupCount != 1 {
		t.Errorf("expected 1 account for dup@example.com, got %d", dupCount)
	}
}

func TestAdoptTerminalLoginDuplicateCopiesTokenFile(t *testing.T) {
	mgr, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
			return quota.Result{Email: "tok@example.com"}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}

	existing, err := mgr.mergeAndSaveAccount(OAuthTokenFile{
		AuthMethod: "consumer",
		Token:      OAuthTokenData{AccessToken: "old-token"},
	}, "tok@example.com", "Tok")
	if err != nil {
		t.Fatalf("mergeAndSaveAccount failed: %v", err)
	}

	tempID, _, _, err := mgr.TerminalLogin()
	if err != nil {
		t.Fatalf("TerminalLogin failed: %v", err)
	}
	srcToken := filepath.Join(mgr.accountHomeDir(tempID), ".gemini", "antigravity-cli", "antigravity-oauth-token")
	wantToken := []byte(`{"auth_method":"consumer","token":{"access_token":"new-token"}}`)
	if err := os.WriteFile(srcToken, wantToken, filePerm0600); err != nil {
		t.Fatalf("write src token: %v", err)
	}

	acc, err := mgr.AdoptTerminalLogin(context.Background(), tempID)
	if err != nil {
		t.Fatalf("AdoptTerminalLogin failed: %v", err)
	}
	if acc.ID != existing.ID {
		t.Errorf("acc.ID = %q, want %q", acc.ID, existing.ID)
	}

	dstToken := filepath.Join(mgr.accountHomeDir(existing.ID), ".gemini", "antigravity-cli", "antigravity-oauth-token")
	gotToken, err := os.ReadFile(dstToken)
	if err != nil {
		t.Fatalf("read dst token: %v", err)
	}
	if string(gotToken) != string(wantToken) {
		t.Errorf("dst token = %q, want %q", gotToken, wantToken)
	}
}

func TestAdoptTerminalLoginDuplicateRequiresCredentials(t *testing.T) {
	stubIsolatedLoginAvailable(t, true)
	mgr, err := NewManager(Options{
		DataDir:  t.TempDir(),
		HostHome: t.TempDir(),
		QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
			return quota.Result{Email: "empty@example.com", Tier: "New Tier"}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}

	existing, err := mgr.mergeAndSaveAccount(OAuthTokenFile{
		AuthMethod: "consumer",
		Token:      OAuthTokenData{AccessToken: "keep-token"},
	}, "empty@example.com", "Keep")
	if err != nil {
		t.Fatalf("mergeAndSaveAccount failed: %v", err)
	}

	tempID, _, _, err := mgr.TerminalLogin()
	if err != nil {
		t.Fatalf("TerminalLogin failed: %v", err)
	}

	if _, err := mgr.AdoptTerminalLogin(context.Background(), tempID); err == nil {
		t.Fatal("expected error when temp home has neither keychain nor token file")
	}

	got, ok := mgr.Get(existing.ID)
	if !ok {
		t.Fatalf("existing account %s missing", existing.ID)
	}
	if got.Tier != "" {
		t.Errorf("existing account tier modified on error: got %q", got.Tier)
	}
}

func TestAdoptTerminalLoginErrors(t *testing.T) {
	t.Run("nil QuotaProbe", func(t *testing.T) {
		mgr, err := NewManager(Options{DataDir: t.TempDir(), HostHome: t.TempDir()})
		if err != nil {
			t.Fatalf("NewManager failed: %v", err)
		}
		if _, err := mgr.AdoptTerminalLogin(context.Background(), "temp-id"); err == nil {
			t.Fatal("expected error when QuotaProbe is nil")
		}
	})

	t.Run("empty email", func(t *testing.T) {
		stubIsolatedLoginAvailable(t, true)
		mgr, err := NewManager(Options{
			DataDir:  t.TempDir(),
			HostHome: t.TempDir(),
			QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
				return quota.Result{}, nil
			},
		})
		if err != nil {
			t.Fatalf("NewManager failed: %v", err)
		}
		id, _, _, err := mgr.TerminalLogin()
		if err != nil {
			t.Fatalf("TerminalLogin failed: %v", err)
		}
		if _, err := mgr.AdoptTerminalLogin(context.Background(), id); err == nil {
			t.Fatal("expected error when probe returns empty email")
		}
	})
}
