package repocache

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mcode/internal/filelock"
)

func setMirrorStampsTime(t *testing.T, mirrorDir string, ts time.Time) {
	t.Helper()
	for _, name := range []string{usedStampName, stampName} {
		p := filepath.Join(mirrorDir, name)
		if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := os.Chtimes(p, ts, ts); err != nil {
			t.Fatalf("Chtimes %s: %v", p, err)
		}
	}
}

func TestPruneMissingOrNilRoot(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	cases := []*Cache{
		nil,
		{Root: ""},
		{Root: "   "},
		{Root: filepath.Join(t.TempDir(), "missing")},
	}
	for i, c := range cases {
		rep, err := c.Prune(ctx, PruneConfig{})
		if err != nil {
			t.Fatalf("case %d unexpected error: %v", i, err)
		}
		if rep != (PruneReport{}) {
			t.Fatalf("case %d report = %+v, want zero", i, rep)
		}
	}
}

func TestPruneByMaxAge(t *testing.T) {
	t.Parallel()
	requireGit(t)

	_, remoteURL := initTestRemoteRepo(t)
	cacheRoot := t.TempDir()
	cache := &Cache{
		Root: cacheRoot,
		RemoteURL: func(host, path string) string {
			return remoteURL
		},
	}

	ctx := context.Background()
	if _, err := cache.Run(ctx, "github.com/owner/old-repo", []string{"log", "--oneline"}, false); err != nil {
		t.Fatalf("clone old-repo: %v", err)
	}
	if _, err := cache.Run(ctx, "github.com/owner/fresh-repo", []string{"log", "--oneline"}, false); err != nil {
		t.Fatalf("clone fresh-repo: %v", err)
	}

	oldMirrorDir := filepath.Join(cacheRoot, "github.com", "owner", "old-repo.git")
	freshMirrorDir := filepath.Join(cacheRoot, "github.com", "owner", "fresh-repo.git")
	now := time.Now()
	setMirrorStampsTime(t, oldMirrorDir, now.Add(-31*24*time.Hour))

	rep, err := cache.Prune(ctx, PruneConfig{Now: now})
	if err != nil {
		t.Fatalf("Prune failed: %v", err)
	}
	if rep.MirrorsRemoved != 1 || rep.OrphansRemoved != 0 || rep.FreedBytes <= 0 {
		t.Fatalf("unexpected report: %+v", rep)
	}
	if mirrorExists(oldMirrorDir) {
		t.Fatalf("expected old mirror %s to be removed", oldMirrorDir)
	}
	if !mirrorExists(freshMirrorDir) {
		t.Fatalf("expected fresh mirror %s to remain", freshMirrorDir)
	}

	// 被清理的镜像再次查询时可自动重新克隆。
	out, err := cache.Run(ctx, "github.com/owner/old-repo", []string{"log", "--oneline"}, false)
	if err != nil {
		t.Fatalf("re-clone old-repo failed: %v", err)
	}
	if !strings.Contains(string(out), "second commit") {
		t.Fatalf("unexpected re-cloned output:\n%s", out)
	}
}

func TestPruneOfflineUsedRepoNotExpired(t *testing.T) {
	t.Parallel()
	requireGit(t)

	remoteDir, remoteURL := initTestRemoteRepo(t)
	cacheRoot := t.TempDir()
	cache := &Cache{
		Root: cacheRoot,
		RemoteURL: func(host, path string) string {
			return remoteURL
		},
	}

	ctx := context.Background()
	if _, err := cache.Run(ctx, "github.com/owner/repo", []string{"log", "--oneline"}, false); err != nil {
		t.Fatalf("initial clone: %v", err)
	}

	if err := os.RemoveAll(remoteDir); err != nil {
		t.Fatal(err)
	}

	mirrorDir := filepath.Join(cacheRoot, "github.com", "owner", "repo.git")
	old := time.Now().Add(-31 * 24 * time.Hour)
	setMirrorStampsTime(t, mirrorDir, old)

	out, err := cache.Run(ctx, "github.com/owner/repo", []string{"log", "--oneline"}, false)
	if err != nil {
		t.Fatalf("offline fallback Run failed: %v", err)
	}
	if !strings.HasPrefix(string(out), "warning: fetch failed") {
		t.Fatalf("expected fetch warning prefix, got:\n%s", out)
	}

	// mcode-fetched 仍保持过期状态，mcode-used 已被刷新。
	fetchInfo, err := os.Stat(filepath.Join(mirrorDir, stampName))
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(fetchInfo.ModTime()) < 30*24*time.Hour {
		t.Fatalf("expected %s not to be refreshed on fetch failure", stampName)
	}

	rep, err := cache.Prune(ctx, PruneConfig{})
	if err != nil {
		t.Fatalf("Prune failed: %v", err)
	}
	if rep.MirrorsRemoved != 0 {
		t.Fatalf("expected offline-used mirror to stay, got %+v", rep)
	}
	if !mirrorExists(mirrorDir) {
		t.Fatalf("expected mirror %s to remain after offline query", mirrorDir)
	}
}

func TestPruneByMaxBytesLRU(t *testing.T) {
	t.Parallel()
	requireGit(t)

	_, remoteURL := initTestRemoteRepo(t)
	cacheRoot := t.TempDir()
	cache := &Cache{
		Root: cacheRoot,
		RemoteURL: func(host, path string) string {
			return remoteURL
		},
	}

	ctx := context.Background()
	repos := []string{"github.com/owner/repo-1", "github.com/owner/repo-2", "github.com/owner/repo-3"}
	dirs := make([]string, len(repos))
	sizes := make([]int64, len(repos))
	for i, r := range repos {
		if _, err := cache.Run(ctx, r, []string{"log", "--oneline"}, false); err != nil {
			t.Fatalf("clone %s: %v", r, err)
		}
		dirs[i] = filepath.Join(cacheRoot, filepath.FromSlash(r)+".git")
		sz, err := dirSize(ctx, dirs[i])
		if err != nil {
			t.Fatalf("dirSize %s: %v", dirs[i], err)
		}
		sizes[i] = sz
	}

	now := time.Now()
	setMirrorStampsTime(t, dirs[0], now.Add(-6*time.Hour))
	setMirrorStampsTime(t, dirs[1], now.Add(-4*time.Hour))
	setMirrorStampsTime(t, dirs[2], now.Add(-2*time.Hour))

	rep, err := cache.Prune(ctx, PruneConfig{
		Now:      now,
		MaxAge:   -1,
		MaxBytes: sizes[1] + sizes[2],
		MinIdle:  time.Hour,
	})
	if err != nil {
		t.Fatalf("Prune failed: %v", err)
	}
	if rep.MirrorsRemoved != 1 || rep.FreedBytes != sizes[0] {
		t.Fatalf("unexpected report: %+v (want MirrorsRemoved=1 FreedBytes=%d)", rep, sizes[0])
	}
	if mirrorExists(dirs[0]) {
		t.Fatalf("expected oldest mirror %s to be evicted", dirs[0])
	}
	if !mirrorExists(dirs[1]) || !mirrorExists(dirs[2]) {
		t.Fatalf("expected newer mirrors to remain: d1=%v d2=%v", mirrorExists(dirs[1]), mirrorExists(dirs[2]))
	}
}

func TestPruneProtectsRecentlyUsedMirror(t *testing.T) {
	t.Parallel()
	requireGit(t)

	_, remoteURL := initTestRemoteRepo(t)
	cacheRoot := t.TempDir()
	cache := &Cache{
		Root: cacheRoot,
		RemoteURL: func(host, path string) string {
			return remoteURL
		},
	}

	ctx := context.Background()
	if _, err := cache.Run(ctx, "github.com/owner/repo", []string{"log", "--oneline"}, false); err != nil {
		t.Fatalf("clone repo: %v", err)
	}
	mirrorDir := filepath.Join(cacheRoot, "github.com", "owner", "repo.git")
	usedAt := mirrorLastUsed(mirrorDir)

	rep, err := cache.Prune(ctx, PruneConfig{
		Now:      usedAt.Add(10 * time.Minute),
		MaxAge:   -1,
		MaxBytes: 1,
		MinIdle:  time.Hour,
	})
	if err != nil {
		t.Fatalf("Prune within MinIdle failed: %v", err)
	}
	if rep.MirrorsRemoved != 0 || !mirrorExists(mirrorDir) {
		t.Fatalf("expected mirror to be protected within MinIdle, rep=%+v", rep)
	}

	rep, err = cache.Prune(ctx, PruneConfig{
		Now:      usedAt.Add(2 * time.Hour),
		MaxAge:   -1,
		MaxBytes: 1,
		MinIdle:  time.Hour,
	})
	if err != nil {
		t.Fatalf("Prune past MinIdle failed: %v", err)
	}
	if rep.MirrorsRemoved != 1 || mirrorExists(mirrorDir) {
		t.Fatalf("expected mirror to be removed past MinIdle, rep=%+v", rep)
	}
}

func TestPruneSkipsLockedMirrorAndOrphan(t *testing.T) {
	t.Parallel()
	requireGit(t)

	_, remoteURL := initTestRemoteRepo(t)
	cacheRoot := t.TempDir()
	cache := &Cache{
		Root: cacheRoot,
		RemoteURL: func(host, path string) string {
			return remoteURL
		},
	}

	ctx := context.Background()
	if _, err := cache.Run(ctx, "github.com/owner/locked", []string{"log", "--oneline"}, false); err != nil {
		t.Fatalf("clone locked: %v", err)
	}
	if _, err := cache.Run(ctx, "github.com/owner/weird.git.tmp-1", []string{"log", "--oneline"}, false); err != nil {
		t.Fatalf("clone weird: %v", err)
	}

	lockedDir := filepath.Join(cacheRoot, "github.com", "owner", "locked.git")
	weirdDir := filepath.Join(cacheRoot, "github.com", "owner", "weird.git.tmp-1.git")
	lockedOrphan := lockedDir + ".tmp-101"
	unlockedTmp := filepath.Join(cacheRoot, "github.com", "owner", "free.git.tmp-202")
	unlockedOld := filepath.Join(cacheRoot, "github.com", "owner", "free.git.old-303")

	for _, dir := range []string{lockedOrphan, unlockedTmp, unlockedOld} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "tmp.dat"), []byte("junk"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	now := time.Now()
	setMirrorStampsTime(t, lockedDir, now.Add(-31*24*time.Hour))

	lock, err := filelock.TryAcquire(lockedDir + ".lock")
	if err != nil {
		t.Fatalf("TryAcquire: %v", err)
	}
	lockClosed := false
	t.Cleanup(func() {
		if !lockClosed {
			_ = lock.Close()
		}
	})

	rep, err := cache.Prune(ctx, PruneConfig{Now: now})
	if err != nil {
		t.Fatalf("Prune while locked failed: %v", err)
	}
	if rep.MirrorsRemoved != 0 || rep.OrphansRemoved != 2 {
		t.Fatalf("unexpected report while locked: %+v", rep)
	}
	if !mirrorExists(lockedDir) {
		t.Fatalf("expected locked mirror %s to stay", lockedDir)
	}
	if _, err := os.Stat(lockedOrphan); err != nil {
		t.Fatalf("expected locked orphan %s to stay: %v", lockedOrphan, err)
	}
	if _, err := os.Stat(unlockedTmp); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected unlocked orphan %s to be removed, err=%v", unlockedTmp, err)
	}
	if _, err := os.Stat(unlockedOld); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected unlocked orphan %s to be removed, err=%v", unlockedOld, err)
	}
	if !mirrorExists(weirdDir) {
		t.Fatalf("expected valid mirror %s not to be treated as orphan", weirdDir)
	}

	if err := lock.Close(); err != nil {
		t.Fatalf("lock.Close: %v", err)
	}
	lockClosed = true

	rep, err = cache.Prune(ctx, PruneConfig{Now: now})
	if err != nil {
		t.Fatalf("Prune after unlock failed: %v", err)
	}
	if rep.MirrorsRemoved != 1 || rep.OrphansRemoved != 1 {
		t.Fatalf("unexpected report after unlock: %+v", rep)
	}
	if mirrorExists(lockedDir) {
		t.Fatalf("expected unlocked mirror %s to be removed", lockedDir)
	}
	if _, err := os.Stat(lockedOrphan); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected unlocked orphan %s to be removed, err=%v", lockedOrphan, err)
	}
	if !mirrorExists(weirdDir) {
		t.Fatalf("expected valid mirror %s to remain", weirdDir)
	}
}

func TestPruneIgnoresSymlinks(t *testing.T) {
	t.Parallel()

	outsideDir := t.TempDir()
	outsideHead := filepath.Join(outsideDir, "HEAD")
	outsideSecret := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideHead, []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outsideSecret, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-40 * 24 * time.Hour)
	if err := os.Chtimes(outsideHead, old, old); err != nil {
		t.Fatal(err)
	}

	cacheRoot := t.TempDir()
	ownerDir := filepath.Join(cacheRoot, "github.com", "owner")
	if err := os.MkdirAll(ownerDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(ownerDir, "link.git")); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(ownerDir, "repo.git.tmp-123")); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}

	cache := &Cache{Root: cacheRoot}
	rep, err := cache.Prune(context.Background(), PruneConfig{
		MaxAge:   24 * time.Hour,
		MaxBytes: 1,
		MinIdle:  -1,
	})
	if err != nil {
		t.Fatalf("Prune failed: %v", err)
	}
	if rep != (PruneReport{}) {
		t.Fatalf("expected zero report for symlinks, got %+v", rep)
	}

	// 若 Root 本身是符号链接，也不得跟随或清理目标目录内容。
	linkRoot := filepath.Join(t.TempDir(), "root-link")
	if err := os.Symlink(outsideDir, linkRoot); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	rep, err = (&Cache{Root: linkRoot}).Prune(context.Background(), PruneConfig{
		MaxAge:   24 * time.Hour,
		MaxBytes: 1,
		MinIdle:  -1,
	})
	if err != nil {
		t.Fatalf("Prune on symlink root failed: %v", err)
	}
	if rep != (PruneReport{}) {
		t.Fatalf("expected zero report for symlink root, got %+v", rep)
	}

	if _, err := os.Stat(outsideSecret); err != nil {
		t.Fatalf("outside secret must remain intact: %v", err)
	}
	if _, err := os.Stat(outsideHead); err != nil {
		t.Fatalf("outside HEAD must remain intact: %v", err)
	}
}

func TestPruneBackwardCompatNoUsedStamp(t *testing.T) {
	t.Parallel()
	requireGit(t)

	_, remoteURL := initTestRemoteRepo(t)
	cacheRoot := t.TempDir()
	cache := &Cache{
		Root: cacheRoot,
		RemoteURL: func(host, path string) string {
			return remoteURL
		},
	}

	ctx := context.Background()
	if _, err := cache.Run(ctx, "github.com/owner/legacy", []string{"log", "--oneline"}, false); err != nil {
		t.Fatalf("clone legacy: %v", err)
	}

	mirrorDir := filepath.Join(cacheRoot, "github.com", "owner", "legacy.git")
	if err := os.Remove(filepath.Join(mirrorDir, usedStampName)); err != nil {
		t.Fatalf("remove %s: %v", usedStampName, err)
	}
	old := time.Now().Add(-31 * 24 * time.Hour)
	setMirrorStampsTime(t, mirrorDir, old)

	rep, err := cache.Prune(ctx, PruneConfig{})
	if err != nil {
		t.Fatalf("Prune failed: %v", err)
	}
	if rep.MirrorsRemoved != 1 || mirrorExists(mirrorDir) {
		t.Fatalf("expected legacy mirror without %s to be pruned via %s, rep=%+v", usedStampName, stampName, rep)
	}
}

func TestPruneContextCanceled(t *testing.T) {
	t.Parallel()
	requireGit(t)

	_, remoteURL := initTestRemoteRepo(t)
	cacheRoot := t.TempDir()
	cache := &Cache{
		Root: cacheRoot,
		RemoteURL: func(host, path string) string {
			return remoteURL
		},
	}

	if _, err := cache.Run(context.Background(), "github.com/owner/repo", []string{"log", "--oneline"}, false); err != nil {
		t.Fatalf("clone repo: %v", err)
	}
	mirrorDir := filepath.Join(cacheRoot, "github.com", "owner", "repo.git")
	setMirrorStampsTime(t, mirrorDir, time.Now().Add(-31*24*time.Hour))

	orphanDir := mirrorDir + ".tmp-999"
	if err := os.MkdirAll(orphanDir, 0o755); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	rep, err := cache.Prune(ctx, PruneConfig{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if rep != (PruneReport{}) {
		t.Fatalf("expected zero report on canceled ctx, got %+v", rep)
	}
	if !mirrorExists(mirrorDir) {
		t.Fatalf("expected mirror %s to stay on canceled ctx", mirrorDir)
	}
	if _, err := os.Stat(orphanDir); err != nil {
		t.Fatalf("expected orphan %s to stay on canceled ctx: %v", orphanDir, err)
	}
}
