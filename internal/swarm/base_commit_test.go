package swarm

import (
	"context"
	"path/filepath"
	"testing"
)

func newBaseCommitTestManager(t *testing.T) (*Manager, string) {
	t.Helper()
	runner, root := initTestRepo(t)
	m := NewManager(Options{
		Git:         runner,
		Driver:      newFakeDriver(),
		WorktreeDir: filepath.Join(t.TempDir(), "worktrees"),
	})
	return m, root
}

func TestGetBaseCommitCleanTreeUsesHead(t *testing.T) {
	t.Parallel()

	t.Run("clean_default", func(t *testing.T) {
		t.Parallel()
		m, root := newBaseCommitTestManager(t)
		head := gitTestRun(t, root, "rev-parse", "HEAD")

		got, err := m.getBaseCommit(context.Background(), root, "lead-clean", false)
		if err != nil {
			t.Fatalf("getBaseCommit: %v", err)
		}
		if got != head {
			t.Fatalf("base=%s want=%s", got, head)
		}
		if refs := gitTestRun(t, root, "for-each-ref", "refs/mcode/swarm-base/"); refs != "" {
			t.Fatalf("unexpected swarm-base refs: %q", refs)
		}
	})

	t.Run("checkpoint_only", func(t *testing.T) {
		t.Parallel()
		m, root := newBaseCommitTestManager(t)
		head := gitTestRun(t, root, "rev-parse", "HEAD")

		got, err := m.getBaseCommit(context.Background(), root, "lead-readonly", true)
		if err != nil {
			t.Fatalf("getBaseCommit: %v", err)
		}
		if got != head {
			t.Fatalf("base=%s want=%s", got, head)
		}
		if refs := gitTestRun(t, root, "for-each-ref", "refs/mcode/swarm-base/"); refs != "" {
			t.Fatalf("unexpected swarm-base refs: %q", refs)
		}
	})

	t.Run("ignored_file_only", func(t *testing.T) {
		t.Parallel()
		m, root := newBaseCommitTestManager(t)
		writePipelineFile(t, root, ".gitignore", "ignored.log\n")
		gitTestRun(t, root, "add", ".gitignore")
		gitTestRun(t, root, "commit", "-qm", "add gitignore")
		head := gitTestRun(t, root, "rev-parse", "HEAD")
		writePipelineFile(t, root, "ignored.log", "ignored output\n")

		got, err := m.getBaseCommit(context.Background(), root, "lead-ignored", false)
		if err != nil {
			t.Fatalf("getBaseCommit: %v", err)
		}
		if got != head {
			t.Fatalf("base=%s want=%s", got, head)
		}
		if refs := gitTestRun(t, root, "for-each-ref", "refs/mcode/swarm-base/"); refs != "" {
			t.Fatalf("unexpected swarm-base refs: %q", refs)
		}
	})
}
