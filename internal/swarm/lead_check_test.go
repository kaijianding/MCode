package swarm

import (
	"context"
	"errors"
	"testing"

	"mcode/internal/reviewcheck"
)

func TestLeadCheckCommand(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dataDir := t.TempDir()
	workDir := t.TempDir()

	t.Run("trims configured command", func(t *testing.T) {
		t.Parallel()
		var gotDataDir, gotProjectDir string
		m := NewManager(Options{
			DataDir: dataDir,
			ReviewProjectConfig: func(dd, pd string) (reviewcheck.ProjectConfig, error) {
				gotDataDir = dd
				gotProjectDir = pd
				return reviewcheck.ProjectConfig{
					LeadCheckCommand: "  \tbash scripts/check.sh --changed\n ",
				}, nil
			},
		})
		got := m.LeadCheckCommand(ctx, "lead-1", workDir)
		if got != "bash scripts/check.sh --changed" {
			t.Fatalf("got %q, want %q", got, "bash scripts/check.sh --changed")
		}
		if gotDataDir != dataDir || gotProjectDir != workDir {
			t.Fatalf("hook args = (%q, %q), want (%q, %q)", gotDataDir, gotProjectDir, dataDir, workDir)
		}
	})

	t.Run("hook error returns empty", func(t *testing.T) {
		t.Parallel()
		m := NewManager(Options{
			DataDir: dataDir,
			ReviewProjectConfig: func(string, string) (reviewcheck.ProjectConfig, error) {
				return reviewcheck.ProjectConfig{LeadCheckCommand: "bash scripts/check.sh"}, errors.New("boom")
			},
		})
		if got := m.LeadCheckCommand(ctx, "lead-1", workDir); got != "" {
			t.Fatalf("got %q, want empty on error", got)
		}
	})

	t.Run("empty workDir returns empty", func(t *testing.T) {
		t.Parallel()
		called := false
		m := NewManager(Options{
			DataDir: dataDir,
			ReviewProjectConfig: func(string, string) (reviewcheck.ProjectConfig, error) {
				called = true
				return reviewcheck.ProjectConfig{LeadCheckCommand: "bash scripts/check.sh"}, nil
			},
		})
		if got := m.LeadCheckCommand(ctx, "lead-1", "   "); got != "" {
			t.Fatalf("got %q, want empty when workDir is empty", got)
		}
		if called {
			t.Fatal("ReviewProjectConfig hook should not be called when workDir is empty")
		}
	})
}
