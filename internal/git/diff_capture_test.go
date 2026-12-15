package git

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func writeCaptureFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

// captureTreeFiles 返回 tree 内全部文件路径（已排序）。
func captureTreeFiles(t *testing.T, runner *Runner, dir, tree string) []string {
	t.Helper()
	var files []string
	for _, line := range strings.Split(runGitOutput(t, runner, dir, "ls-tree", "-r", "--name-only", tree), "\n") {
		if line != "" {
			files = append(files, line)
		}
	}
	sort.Strings(files)
	return files
}

func TestCaptureWorkingTreeReusesIndex(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("复用用户 index", func(t *testing.T) {
		t.Parallel()
		runner, dir := setupTestRepo(t)
		writeCaptureFile(t, dir, ".gitignore", "*.log\n")
		writeCaptureFile(t, dir, "a.txt", "a\n")
		writeCaptureFile(t, dir, "b.txt", "b\n")
		writeCaptureFile(t, dir, "c.txt", "c\n")
		runGitOutput(t, runner, dir, "add", "-A")
		runGitOutput(t, runner, dir, "commit", "-m", "base")

		writeCaptureFile(t, dir, "a.txt", "a modified\n") // 已跟踪、未暂存的修改
		writeCaptureFile(t, dir, "b.txt", "b staged\n")   // 仅暂存的改动
		runGitOutput(t, runner, dir, "add", "b.txt")
		if err := os.Remove(filepath.Join(dir, "c.txt")); err != nil { // 已删除
			t.Fatal(err)
		}
		writeCaptureFile(t, dir, "new.txt", "new\n")       // 未跟踪，应包含
		writeCaptureFile(t, dir, "ignored.log", "x\n")     // 被忽略，应排除
		writeCaptureFile(t, dir, "forced.log", "forced\n") // add -f：只在 index 中，应包含
		runGitOutput(t, runner, dir, "add", "-f", "forced.log")

		indexPath := filepath.Join(dir, ".git", "index")
		before, err := os.ReadFile(indexPath)
		if err != nil {
			t.Fatal(err)
		}

		tree, err := runner.captureWorkingTree(ctx, dir)
		if err != nil {
			t.Fatalf("captureWorkingTree: %v", err)
		}

		want := []string{".gitignore", "README.md", "a.txt", "b.txt", "forced.log", "new.txt"}
		if got := captureTreeFiles(t, runner, dir, tree); strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("tree 文件 = %v, want %v", got, want)
		}
		if got := runGitOutput(t, runner, dir, "show", tree+":a.txt"); got != "a modified\n" {
			t.Errorf("a.txt = %q", got)
		}
		if got := runGitOutput(t, runner, dir, "show", tree+":b.txt"); got != "b staged\n" {
			t.Errorf("b.txt = %q", got)
		}

		after, err := os.ReadFile(indexPath)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(before, after) {
			t.Error("用户 .git/index 被修改")
		}

		// index 不存在时回退到 read-tree HEAD：结果与复用路径一致，但不含 force-add 的文件。
		if err := os.Remove(indexPath); err != nil {
			t.Fatal(err)
		}
		fallback, err := runner.captureWorkingTree(ctx, dir)
		if err != nil {
			t.Fatalf("captureWorkingTree 回退路径: %v", err)
		}
		wantFallback := []string{".gitignore", "README.md", "a.txt", "b.txt", "new.txt"}
		if got := captureTreeFiles(t, runner, dir, fallback); strings.Join(got, "|") != strings.Join(wantFallback, "|") {
			t.Errorf("回退 tree 文件 = %v, want %v", got, wantFallback)
		}
	})

	t.Run("尚无提交的仓库", func(t *testing.T) {
		t.Parallel()
		gitBin, tplDir := ensureEmptyRepoTemplate(t)
		dir := t.TempDir()
		if err := copyDirContents(tplDir, dir); err != nil {
			t.Fatal(err)
		}
		runner := NewRunner(gitBin, 4)

		writeCaptureFile(t, dir, "staged.txt", "s\n")
		writeCaptureFile(t, dir, "untracked.txt", "u\n")
		runGitOutput(t, runner, dir, "add", "staged.txt")

		indexPath := filepath.Join(dir, ".git", "index")
		before, err := os.ReadFile(indexPath)
		if err != nil {
			t.Fatal(err)
		}
		tree, err := runner.captureWorkingTree(ctx, dir)
		if err != nil {
			t.Fatalf("captureWorkingTree: %v", err)
		}
		want := []string{"staged.txt", "untracked.txt"}
		if got := captureTreeFiles(t, runner, dir, tree); strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("tree 文件 = %v, want %v", got, want)
		}
		after, _ := os.ReadFile(indexPath)
		if !bytes.Equal(before, after) {
			t.Error("用户 .git/index 被修改")
		}

		// 既无提交也无 index 时仍可快照。
		if err := os.Remove(indexPath); err != nil {
			t.Fatal(err)
		}
		tree, err = runner.captureWorkingTree(ctx, dir)
		if err != nil {
			t.Fatalf("captureWorkingTree 无 index: %v", err)
		}
		if got := captureTreeFiles(t, runner, dir, tree); strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("无 index tree 文件 = %v, want %v", got, want)
		}
	})
}
