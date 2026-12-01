package remote

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"mcode/internal/git"
	"mcode/internal/remote/wire"
	"mcode/internal/snapshot"
	"mcode/internal/store"
	"mcode/internal/testenv"
)

// newSnapshotReviewEnv 构造非 Git 工作目录的后端；withGit 为真时挂 git runner，走 ErrNotRepo 分支。
func newSnapshotReviewEnv(t *testing.T, withGit bool) (b *MemoryBackend, threadID, workDir string, snaps *snapshot.Store) {
	t.Helper()
	testenv.TempHome(t)
	workDir = filepath.Join(t.TempDir(), "plain")
	dataDir := t.TempDir()
	hub := NewStreamHub(StreamHubOptions{Interval: time.Hour})
	t.Cleanup(hub.Close)
	st, err := store.OpenTestPath(filepath.Join(t.TempDir(), "review.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	b = NewMemoryBackend(hub)
	t.Cleanup(b.Close)
	if err := b.AttachStore(context.Background(), st); err != nil {
		t.Fatalf("AttachStore: %v", err)
	}
	b.SetDataDir(dataDir)
	if withGit {
		gitBin, err := exec.LookPath("git")
		if err != nil {
			t.Skip("git 可执行文件在 PATH 中未找到，跳过测试")
		}
		b.SetGitRunner(git.NewRunner(gitBin, 4))
	}
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	b.AddProject(wire.ProjectSummary{ID: "p1", Name: "Project 1", Path: workDir})
	res, err := b.CreateThread(context.Background(), wire.ThreadCreateParams{ProjectID: "p1"})
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	return b, res.ThreadID, workDir, snapshot.New(filepath.Join(dataDir, "snapshots"))
}

func snapPut(t *testing.T, s *snapshot.Store, text string) string {
	t.Helper()
	h, _, err := s.Put([]byte(text))
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	return h
}

func TestSnapshotReviewGet(t *testing.T) {
	for _, withGit := range []bool{false, true} {
		name := "nil-git"
		if withGit {
			name = "not-repo"
		}
		t.Run(name, func(t *testing.T) {
			b, tid, workDir, snaps := newSnapshotReviewEnv(t, withGit)
			ctx := context.Background()
			modified, created := filepath.Join(workDir, "sub", "a.go"), filepath.Join(workDir, "b.txt")
			outside := filepath.Join(t.TempDir(), "elsewhere.txt")
			v1, v2, v3 := snapPut(t, snaps, "one\ntwo\n"), snapPut(t, snaps, "one\n2\n"), snapPut(t, snaps, "one\n2\nthree\n")
			bText := snapPut(t, snaps, "new file\n")
			for _, r := range []snapshot.Record{
				{TurnID: "t1", ToolCallID: "c1", Path: modified, Before: v1, After: v2},
				{TurnID: "t1", ToolCallID: "c2", Path: created, After: bText, Created: true},
				{TurnID: "t1", ToolCallID: "c3", Path: modified, Before: v2, After: v3},
				{TurnID: "t1", ToolCallID: "c4", Path: outside, After: bText, Created: true},
				{TurnID: "t0", ToolCallID: "c0", Path: filepath.Join(workDir, "old.txt"), After: bText, Created: true},
			} {
				if err := snaps.Append(tid, r); err != nil {
					t.Fatalf("Append: %v", err)
				}
			}

			got, err := b.ReviewGet(ctx, wire.ThreadsReviewGetParams{ThreadID: tid, Scope: wire.ReviewScopeTurn, TurnID: "t1"})
			if err != nil {
				t.Fatalf("ReviewGet: %v", err)
			}
			if got.Unavailable != "" || len(got.Files) != 2 || got.File != nil || got.BaseRevision != "" || got.HeadRevision != "" {
				t.Fatalf("意外结果: %+v", got)
			}
			a, bf := got.Files[0], got.Files[1]
			if a.Path != "sub/a.go" || a.Status != "M" || a.Language != "go" || a.OldHash != v1 || a.NewHash != v3 || a.Additions != 2 || a.Deletions != 1 {
				t.Fatalf("修改文件: %+v", a)
			}
			if bf.Path != "b.txt" || bf.Status != "A" || bf.OldHash != "" || bf.NewHash != bText || bf.Additions != 1 || bf.Deletions != 0 {
				t.Fatalf("新建文件: %+v", bf)
			}

			got, err = b.ReviewGet(ctx, wire.ThreadsReviewGetParams{ThreadID: tid, Scope: wire.ReviewScopeTurn, TurnID: "t1", Path: "sub/a.go"})
			if err != nil || got.Unavailable != "" || got.File == nil {
				t.Fatalf("带 path: %+v, %v", got, err)
			}
			if got.File.OldText != "one\ntwo\n" || got.File.NewText != "one\n2\nthree\n" || got.File.Binary || got.File.Missing {
				t.Fatalf("文件内容: %+v", got.File)
			}

			got, err = b.ReviewGet(ctx, wire.ThreadsReviewGetParams{ThreadID: tid, Scope: wire.ReviewScopeTurn, TurnID: "no-records"})
			if err != nil || got.Unavailable == "" || len(got.Files) != 0 {
				t.Fatalf("无记录的轮应不可用: %+v, %v", got, err)
			}
			got, err = b.ReviewGet(ctx, wire.ThreadsReviewGetParams{ThreadID: tid, Scope: wire.ReviewScopeSession})
			if err != nil || got.Unavailable == "" {
				t.Fatalf("session 范围应保持不可用: %+v, %v", got, err)
			}
		})
	}
}

func TestSnapshotReviewGetDeletedAndNoop(t *testing.T) {
	b, tid, workDir, snaps := newSnapshotReviewEnv(t, false)
	gone, same, temp := filepath.Join(workDir, "gone.txt"), filepath.Join(workDir, "same.txt"), filepath.Join(workDir, "temp.txt")
	h, bin := snapPut(t, snaps, "bye\n"), snapPut(t, snaps, "a\x00b")
	for _, r := range []snapshot.Record{
		{TurnID: "t1", Path: gone, Before: h},
		{TurnID: "t1", Path: same, Before: h, After: h},
		{TurnID: "t1", Path: temp, After: h, Created: true},
		{TurnID: "t1", Path: temp, Before: h},
		{TurnID: "t1", Path: filepath.Join(workDir, "bin.dat"), Before: bin, After: h},
	} {
		if err := snaps.Append(tid, r); err != nil {
			t.Fatalf("Append: %v", err)
		}
	}
	got, err := b.ReviewGet(context.Background(), wire.ThreadsReviewGetParams{ThreadID: tid, Scope: wire.ReviewScopeTurn, TurnID: "t1", Path: "bin.dat"})
	if err != nil || len(got.Files) != 2 {
		t.Fatalf("应只含删除与二进制两个文件: %+v, %v", got, err)
	}
	if f := got.Files[0]; f.Path != "gone.txt" || f.Status != "D" || f.Deletions != 1 || f.Additions != 0 {
		t.Fatalf("删除文件: %+v", f)
	}
	if f := got.Files[1]; f.Path != "bin.dat" || !f.Binary || f.Additions != 0 {
		t.Fatalf("二进制文件: %+v", f)
	}
	if got.File == nil || !got.File.Binary || got.File.OldText != "" || got.File.NewText != "" {
		t.Fatalf("二进制内容应为空: %+v", got.File)
	}
}
