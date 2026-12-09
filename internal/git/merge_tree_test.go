package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCommitIndexTree 覆盖场景 (c)：
// CommitIndexTree 生成的 commit 的父提交等于 parent，且 HEAD 没变。
func TestCommitIndexTree(t *testing.T) {
	t.Parallel()
	runner, dir := initGitRepo(t)
	ctx := context.Background()

	// 1. 基础提交
	file1 := filepath.Join(dir, "init.txt")
	if err := os.WriteFile(file1, []byte("init\n"), 0644); err != nil {
		t.Fatalf("write init.txt: %v", err)
	}
	if _, err := runner.run(ctx, dir, nil, "add", "init.txt"); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if _, err := runner.run(ctx, dir, nil, "commit", "-m", "init commit"); err != nil {
		t.Fatalf("git commit: %v", err)
	}
	parentCommit, err := runner.RevParse(ctx, dir, "HEAD")
	if err != nil {
		t.Fatalf("rev-parse HEAD: %v", err)
	}

	// 2. 修改/新增文件并 add 到暂存区（调用方事先已 add 好）
	file2 := filepath.Join(dir, "second.txt")
	if err := os.WriteFile(file2, []byte("second\n"), 0644); err != nil {
		t.Fatalf("write second.txt: %v", err)
	}
	if _, err := runner.run(ctx, dir, nil, "add", "second.txt"); err != nil {
		t.Fatalf("git add second.txt: %v", err)
	}

	// 3. 执行 CommitIndexTree
	commitSha, err := runner.CommitIndexTree(ctx, dir, parentCommit, "commit from index")
	if err != nil {
		t.Fatalf("CommitIndexTree failed: %v", err)
	}
	if commitSha == "" {
		t.Fatalf("expected non-empty commitSha")
	}

	// 4. 验证生成的 commit 的父提交等于 parent
	parentOut, err := runner.run(ctx, dir, nil, "rev-parse", commitSha+"^")
	if err != nil {
		t.Fatalf("rev-parse commit parent failed: %v", err)
	}
	actualParent := strings.TrimSpace(string(parentOut))
	if actualParent != parentCommit {
		t.Fatalf("expected parent %s, got %s", parentCommit, actualParent)
	}

	// 5. 验证 HEAD 没变
	headAfter, err := runner.RevParse(ctx, dir, "HEAD")
	if err != nil {
		t.Fatalf("rev-parse HEAD after: %v", err)
	}
	if headAfter != parentCommit {
		t.Fatalf("HEAD changed! expected %s, got %s", parentCommit, headAfter)
	}
}
