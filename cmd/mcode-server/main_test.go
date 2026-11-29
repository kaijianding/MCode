package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"mcode/internal/config"
	"mcode/internal/harness"
	"mcode/internal/providers/claude"
	"mcode/internal/providers/codex"
	"mcode/internal/providers/loginenv"
	"mcode/internal/remote"
)

func TestResolveProviderBinaryWithLoginEnv(t *testing.T) {
	dir := t.TempDir()
	name := "claude"
	if runtime.GOOS == "windows" {
		name = "claude.exe"
	}
	binPath := filepath.Join(dir, name)
	if err := os.WriteFile(binPath, []byte("stub"), 0o755); err != nil {
		t.Fatalf("write stub binary: %v", err)
	}

	t.Chdir(dir)
	resolved, err := resolveProviderBinary("."+string(filepath.Separator)+name, loginenv.LookPath)
	if err != nil {
		t.Fatalf("resolveProviderBinary failed: %v", err)
	}
	if !filepath.IsAbs(resolved) {
		t.Fatalf("expected absolute path, got %q", resolved)
	}
	if filepath.Base(resolved) != name {
		t.Fatalf("expected binary base %q, got %q", name, filepath.Base(resolved))
	}
}

func TestConfigureCLIProvidersResolvesAndWritesBackPaths(t *testing.T) {
	t.Cleanup(func() {
		claude.SetCatalogBinary("")
	})

	fakeLocalBin := filepath.Join(t.TempDir(), ".local", "bin")
	expectedClaude := filepath.Join(fakeLocalBin, "claude")
	expectedCodex := filepath.Join(fakeLocalBin, "codex")

	t.Run("claude primary and codex secondary resolved", func(t *testing.T) {
		backend := remote.NewMemoryBackend(remote.NewStreamHub(remote.StreamHubOptions{}))
		defer backend.Close()

		workdir := t.TempDir()
		s := settings{
			Provider:  "claude",
			ClaudeBin: "claude",
			CodexBin:  "codex",
		}
		lookPath := func(name string) (string, error) {
			switch name {
			case "claude":
				return expectedClaude, nil
			case "codex":
				return expectedCodex, nil
			default:
				return "", exec.ErrNotFound
			}
		}

		if err := configureCLIProviders(backend, &s, config.Defaults(), workdir, harness.ModeReadOnly, lookPath); err != nil {
			t.Fatalf("configureCLIProviders failed: %v", err)
		}
		if s.ClaudeBin != expectedClaude {
			t.Fatalf("expected ClaudeBin %q, got %q", expectedClaude, s.ClaudeBin)
		}
		if s.CodexBin != expectedCodex {
			t.Fatalf("expected CodexBin %q, got %q", expectedCodex, s.CodexBin)
		}
		ch, ok := backend.RegisteredHarness("claude").(*claude.Harness)
		if !ok || ch.CatalogBinary() != expectedClaude {
			t.Fatalf("expected claude harness binary %q, got %v", expectedClaude, backend.RegisteredHarness("claude"))
		}
		xh, ok := backend.RegisteredHarness("codex").(*codex.Harness)
		if !ok || xh.CatalogBinary() != expectedCodex {
			t.Fatalf("expected codex harness binary %q, got %v", expectedCodex, backend.RegisteredHarness("codex"))
		}
	})

	t.Run("codex primary resolved and missing claude keeps original", func(t *testing.T) {
		backend := remote.NewMemoryBackend(remote.NewStreamHub(remote.StreamHubOptions{}))
		defer backend.Close()

		workdir := t.TempDir()
		s := settings{
			Provider:  "codex",
			ClaudeBin: "claude",
			CodexBin:  "codex",
		}
		lookPath := func(name string) (string, error) {
			if name == "codex" {
				return expectedCodex, nil
			}
			return "", exec.ErrNotFound
		}

		if err := configureCLIProviders(backend, &s, config.Defaults(), workdir, harness.ModeReadOnly, lookPath); err != nil {
			t.Fatalf("configureCLIProviders failed: %v", err)
		}
		if s.CodexBin != expectedCodex {
			t.Fatalf("expected CodexBin %q, got %q", expectedCodex, s.CodexBin)
		}
		if s.ClaudeBin != "claude" {
			t.Fatalf("expected ClaudeBin unchanged %q, got %q", "claude", s.ClaudeBin)
		}
		xh, ok := backend.RegisteredHarness("codex").(*codex.Harness)
		if !ok || xh.CatalogBinary() != expectedCodex {
			t.Fatalf("expected codex harness binary %q, got %v", expectedCodex, backend.RegisteredHarness("codex"))
		}
		if backend.RegisteredHarness("claude") != nil {
			t.Fatalf("expected claude harness not registered")
		}
	})

	t.Run("missing primary returns original error format", func(t *testing.T) {
		cases := []struct {
			provider string
			wantMsg  string
		}{
			{
				provider: "claude",
				wantMsg:  `claude binary "claude" not found in PATH:`,
			},
			{
				provider: "codex",
				wantMsg:  `codex binary "codex" not found in PATH:`,
			},
		}
		for _, tc := range cases {
			t.Run(tc.provider, func(t *testing.T) {
				backend := remote.NewMemoryBackend(remote.NewStreamHub(remote.StreamHubOptions{}))
				defer backend.Close()

				workdir := t.TempDir()
				s := settings{
					Provider:  tc.provider,
					ClaudeBin: "claude",
					CodexBin:  "codex",
				}
				lookPath := func(string) (string, error) {
					return "", exec.ErrNotFound
				}

				err := configureCLIProviders(backend, &s, config.Defaults(), workdir, harness.ModeReadOnly, lookPath)
				if err == nil || !strings.Contains(err.Error(), tc.wantMsg) {
					t.Fatalf("expected error containing %q, got %v", tc.wantMsg, err)
				}
				if s.ClaudeBin != "claude" || s.CodexBin != "codex" {
					t.Fatalf("expected binaries preserved on error, got claude=%q codex=%q", s.ClaudeBin, s.CodexBin)
				}
			})
		}
	})

	t.Run("memory provider skips lookPath", func(t *testing.T) {
		backend := remote.NewMemoryBackend(remote.NewStreamHub(remote.StreamHubOptions{}))
		defer backend.Close()

		s := settings{
			Provider:  "memory",
			ClaudeBin: "claude",
			CodexBin:  "codex",
		}
		lookPath := func(string) (string, error) {
			t.Fatal("lookPath should not be called for memory provider")
			return "", nil
		}

		if err := configureCLIProviders(backend, &s, config.Defaults(), t.TempDir(), harness.ModeReadOnly, lookPath); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}
