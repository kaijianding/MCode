package accounts

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"mcode/internal/providers/agy/quota"
)

func TestLoginMatchingSystemEmailNeverWritesSystemToken(t *testing.T) {
	for _, terminal := range []bool{false, true} {
		t.Run(map[bool]string{false: "browser", true: "terminal"}[terminal], func(t *testing.T) {
			home := t.TempDir()
			m, err := NewManager(Options{
				DataDir:  t.TempDir(),
				HostHome: home,
				QuotaProbe: func(context.Context, string, []string, []string, bool) (quota.Result, error) {
					return quota.Result{Email: "same@example.com", Name: "User"}, nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			m.mu.Lock()
			m.index.Accounts[0].Email = "same@example.com"
			m.mu.Unlock()
			path := filepath.Join(home, ".gemini", "antigravity-cli", "antigravity-oauth-token")
			if err := atomicWriteJSON(path, OAuthTokenFile{Token: OAuthTokenData{AccessToken: "system-original"}}); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			token := OAuthTokenFile{Token: OAuthTokenData{AccessToken: "new-login"}}
			var acc Account
			if terminal {
				oldIsolated := isolatedLoginAvailable
				t.Cleanup(func() { isolatedLoginAvailable = oldIsolated })
				isolatedLoginAvailable = func(context.Context, string) bool { return true }

				id, _, _, err := m.TerminalLogin()
				if err != nil {
					t.Fatal(err)
				}
				acc, err = m.AdoptTerminalLogin(context.Background(), id)
				if err != nil {
					t.Fatal(err)
				}
			} else {
				acc, err = m.mergeAndSaveAccount(token, "same@example.com", "User")
				if err != nil {
					t.Fatal(err)
				}
			}
			after, err := os.ReadFile(path)
			if err != nil || string(before) != string(after) || acc.ID == SystemAccountID {
				t.Fatal("login matching system email modified system credentials")
			}
		})
	}
}
