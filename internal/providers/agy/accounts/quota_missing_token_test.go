package accounts

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"mcode/internal/providers/agy/quota"
)

func TestRefreshQuotaMissingTokenFileMarksInvalid(t *testing.T) {
	t.Run("auth failure marks isolated account invalid without path", func(t *testing.T) {
		dataDir := t.TempDir()
		mgr, err := NewManager(Options{
			DataDir:  dataDir,
			HostHome: t.TempDir(),
			QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
				return quota.Result{}, fmt.Errorf("%w: acp authenticate failed", ErrQuotaAuth)
			},
		})
		if err != nil {
			t.Fatalf("NewManager failed: %v", err)
		}

		acc, err := mgr.mergeAndSaveAccount(OAuthTokenFile{
			AuthMethod: "consumer",
			Token: OAuthTokenData{
				AccessToken:  "valid-token",
				RefreshToken: "valid-refresh",
				TokenType:    "Bearer",
				Expiry:       time.Now().Add(time.Hour),
			},
		}, "missing@example.com", "Missing Token User")
		if err != nil {
			t.Fatalf("mergeAndSaveAccount failed: %v", err)
		}

		if err := mgr.RefreshQuota(context.Background(), acc.ID); err == nil {
			t.Fatal("expected RefreshQuota error when probe returns ErrQuotaAuth")
		}

		got, ok := mgr.Get(acc.ID)
		if !ok {
			t.Fatalf("account %s not found", acc.ID)
		}
		if got.Status != StatusInvalid {
			t.Fatalf("expected Status %q, got %q", StatusInvalid, got.Status)
		}
		if !strings.Contains(got.StatusReason, ErrQuotaAuth.Error()) {
			t.Fatalf("expected StatusReason to contain %q, got %q", ErrQuotaAuth.Error(), got.StatusReason)
		}
		if strings.Contains(got.StatusReason, dataDir) || strings.Contains(got.StatusReason, "antigravity-oauth-token") {
			t.Fatalf("StatusReason should not contain file path, got %q", got.StatusReason)
		}
		if !got.QuotaStale {
			t.Fatal("expected QuotaStale true")
		}
	})

	t.Run("generic probe error keeps isolated account active", func(t *testing.T) {
		mgr, err := NewManager(Options{
			DataDir:  t.TempDir(),
			HostHome: t.TempDir(),
			QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
				return quota.Result{}, errors.New("temporary probe failure")
			},
		})
		if err != nil {
			t.Fatalf("NewManager failed: %v", err)
		}

		acc, err := mgr.mergeAndSaveAccount(OAuthTokenFile{
			AuthMethod: "consumer",
			Token: OAuthTokenData{
				AccessToken:  "valid-token",
				RefreshToken: "valid-refresh",
				TokenType:    "Bearer",
				Expiry:       time.Now().Add(time.Hour),
			},
		}, "badjson@example.com", "Bad JSON User")
		if err != nil {
			t.Fatalf("mergeAndSaveAccount failed: %v", err)
		}

		if err := mgr.RefreshQuota(context.Background(), acc.ID); err == nil {
			t.Fatal("expected RefreshQuota error when probe fails")
		}

		got, ok := mgr.Get(acc.ID)
		if !ok {
			t.Fatalf("account %s not found", acc.ID)
		}
		if got.Status != StatusActive {
			t.Fatalf("expected Status %q, got %q", StatusActive, got.Status)
		}
		if !got.QuotaStale {
			t.Fatal("expected QuotaStale true")
		}
	})
}
