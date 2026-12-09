package swarm

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"mcode/internal/git"
)

func TestSweepDeletesUnreferencedSwarmBranches(t *testing.T) {
	t.Parallel()
	runner, repo := initTestRepo(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, name := range []string{"mcode/swarm/x/0", "mcode/swarm/x/1", "mcode/swarm-x-abc", "feature"} {
		cmd := exec.CommandContext(ctx, runner.Bin, "branch", name)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("create branch %s: %v: %s", name, err, out)
		}
	}
	checkedOut := filepath.Join(t.TempDir(), "checked-out")
	stale := filepath.Join(t.TempDir(), "stale")
	if err := runner.WorktreeAdd(ctx, repo, checkedOut, "mcode/swarm/x/2", "HEAD"); err != nil {
		t.Fatal(err)
	}
	if err := runner.WorktreeAdd(ctx, repo, stale, "", "HEAD"); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(stale); err != nil {
		t.Fatal(err)
	}
	m := NewManager(Options{Git: runner})
	m.leads["lead"] = &leadState{leadWorkDir: repo, bees: []Bee{{Branch: "mcode/swarm/x/1"}}}
	removed, err := m.SweepOrphanCopies(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 0 {
		t.Fatalf("unexpected removed directories: %v", removed)
	}
	branches, err := runner.Branches(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	remaining := make(map[string]bool)
	for _, branch := range branches {
		remaining[branch.Name] = true
	}
	if remaining["mcode/swarm/x/0"] {
		t.Error("unreferenced swarm branch remains")
	}
	for _, name := range []string{"mcode/swarm/x/1", "mcode/swarm/x/2", "mcode/swarm-x-abc", "feature"} {
		if !remaining[name] {
			t.Errorf("branch %s was deleted", name)
		}
	}
	worktrees, err := runner.WorktreeList(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	for _, worktree := range worktrees {
		if sweepPathReferenced(sweepPathSet([]string{stale}), worktree.Path) {
			t.Errorf("stale worktree remains registered: %s", worktree.Path)
		}
	}
}

// 非 git worktree 的孤儿目录直接删除；startingWorkDirs 中登记的目录保留。
func TestManager_SweepOrphanCopies_PlainDirectory(t *testing.T) {
	t.Parallel()

	wtRoot := t.TempDir()
	mgr := NewManager(Options{Git: git.NewRunner("git", 4), WorktreeDir: wtRoot})

	keep := filepath.Join(wtRoot, "keep-0")
	orphan := filepath.Join(wtRoot, "orphan-1")
	if err := os.MkdirAll(keep, 0o755); err != nil {
		t.Fatalf("mkdir keep: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(orphan, "nested"), 0o755); err != nil {
		t.Fatalf("mkdir orphan: %v", err)
	}

	mgr.mu.Lock()
	mgr.startingWorkDirs[filepath.Clean(keep)] = workDirOwner{leadThreadID: "lead-1"}
	mgr.mu.Unlock()

	removed, err := mgr.SweepOrphanCopies(context.Background())
	if err != nil {
		t.Fatalf("SweepOrphanCopies returned error: %v", err)
	}
	if len(removed) != 1 || removed[0] != orphan {
		t.Fatalf("expected only the orphan dir removed, got %v", removed)
	}
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Errorf("expected plain orphan dir removed, stat err: %v", err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("expected starting work dir kept, stat err: %v", err)
	}
}

func TestManager_SweepOrphanCopies_Project(t *testing.T) {
	t.Parallel()
	runner, repo := initTestRepo(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	repo, err := runner.RepoRoot(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(repo, ".mcode", "worktrees", "swarm")
	referenced := filepath.Join(root, "referenced")
	orphan := filepath.Join(root, "orphan")
	starting := filepath.Join(root, "starting")
	for _, copy := range []struct{ path, branch string }{
		{referenced, "mcode/test-project-referenced"},
		{orphan, "mcode/test-project-orphan"},
	} {
		if err := runner.WorktreeAdd(ctx, repo, copy.path, copy.branch, "HEAD"); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(starting, 0o755); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(repo, "nested")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, central := range []string{"", filepath.Join(t.TempDir(), "missing")} {
		t.Run(central, func(t *testing.T) {
			// 两个 lead 指向同一仓库；默认集中模式也要清理之前创建的项目内副本。
			m := NewManager(Options{Git: runner, WorktreeDir: central})
			m.leads["lead"] = &leadState{leadWorkDir: repo, bees: []Bee{{WorktreePath: referenced}}}
			m.leads["nested"] = &leadState{leadWorkDir: nested}
			m.leads["non-git"] = &leadState{leadWorkDir: t.TempDir()}
			m.startingWorkDirs[starting] = workDirOwner{leadThreadID: "lead"}
			if err := os.MkdirAll(orphan, 0o755); err != nil {
				t.Fatal(err)
			}
			removed, err := m.SweepOrphanCopies(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if len(removed) != 1 || !sweepPathReferenced(sweepPathSet([]string{orphan}), removed[0]) {
				t.Fatalf("应仅清理项目内孤儿副本：%v", removed)
			}
			for _, keep := range []string{referenced, starting} {
				if _, err := os.Stat(keep); err != nil {
					t.Errorf("受保护的副本被删除 %q：%v", keep, err)
				}
			}
			if _, err := os.Stat(orphan); !os.IsNotExist(err) {
				t.Errorf("孤儿副本未删除：%v", err)
			}
		})
	}
}
