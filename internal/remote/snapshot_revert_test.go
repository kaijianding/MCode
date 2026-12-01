package remote

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mcode/internal/remote/wire"
	"mcode/internal/snapshot"
	"mcode/internal/store"
	"mcode/internal/testenv"
)

type snapshotRevertEnv struct {
	backend  *MemoryBackend
	st       *store.Store
	snaps    *snapshot.Store
	dir      string // 工作目录，不是 Git 仓库
	threadID string
}

// newSnapshotRevertEnv 构造非 Git 工作目录的撤销环境：无 git 执行器，快照存在 dataDir/snapshots。
func newSnapshotRevertEnv(t *testing.T) *snapshotRevertEnv {
	t.Helper()
	testenv.TempHome(t)

	dir := filepath.Join(t.TempDir(), "work")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir work: %v", err)
	}
	dataDir := t.TempDir()

	hub := NewStreamHub(StreamHubOptions{Interval: time.Hour})
	t.Cleanup(hub.Close)
	st, err := store.OpenTestPath(filepath.Join(t.TempDir(), "snap.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	backend := NewMemoryBackend(hub)
	t.Cleanup(backend.Close)
	if err := backend.AttachStore(context.Background(), st); err != nil {
		t.Fatalf("AttachStore: %v", err)
	}
	backend.SetDataDir(dataDir)
	backend.AddProject(wire.ProjectSummary{ID: "p1", Name: "Project 1", Path: dir})
	res, err := backend.CreateThread(context.Background(), wire.ThreadCreateParams{ProjectID: "p1"})
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	return &snapshotRevertEnv{backend: backend, st: st, snaps: snapshot.New(filepath.Join(dataDir, "snapshots")), dir: dir, threadID: res.ThreadID}
}

func (e *snapshotRevertEnv) addTurn(t *testing.T, id string, index int) {
	t.Helper()
	if err := e.st.CreateTurn(context.Background(), store.Turn{
		ID: id, ThreadID: e.threadID, TurnIndex: index, Status: "completed", StartedAt: time.Now().UTC(), UserPrompt: "u",
	}); err != nil {
		t.Fatalf("CreateTurn %s: %v", id, err)
	}
}

// record 写入一条快照记录并让磁盘文件处于 after 状态；created 表示写前不存在，after 为空表示写后被删除。
func (e *snapshotRevertEnv) record(t *testing.T, turnID, path, before, after string, created bool) {
	t.Helper()
	rec := snapshot.Record{TurnID: turnID, ToolCallID: "call", Path: path, Created: created}
	if !created {
		h, _, err := e.snaps.Put([]byte(before))
		if err != nil {
			t.Fatalf("Put before: %v", err)
		}
		rec.Before = h
	}
	if after != "" {
		h, _, err := e.snaps.Put([]byte(after))
		if err != nil {
			t.Fatalf("Put after: %v", err)
		}
		rec.After = h
	}
	if err := e.snaps.Append(e.threadID, rec); err != nil {
		t.Fatalf("Append: %v", err)
	}
}

func writeSnapFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func readSnapFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func TestSnapshotTurnRevertRestoresFromFirstTurn(t *testing.T) {
	e := newSnapshotRevertEnv(t)
	ctx := context.Background()
	e.addTurn(t, "snap-t0", 0)
	e.addTurn(t, "snap-t1", 1)

	a := filepath.Join(e.dir, "a.txt")
	n := filepath.Join(e.dir, "sub", "new.txt")
	if err := os.MkdirAll(filepath.Dir(n), 0o755); err != nil {
		t.Fatal(err)
	}
	// 第 0 轮：a.txt v0→v1，新建 sub/new.txt；第 1 轮：a.txt v1→v2。
	e.record(t, "snap-t0", a, "v0", "v1", false)
	e.record(t, "snap-t0", n, "", "fresh", true)
	e.record(t, "snap-t1", a, "v1", "v2", false)
	writeSnapFile(t, a, "v2")
	writeSnapFile(t, n, "fresh")

	preview, err := e.backend.PreviewTurnRevert(ctx, e.threadID, "snap-t0")
	if err != nil {
		t.Fatalf("PreviewTurnRevert: %v", err)
	}
	if len(preview.Files) != 2 || preview.Files[0].Path != "a.txt" || preview.Files[1].Path != "sub/new.txt" {
		t.Fatalf("preview files = %+v", preview.Files)
	}
	for _, f := range preview.Files {
		if f.IsKept {
			t.Fatalf("file %s unexpectedly kept", f.Path)
		}
	}
	if !preview.Files[0].InBase || preview.Files[1].InBase {
		t.Fatalf("InBase = %v/%v, want true/false", preview.Files[0].InBase, preview.Files[1].InBase)
	}
	if got := readSnapFile(t, a); got != "v2" {
		t.Fatalf("preview changed a.txt = %q", got)
	}

	if _, err := e.backend.ExecuteTurnRevert(ctx, e.threadID, "snap-t0"); err != nil {
		t.Fatalf("ExecuteTurnRevert: %v", err)
	}
	if got := readSnapFile(t, a); got != "v0" {
		t.Fatalf("a.txt = %q, want v0", got)
	}
	if _, err := os.Stat(n); !os.IsNotExist(err) {
		t.Fatalf("new.txt should be removed, stat err = %v", err)
	}
	for _, id := range []string{"snap-t0", "snap-t1"} {
		tu, err := e.st.GetTurn(ctx, id)
		if err != nil {
			t.Fatalf("GetTurn %s: %v", id, err)
		}
		if tu.Status != "taken_back" {
			t.Fatalf("turn %s status = %q, want taken_back", id, tu.Status)
		}
	}
}

func TestSnapshotTurnRevertOnlyLaterTurn(t *testing.T) {
	e := newSnapshotRevertEnv(t)
	e.addTurn(t, "snap-l0", 0)
	e.addTurn(t, "snap-l1", 1)

	a := filepath.Join(e.dir, "a.txt")
	e.record(t, "snap-l0", a, "v0", "v1", false)
	e.record(t, "snap-l1", a, "v1", "v2", false)
	writeSnapFile(t, a, "v2")

	if _, err := e.backend.ExecuteTurnRevert(context.Background(), e.threadID, "snap-l1"); err != nil {
		t.Fatalf("ExecuteTurnRevert: %v", err)
	}
	if got := readSnapFile(t, a); got != "v1" {
		t.Fatalf("a.txt = %q, want v1", got)
	}
	if tu, err := e.st.GetTurn(context.Background(), "snap-l0"); err != nil || tu.Status == "taken_back" {
		t.Fatalf("turn l0 = %+v, err = %v, want not taken back", tu, err)
	}
}

func TestSnapshotTurnRevertKeepsModifiedFile(t *testing.T) {
	e := newSnapshotRevertEnv(t)
	ctx := context.Background()
	e.addTurn(t, "snap-m0", 0)

	edited := filepath.Join(e.dir, "edited.txt")
	plain := filepath.Join(e.dir, "plain.txt")
	e.record(t, "snap-m0", edited, "old", "agent", false)
	e.record(t, "snap-m0", plain, "old", "agent", false)
	writeSnapFile(t, edited, "user changed")
	writeSnapFile(t, plain, "agent")

	preview, err := e.backend.ExecuteTurnRevert(ctx, e.threadID, "snap-m0")
	if err != nil {
		t.Fatalf("ExecuteTurnRevert: %v", err)
	}
	kept := map[string]bool{}
	for _, f := range preview.Files {
		kept[f.Path] = f.IsKept
	}
	if !kept["edited.txt"] || kept["plain.txt"] {
		t.Fatalf("kept = %v, want edited.txt only", kept)
	}
	if got := readSnapFile(t, edited); got != "user changed" {
		t.Fatalf("edited.txt = %q, want untouched", got)
	}
	if got := readSnapFile(t, plain); got != "old" {
		t.Fatalf("plain.txt = %q, want old", got)
	}
}

func TestSnapshotTurnRevertSkipsPathOutsideWorkDir(t *testing.T) {
	e := newSnapshotRevertEnv(t)
	ctx := context.Background()
	e.addTurn(t, "snap-o0", 0)

	outside := filepath.Join(t.TempDir(), "outside.txt")
	inside := filepath.Join(e.dir, "in.txt")
	e.record(t, "snap-o0", outside, "old", "agent", false)
	e.record(t, "snap-o0", inside, "old", "agent", false)
	writeSnapFile(t, outside, "agent")
	writeSnapFile(t, inside, "agent")

	preview, err := e.backend.ExecuteTurnRevert(ctx, e.threadID, "snap-o0")
	if err != nil {
		t.Fatalf("ExecuteTurnRevert: %v", err)
	}
	if got := readSnapFile(t, outside); got != "agent" {
		t.Fatalf("outside file = %q, want untouched", got)
	}
	if got := readSnapFile(t, inside); got != "old" {
		t.Fatalf("inside file = %q, want old", got)
	}
	keptOutside := false
	for _, f := range preview.Files {
		if f.IsKept && strings.HasPrefix(f.Path, "..") {
			keptOutside = true
		}
	}
	if !keptOutside {
		t.Fatalf("outside path not marked kept: %+v", preview.Files)
	}
}

func TestSnapshotTurnRevertSkipsSymlink(t *testing.T) {
	e := newSnapshotRevertEnv(t)
	e.addTurn(t, "snap-s0", 0)

	target := filepath.Join(t.TempDir(), "target.txt")
	writeSnapFile(t, target, "agent")
	link := filepath.Join(e.dir, "link.txt")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	e.record(t, "snap-s0", link, "old", "agent", false)

	if _, err := e.backend.ExecuteTurnRevert(context.Background(), e.threadID, "snap-s0"); err != nil {
		t.Fatalf("ExecuteTurnRevert: %v", err)
	}
	if got := readSnapFile(t, target); got != "agent" {
		t.Fatalf("symlink target = %q, want untouched", got)
	}
}

func TestSnapshotTurnRevertNoRecords(t *testing.T) {
	e := newSnapshotRevertEnv(t)
	e.addTurn(t, "snap-n0", 0)

	_, err := e.backend.PreviewTurnRevert(context.Background(), e.threadID, "snap-n0")
	if err == nil || err.Error() != "工作目录不在 Git 仓库中，这一轮也没有可还原的文件快照" {
		t.Fatalf("PreviewTurnRevert error = %v", err)
	}
}
