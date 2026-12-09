package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunner_Checkout(t *testing.T) {
	t.Parallel()
	runner, dir := setupTestRepo(t)
	ctx := context.Background()

	if _, err := runner.run(ctx, dir, nil, "branch", "feature-checkout"); err != nil {
		t.Fatalf("git branch: %v", err)
	}
	if err := runner.Checkout(ctx, dir, "feature-checkout"); err != nil {
		t.Fatalf("Checkout failed: %v", err)
	}
	branch, err := runner.CurrentBranch(ctx, dir)
	if err != nil {
		t.Fatalf("CurrentBranch failed: %v", err)
	}
	if branch != "feature-checkout" {
		t.Errorf("expected branch feature-checkout, got %q", branch)
	}

	if err := runner.Checkout(ctx, dir, ""); err == nil {
		t.Errorf("expected error for empty branch name, got nil")
	}
	if err := runner.Checkout(ctx, dir, "-f"); err == nil {
		t.Errorf("expected error for branch name starting with '-', got nil")
	}
}

func TestRunner_CheckoutDoesNotRestoreFile(t *testing.T) {
	t.Parallel()
	runner, dir := setupTestRepo(t)
	path := filepath.Join(dir, "README.md")
	if err := os.WriteFile(path, []byte("未提交的内容\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := runner.Checkout(context.Background(), dir, "README.md"); err == nil {
		t.Fatal("不存在的分支不应被解释为文件恢复")
	}
	content, err := os.ReadFile(path)
	if err != nil || string(content) != "未提交的内容\n" {
		t.Fatalf("工作区内容被覆盖: %q, %v", content, err)
	}
}

func TestRunner_PushUsesConfiguredUpstream(t *testing.T) {
	t.Parallel()
	runner, dir := setupTestRepo(t)
	ctx := context.Background()
	remoteDir := filepath.Join(t.TempDir(), "upstream.git")
	run := func(args ...string) {
		t.Helper()
		if _, err := runner.run(ctx, dir, nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "--bare", remoteDir)
	run("remote", "add", "origin", remoteDir)
	// 本地分支和上游分支不同名，并且默认推送目标故意无效。
	run("checkout", "-b", "local-feature")
	run("push", "--set-upstream", "origin", "HEAD:refs/heads/upstream-feature")
	run("config", "push.default", "simple")
	run("config", "remote.pushDefault", "missing-remote")
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("new\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := runner.Commit(ctx, dir, "update"); err != nil {
		t.Fatal(err)
	}
	if err := runner.Push(ctx, dir); err != nil {
		t.Fatal(err)
	}
	local, err := runner.RevParse(ctx, dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	remote, err := runner.RevParse(ctx, remoteDir, "refs/heads/upstream-feature")
	if err != nil || local != remote {
		t.Fatalf("未推送至配置的上游: local=%q remote=%q err=%v", local, remote, err)
	}
}

func TestRunner_Commit(t *testing.T) {
	t.Parallel()
	runner, dir := setupTestRepo(t)
	ctx := context.Background()

	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("hello\n"), 0644); err != nil {
		t.Fatalf("write new.txt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# changed\n"), 0644); err != nil {
		t.Fatalf("write README.md: %v", err)
	}

	if err := runner.Commit(ctx, dir, "  add new file  "); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}

	entries, err := runner.Status(ctx, dir)
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("expected clean status after commit, got %+v", entries)
	}

	out, err := runner.run(ctx, dir, nil, "log", "--format=%s")
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	if !strings.Contains(string(out), "add new file") {
		t.Errorf("expected commit message in log, got:\n%s", out)
	}

	if err := runner.Commit(ctx, dir, "   "); err == nil {
		t.Errorf("expected error for empty commit message, got nil")
	}
}

func TestRunner_Push(t *testing.T) {
	t.Parallel()
	runner, dir := setupTestRepo(t)
	ctx := context.Background()

	bareDir := filepath.Join(t.TempDir(), "remote.git")
	if _, err := runner.run(ctx, t.TempDir(), nil, "init", "--bare", bareDir); err != nil {
		t.Fatalf("git init --bare: %v", err)
	}
	if _, err := runner.run(ctx, dir, nil, "remote", "add", "origin", bareDir); err != nil {
		t.Fatalf("git remote add: %v", err)
	}
	if _, err := runner.run(ctx, dir, nil, "checkout", "-b", "feature-push"); err != nil {
		t.Fatalf("git checkout -b: %v", err)
	}

	// 首次推送：无上游，走 --set-upstream origin <branch>
	if err := runner.Push(ctx, dir); err != nil {
		t.Fatalf("first Push failed: %v", err)
	}
	localHead, err := runner.RevParse(ctx, dir, "HEAD")
	if err != nil {
		t.Fatalf("rev-parse HEAD: %v", err)
	}
	remoteHead, err := runner.RevParse(ctx, bareDir, "refs/heads/feature-push")
	if err != nil {
		t.Fatalf("expected feature-push in bare remote: %v", err)
	}
	if remoteHead != localHead {
		t.Errorf("expected remote head %s, got %s", localHead, remoteHead)
	}

	// 再次提交后已有上游，走无参 git push
	if err := os.WriteFile(filepath.Join(dir, "second.txt"), []byte("second\n"), 0644); err != nil {
		t.Fatalf("write second.txt: %v", err)
	}
	if err := runner.Commit(ctx, dir, "second commit"); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	if err := runner.Push(ctx, dir); err != nil {
		t.Fatalf("second Push failed: %v", err)
	}
	localHead, err = runner.RevParse(ctx, dir, "HEAD")
	if err != nil {
		t.Fatalf("rev-parse HEAD: %v", err)
	}
	remoteHead, err = runner.RevParse(ctx, bareDir, "refs/heads/feature-push")
	if err != nil {
		t.Fatalf("rev-parse remote feature-push: %v", err)
	}
	if remoteHead != localHead {
		t.Errorf("expected remote head %s after second push, got %s", localHead, remoteHead)
	}
}
