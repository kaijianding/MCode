package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runGitOutput 在测试仓库里执行一条 git 命令并返回标准输出。
func runGitOutput(t *testing.T, runner *Runner, dir string, args ...string) string {
	t.Helper()
	out, err := runner.run(context.Background(), dir, nil, args...)
	if err != nil {
		t.Fatalf("git %s: %v", strings.Join(args, " "), err)
	}
	return string(out)
}

// headFiles 返回 HEAD 树里的全部文件路径。
func headFiles(t *testing.T, runner *Runner, dir string) map[string]bool {
	t.Helper()
	files := map[string]bool{}
	for _, line := range strings.Split(runGitOutput(t, runner, dir, "ls-tree", "-r", "--name-only", "HEAD"), "\n") {
		if line != "" {
			files[line] = true
		}
	}
	return files
}

// ChangedFiles 要给出单字符状态，重命名带来源路径，带空格的路径保持原样。
func TestRunner_ChangedFiles(t *testing.T) {
	t.Parallel()
	runner, dir := setupTestRepo(t)
	ctx := context.Background()

	spaced := filepath.Join(dir, "带 空格.txt")
	if err := os.WriteFile(spaced, []byte("新文件\n"), 0644); err != nil {
		t.Fatalf("write 带 空格.txt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Changed\n"), 0644); err != nil {
		t.Fatalf("write README.md: %v", err)
	}
	runGitOutput(t, runner, dir, "mv", "README.md", "RENAMED.md")

	files, err := runner.ChangedFiles(ctx, dir)
	if err != nil {
		t.Fatalf("ChangedFiles failed: %v", err)
	}

	byPath := map[string]ChangedFile{}
	for _, file := range files {
		byPath[file.Path] = file
	}
	if got := byPath["带 空格.txt"]; got.Status != "?" || got.OrigPath != "" {
		t.Errorf("带空格的新文件解析错误: %+v", got)
	}
	if got := byPath["RENAMED.md"]; got.Status != "R" || got.OrigPath != "README.md" {
		t.Errorf("重命名解析错误: %+v", got)
	}
}

// 重命名要同时提交新旧路径，提交后工作区干净。
func TestRunner_CommitSelectedRename(t *testing.T) {
	t.Parallel()
	runner, dir := setupTestRepo(t)
	ctx := context.Background()

	runGitOutput(t, runner, dir, "mv", "README.md", "RENAMED.md")

	if err := runner.CommitSelected(ctx, dir, []string{"README.md", "RENAMED.md"}, "重命名 README"); err != nil {
		t.Fatalf("CommitSelected failed: %v", err)
	}

	files := headFiles(t, runner, dir)
	if files["README.md"] || !files["RENAMED.md"] {
		t.Fatalf("重命名结果不对: %v", files)
	}
	if status := strings.TrimSpace(runGitOutput(t, runner, dir, "status", "--porcelain=v1")); status != "" {
		t.Errorf("提交后工作区应干净: %q", status)
	}
}
