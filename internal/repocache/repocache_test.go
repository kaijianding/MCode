package repocache

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParseRepo(t *testing.T) {
	t.Parallel()
	tests := []struct {
		raw      string
		wantHost string
		wantPath string
		wantErr  bool
	}{
		{raw: "github.com/owner/repo", wantHost: "github.com", wantPath: "owner/repo"},
		{raw: "https://github.com/owner/repo", wantHost: "github.com", wantPath: "owner/repo"},
		{raw: "https://github.com/owner/repo.git", wantHost: "github.com", wantPath: "owner/repo"},
		{raw: "https://github.com/owner/repo.git/", wantHost: "github.com", wantPath: "owner/repo"},
		{raw: "gitlab.com/group/sub/repo", wantHost: "gitlab.com", wantPath: "group/sub/repo"},
		{raw: "gitlab.com/a/b/c/d", wantHost: "gitlab.com", wantPath: "a/b/c/d"},
		{raw: "gitlab.com/a/b/c/d/e", wantErr: true},
		{raw: "../x/y", wantErr: true},
		{raw: "github.com/a", wantErr: true},
		{raw: "file:///tmp/x", wantErr: true},
		{raw: "git@github.com:a/b", wantErr: true},
		{raw: "http://github.com/a/b", wantErr: true},
		{raw: "github.com/a/b;rm", wantErr: true},
		{raw: "localhost/a/b", wantErr: true},
		{raw: "github.com/a/../b", wantErr: true},
		{raw: "", wantErr: true},
	}

	for _, tc := range tests {
		host, path, err := ParseRepo(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseRepo(%q) expected error, got host=%q path=%q", tc.raw, host, path)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseRepo(%q) unexpected error: %v", tc.raw, err)
			continue
		}
		if host != tc.wantHost || path != tc.wantPath {
			t.Errorf("ParseRepo(%q) = (%q, %q), want (%q, %q)", tc.raw, host, path, tc.wantHost, tc.wantPath)
		}
	}
}

func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not found")
	}
}

func runGitInDir(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, out)
	}
}

func initTestRemoteRepo(t *testing.T) (repoDir, fileURL string) {
	t.Helper()
	repoDir = t.TempDir()
	runGitInDir(t, repoDir, "init")
	runGitInDir(t, repoDir, "config", "user.name", "test")
	runGitInDir(t, repoDir, "config", "user.email", "test@example.com")
	runGitInDir(t, repoDir, "config", "uploadpack.allowFilter", "true")

	commitFile(t, repoDir, "hello.txt", "hello world\n", "first commit")
	commitFile(t, repoDir, "hello.txt", "hello v2\n", "second commit")

	u := &url.URL{Scheme: "file", Path: filepath.ToSlash(repoDir)}
	if !strings.HasPrefix(u.Path, "/") {
		u.Path = "/" + u.Path
	}
	return repoDir, u.String()
}

func commitFile(t *testing.T, repoDir, name, content, msg string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repoDir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitInDir(t, repoDir, "add", name)
	runGitInDir(t, repoDir, "commit", "-m", msg)
}

func TestRepoCacheRun(t *testing.T) {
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
	out, err := cache.Run(ctx, "github.com/owner/repo", []string{"log", "--oneline"}, false)
	if err != nil {
		t.Fatalf("initial Run failed: %v", err)
	}
	got := string(out)
	if !strings.Contains(got, "first commit") || !strings.Contains(got, "second commit") {
		t.Fatalf("log output missing commits:\n%s", got)
	}

	mirrorDir := filepath.Join(cacheRoot, "github.com", "owner", "repo.git")
	if !mirrorExists(mirrorDir) {
		t.Fatalf("expected mirror at %s", mirrorDir)
	}
	stampPath := filepath.Join(mirrorDir, stampName)
	if _, err := os.Stat(stampPath); err != nil {
		t.Fatalf("expected stamp at %s: %v", stampPath, err)
	}

	commitFile(t, remoteDir, "hello.txt", "hello v3\n", "third commit")

	outNoFetch, err := cache.Run(ctx, "github.com/owner/repo", []string{"log", "--oneline"}, false)
	if err != nil {
		t.Fatalf("Run without forceFetch failed: %v", err)
	}
	if strings.Contains(string(outNoFetch), "third commit") {
		t.Fatalf("did not expect third commit before fetch:\n%s", outNoFetch)
	}

	outForce, err := cache.Run(ctx, "github.com/owner/repo", []string{"log", "--oneline"}, true)
	if err != nil {
		t.Fatalf("Run with forceFetch failed: %v", err)
	}
	if !strings.Contains(string(outForce), "third commit") {
		t.Fatalf("expected third commit after forceFetch:\n%s", outForce)
	}

	showOut, err := cache.Run(ctx, "github.com/owner/repo", []string{"show", "HEAD:hello.txt"}, false)
	if err != nil {
		t.Fatalf("show HEAD:hello.txt failed: %v", err)
	}
	if string(showOut) != "hello v3\n" {
		t.Fatalf("show output = %q, want %q", string(showOut), "hello v3\n")
	}
}

func TestRepoCacheRejectsArgs(t *testing.T) {
	t.Parallel()
	cacheRoot := t.TempDir()
	cache := &Cache{
		Root: cacheRoot,
		RemoteURL: func(host, path string) string {
			return "file:///nonexistent"
		},
	}

	ctx := context.Background()
	badCases := [][]string{
		{"push"},
		{"diff", "--output=x"},
		{"grep", "-Ofoo", "x"},
		{"-c"},
		{"log", "-c", "core.pager=cat"},
		{"show", "--git-dir=/tmp"},
		{"diff", "--ext-diff"},
		{"diff", "--no-index", "a", "b"},
		{"grep", "--no-index", "foo"},
		{"blame", "--contents", "x", "f.txt"},
		{"grep", "-f", "pat", "HEAD"},
		{"grep", "-if/etc/passwd", "HEAD"},
		{"grep", "-e", "x", "--file=/etc/passwd", "HEAD"},
		{"diff", "--orderfile=o", "HEAD"},
		{"show", "HEAD:../../config.json"},
		{"log", "/etc/passwd"},
		{"log", "~/x"},
		{},
	}
	for _, args := range badCases {
		if _, err := cache.Run(ctx, "github.com/owner/repo", args, false); err == nil {
			t.Errorf("expected Run(%v) to fail", args)
		}
	}

	entries, err := os.ReadDir(cacheRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected no mirror files created under %s, got %d entries", cacheRoot, len(entries))
	}
}

func TestRepoCacheAllowsCommonArgs(t *testing.T) {
	t.Parallel()
	goodCases := [][]string{
		{"log", "--oneline", "a..b"},
		{"log", "--oneline", "HEAD~1..HEAD"},
		{"log", "-L10,20:dir/f.go"},
		{"show", "HEAD:dir/f.txt"},
		{"diff", "v1", "v2", "--", "internal/ui"},
		{"grep", "-n", "foo", "HEAD", "--", "dir/"},
	}
	for _, args := range goodCases {
		if err := validateGitArgs(args); err != nil {
			t.Errorf("validateGitArgs(%v) unexpected error: %v", args, err)
		}
	}
}

func TestRepoCacheFetchFailureUsesStaleMirror(t *testing.T) {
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
		t.Fatalf("initial Run failed: %v", err)
	}

	// 删除远端仓库使后续 fetch 失败，并把 stamp 回拨到超过 10 分钟前触发过期检查。
	if err := os.RemoveAll(remoteDir); err != nil {
		t.Fatal(err)
	}
	stampPath := filepath.Join(cacheRoot, "github.com", "owner", "repo.git", stampName)
	old := time.Now().Add(-15 * time.Minute)
	if err := os.Chtimes(stampPath, old, old); err != nil {
		t.Fatal(err)
	}

	out, err := cache.Run(ctx, "github.com/owner/repo", []string{"log", "--oneline"}, false)
	if err != nil {
		t.Fatalf("expected stale mirror query to succeed, got error: %v", err)
	}
	lines := strings.SplitN(string(out), "\n", 2)
	if len(lines) < 2 || !strings.HasPrefix(lines[0], "warning: fetch failed") {
		t.Fatalf("expected fetch warning prefix line, got:\n%s", out)
	}
	if !strings.Contains(lines[1], "second commit") {
		t.Fatalf("expected cached log output after warning, got:\n%s", out)
	}
}

func TestRepoCacheConcurrentClone(t *testing.T) {
	t.Parallel()
	requireGit(t)

	_, remoteURL := initTestRemoteRepo(t)
	cache := &Cache{
		Root: t.TempDir(),
		RemoteURL: func(host, path string) string {
			return remoteURL
		},
	}

	const workers = 4
	var wg sync.WaitGroup
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			out, err := cache.Run(context.Background(), "github.com/owner/repo", []string{"log", "--oneline"}, false)
			if err == nil && !strings.Contains(string(out), "second commit") {
				errs[idx] = os.ErrInvalid
				return
			}
			errs[idx] = err
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d failed: %v", i, err)
		}
	}
}
