package credits

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mcode/internal/native/keyring"
)

func stubVibeKeyring(t *testing.T, fn func() (string, error)) {
	t.Helper()
	clearVibeKeyringCache()
	prev := vibeKeyringGet
	vibeKeyringGet = fn
	t.Cleanup(func() {
		vibeKeyringGet = prev
		clearVibeKeyringCache()
	})
}

func TestVibePlanWindows(t *testing.T) {
	t.Run("月度预算窗口", func(t *testing.T) {
		stubVibeKeyring(t, func() (string, error) {
			t.Fatal("已提供 APIKey 时不应读取钥匙串")
			return "", nil
		})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				t.Errorf("Method = %s，期望 GET", r.Method)
			}
			if got := r.Header.Get("Authorization"); got != "Bearer vibe-test-key" {
				t.Errorf("Authorization = %q，期望 Bearer vibe-test-key", got)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"vibe_budget":{"usage_percentage":37.5,"initial_budget":20,"reset_at":"2026-12-01T00:00:00Z","payg_enabled":false}}`))
		}))
		defer server.Close()

		windows, err := ReadPlanWindows(context.Background(), "vibe", Options{
			APIKey:     "vibe-test-key",
			BaseURL:    server.URL,
			HTTPClient: server.Client(),
			Env:        map[string]string{},
			HomeDir:    t.TempDir(),
		})
		if err != nil {
			t.Fatalf("ReadPlanWindows(vibe) 失败: %v", err)
		}
		if len(windows) != 1 {
			t.Fatalf("期望 1 个窗口，实际 %d: %+v", len(windows), windows)
		}
		got := windows[0]
		if got.ID != "monthly" || got.Label != "每月" || got.Period != "30d" {
			t.Errorf("窗口元信息不符: %+v", got)
		}
		if got.UsedPercent != 37.5 {
			t.Errorf("UsedPercent = %v，期望 37.5", got.UsedPercent)
		}
		wantReset := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		if !got.ResetsAt.Equal(wantReset) {
			t.Errorf("ResetsAt = %v，期望 %v", got.ResetsAt, wantReset)
		}
	})

	t.Run("超过100夹到100", func(t *testing.T) {
		stubVibeKeyring(t, func() (string, error) { return "", keyring.ErrNotFound })
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"vibe_budget":{"usage_percentage":125.4,"initial_budget":20,"reset_at":null,"payg_enabled":true}}`))
		}))
		defer server.Close()

		windows, err := vibePlanWindows(context.Background(), Options{
			APIKey:     "vibe-test-key",
			BaseURL:    server.URL,
			HTTPClient: server.Client(),
			Env:        map[string]string{},
			HomeDir:    t.TempDir(),
		})
		if err != nil {
			t.Fatalf("vibePlanWindows 失败: %v", err)
		}
		if len(windows) != 1 || windows[0].UsedPercent != 100 || !windows[0].ResetsAt.IsZero() {
			t.Errorf("窗口不符: %+v", windows)
		}
	})

	t.Run("initial_budget为0返回空", func(t *testing.T) {
		stubVibeKeyring(t, func() (string, error) { return "", keyring.ErrNotFound })
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"vibe_budget":{"usage_percentage":0,"initial_budget":0,"reset_at":null}}`))
		}))
		defer server.Close()

		windows, err := vibePlanWindows(context.Background(), Options{
			APIKey:     "vibe-test-key",
			BaseURL:    server.URL,
			HTTPClient: server.Client(),
			Env:        map[string]string{},
			HomeDir:    t.TempDir(),
		})
		if err != nil {
			t.Fatalf("initial_budget 为 0 不应报错: %v", err)
		}
		if len(windows) != 0 {
			t.Errorf("期望空窗口列表，实际 %+v", windows)
		}
	})

	t.Run("vibe_budget缺失返回空", func(t *testing.T) {
		stubVibeKeyring(t, func() (string, error) { return "", keyring.ErrNotFound })
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"vibe_budget":null}`))
		}))
		defer server.Close()

		windows, err := vibePlanWindows(context.Background(), Options{
			APIKey:     "vibe-test-key",
			BaseURL:    server.URL,
			HTTPClient: server.Client(),
			Env:        map[string]string{},
			HomeDir:    t.TempDir(),
		})
		if err != nil {
			t.Fatalf("vibe_budget 缺失不应报错: %v", err)
		}
		if len(windows) != 0 {
			t.Errorf("期望空窗口列表，实际 %+v", windows)
		}
	})

	t.Run("403返回错误", func(t *testing.T) {
		stubVibeKeyring(t, func() (string, error) { return "", keyring.ErrNotFound })
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		}))
		defer server.Close()

		_, err := vibePlanWindows(context.Background(), Options{
			APIKey:     "vibe-test-key",
			BaseURL:    server.URL,
			HTTPClient: server.Client(),
			Env:        map[string]string{},
			HomeDir:    t.TempDir(),
		})
		if err == nil || !strings.Contains(err.Error(), "403") {
			t.Errorf("期望带 403 状态码的错误，实际 %v", err)
		}
	})

	t.Run("钥匙串缓存与401清缓存", func(t *testing.T) {
		var keyringCalls atomic.Int32
		stubVibeKeyring(t, func() (string, error) {
			n := keyringCalls.Add(1)
			if n == 1 {
				return "kr-key-1", nil
			}
			return "kr-key-2", nil
		})

		var step atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s := step.Add(1)
			auth := r.Header.Get("Authorization")
			switch s {
			case 1, 2:
				if auth != "Bearer kr-key-1" {
					t.Errorf("第 %d 次请求 Authorization = %q，期望 Bearer kr-key-1", s, auth)
				}
				_, _ = w.Write([]byte(`{"vibe_budget":{"usage_percentage":10,"initial_budget":20}}`))
			case 3:
				w.WriteHeader(http.StatusUnauthorized)
			case 4:
				if auth != "Bearer kr-key-2" {
					t.Errorf("第 4 次请求 Authorization = %q，期望 Bearer kr-key-2", auth)
				}
				_, _ = w.Write([]byte(`{"vibe_budget":{"usage_percentage":20,"initial_budget":20}}`))
			}
		}))
		defer server.Close()

		opts := Options{
			BaseURL:    server.URL,
			HTTPClient: server.Client(),
			Env:        map[string]string{},
			HomeDir:    t.TempDir(),
		}

		if _, err := vibePlanWindows(context.Background(), opts); err != nil {
			t.Fatalf("第 1 次读取失败: %v", err)
		}
		if _, err := vibePlanWindows(context.Background(), opts); err != nil {
			t.Fatalf("第 2 次读取失败: %v", err)
		}
		if got := keyringCalls.Load(); got != 1 {
			t.Fatalf("命中缓存时期望只读 1 次钥匙串，实际 %d 次", got)
		}

		if _, err := vibePlanWindows(context.Background(), opts); err == nil {
			t.Fatal("第 3 次返回 401 应报错")
		}
		windows, err := vibePlanWindows(context.Background(), opts)
		if err != nil {
			t.Fatalf("401 清缓存后重新读取失败: %v", err)
		}
		if got := keyringCalls.Load(); got != 2 {
			t.Fatalf("401 清缓存后期望第 2 次读钥匙串，实际 %d 次", got)
		}
		if len(windows) != 1 || windows[0].UsedPercent != 20 {
			t.Errorf("第 4 次读取窗口不符: %+v", windows)
		}
	})

	t.Run("缺少凭据返回ErrMissingKey", func(t *testing.T) {
		stubVibeKeyring(t, func() (string, error) { return "", keyring.ErrNotFound })

		_, err := ReadPlanWindows(context.Background(), "vibe", Options{
			Env:     map[string]string{},
			HomeDir: t.TempDir(),
		})
		if !errors.Is(err, ErrMissingKey) {
			t.Errorf("期望 ErrMissingKey，实际 %v", err)
		}
	})
}

func TestVibeAPIKeyFromEnvFile(t *testing.T) {
	stubVibeKeyring(t, func() (string, error) {
		return "keyring-key", nil
	})

	home := t.TempDir()
	vibeDir := filepath.Join(home, ".vibe")
	if err := os.MkdirAll(vibeDir, 0o755); err != nil {
		t.Fatalf("创建 .vibe 目录失败: %v", err)
	}
	envContent := strings.Join([]string{
		"# comment",
		"",
		"OTHER_VAR=ignored",
		`MISTRAL_API_KEY="env-file-key"`,
	}, "\n")
	if err := os.WriteFile(filepath.Join(vibeDir, ".env"), []byte(envContent), 0o600); err != nil {
		t.Fatalf("写 .vibe/.env 失败: %v", err)
	}

	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"vibe_budget":{"usage_percentage":15,"initial_budget":20}}`))
	}))
	defer server.Close()

	cases := []struct {
		name     string
		opts     Options
		wantAuth string
	}{
		{
			name: "Options.APIKey 优先",
			opts: Options{
				APIKey:  "opt-key",
				Env:     map[string]string{"MISTRAL_API_KEY": "env-key"},
				HomeDir: home,
			},
			wantAuth: "Bearer opt-key",
		},
		{
			name: "环境变量次之",
			opts: Options{
				Env:     map[string]string{"MISTRAL_API_KEY": "env-key"},
				HomeDir: home,
			},
			wantAuth: "Bearer env-key",
		},
		{
			name: ".vibe/.env 再次",
			opts: Options{
				Env:     map[string]string{},
				HomeDir: home,
			},
			wantAuth: "Bearer env-file-key",
		},
		{
			name: "钥匙串兜底",
			opts: Options{
				Env:     map[string]string{},
				HomeDir: t.TempDir(),
			},
			wantAuth: "Bearer keyring-key",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearVibeKeyringCache()
			gotAuth = ""
			opts := tc.opts
			opts.BaseURL = server.URL
			opts.HTTPClient = server.Client()
			if _, err := vibePlanWindows(context.Background(), opts); err != nil {
				t.Fatalf("vibePlanWindows 失败: %v", err)
			}
			if gotAuth != tc.wantAuth {
				t.Errorf("Authorization = %q，期望 %q", gotAuth, tc.wantAuth)
			}
		})
	}
}
