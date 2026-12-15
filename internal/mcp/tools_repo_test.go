package mcp

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"mcode/internal/repocache"
)

func TestRepoGitTool(t *testing.T) {
	t.Parallel()

	srvWithout, _, _ := setupTestMCP(t)
	if _, ok := srvWithout.registry.Get("repo_git"); ok {
		t.Fatal("repo_git 不应在未配置 RepoCache 时注册")
	}

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not found")
	}

	remoteDir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = remoteDir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
	runGit("init")
	runGit("config", "user.name", "test")
	runGit("config", "user.email", "test@example.com")
	if err := os.WriteFile(filepath.Join(remoteDir, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-m", "init repo")
	if err := os.WriteFile(filepath.Join(remoteDir, "README.md"), []byte("hello again\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-m", "second commit title")

	u := &url.URL{Scheme: "file", Path: filepath.ToSlash(remoteDir)}
	if !strings.HasPrefix(u.Path, "/") {
		u.Path = "/" + u.Path
	}

	cache := &repocache.Cache{
		Root: t.TempDir(),
		RemoteURL: func(host, path string) string {
			return u.String()
		},
	}
	srvWith, _, _ := setupTestMCPWithOptions(t, func(o *Options) {
		o.RepoCache = cache
	})
	if _, ok := srvWith.registry.Get("repo_git"); !ok {
		t.Fatal("repo_git 应在配置 RepoCache 时注册")
	}

	badRes := callWorkspaceHandler(t, srvWith, "repo_git", ToolContext{Server: srvWith}, map[string]any{
		"repo": "http://github.com/a/b",
		"args": []any{"log", "--oneline"},
	})
	if !badRes.IsError || toolErrorCode(badRes) != CodeInvalidArguments {
		t.Fatalf("非法 repo 应返回 %s 错误, 实际: %+v", CodeInvalidArguments, badRes)
	}

	okRes := callWorkspaceHandler(t, srvWith, "repo_git", ToolContext{Server: srvWith}, map[string]any{
		"repo": "github.com/owner/repo",
		"args": []any{"log", "--oneline"},
	})
	if okRes.IsError {
		t.Fatalf("repo_git 调用失败: %s", okRes.Text)
	}
	if !strings.Contains(okRes.Text, "second commit title") {
		t.Fatalf("输出缺少提交标题:\n%s", okRes.Text)
	}

	// 验证非法分页参数返回 CodeInvalidArguments。
	badPageArgs := []map[string]any{
		{"repo": "github.com/owner/repo", "args": []any{"log", "--oneline"}, "start_line": 0},
		{"repo": "github.com/owner/repo", "args": []any{"log", "--oneline"}, "end_line": 0},
		{"repo": "github.com/owner/repo", "args": []any{"log", "--oneline"}, "start_line": 5, "end_line": 3},
		{"repo": "github.com/owner/repo", "args": []any{"log", "--oneline"}, "start_line": 1.5},
		{"repo": "github.com/owner/repo", "args": []any{"log", "--oneline"}, "end_line": "2"},
	}
	for _, a := range badPageArgs {
		res := callWorkspaceHandler(t, srvWith, "repo_git", ToolContext{Server: srvWith}, a)
		if !res.IsError || toolErrorCode(res) != CodeInvalidArguments {
			t.Fatalf("非法分页参数 %v 应返回 %s, 实际: %+v", a, CodeInvalidArguments, res)
		}
	}

	pageRes := callWorkspaceHandler(t, srvWith, "repo_git", ToolContext{Server: srvWith}, map[string]any{
		"repo":       "github.com/owner/repo",
		"args":       []any{"log", "--oneline"},
		"start_line": float64(2),
		"end_line":   float64(2),
	})
	if pageRes.IsError {
		t.Fatalf("repo_git 分页调用失败: %s", pageRes.Text)
	}
	if !strings.Contains(pageRes.Text, "init repo") || strings.Contains(pageRes.Text, "second commit title") {
		t.Fatalf("第 2 行切片不符合预期:\n%s", pageRes.Text)
	}
}

func TestRepoGitFormatOutput(t *testing.T) {
	t.Parallel()

	short := "line 1\nline 2"
	if got := formatRepoGitOutput(short, 0, 0); got != short {
		t.Fatalf("短输出应保持不变: %q", got)
	}

	sample := "L1\nL2\nL3\nL4\nL5"
	if got := formatRepoGitOutput(sample, 2, 4); got != "L2\nL3\nL4\n[lines 2-4 of 5; pass start_line=5 to continue]" {
		t.Fatalf("区间切片结果不符合预期: %q", got)
	}
	if got := formatRepoGitOutput(sample, 3, 0); got != "L3\nL4\nL5" {
		t.Fatalf("仅传 start_line 结果不符合预期: %q", got)
	}
	if got := formatRepoGitOutput(sample, 0, 2); got != "L1\nL2\n[lines 1-2 of 5; pass start_line=3 to continue]" {
		t.Fatalf("仅传 end_line 结果不符合预期: %q", got)
	}
	if got := formatRepoGitOutput(sample, 6, 0); !strings.Contains(got, "exceeds total 5 lines") {
		t.Fatalf("start_line 超出总行数应有明确提示: %q", got)
	}

	// 多行超 32KB 输出按整行截断并可用提示里的 start_line 无缝续读。
	var lines []string
	for i := 1; i <= 500; i++ {
		lines = append(lines, fmt.Sprintf("line-%03d %s", i, strings.Repeat("a", 90)))
	}
	multi := strings.Join(lines, "\n")

	chunk1 := formatRepoGitOutput(multi, 0, 0)
	if len(chunk1) > repoGitMaxBytes {
		t.Fatalf("首段超出上限: len=%d > %d", len(chunk1), repoGitMaxBytes)
	}
	if strings.Contains(chunk1, "git grep") {
		t.Fatalf("截断提示不应再引导 git grep:\n%s", chunk1)
	}
	reNext := regexp.MustCompile(`Output truncated \(showing lines 1-(\d+) of 500\)\. Pass start_line=(\d+) to read more`)
	m := reNext.FindStringSubmatch(chunk1)
	if len(m) != 3 {
		t.Fatalf("缺少续读行号提示:\n%s", chunk1)
	}
	shownEnd, _ := strconv.Atoi(m[1])
	nextStart, _ := strconv.Atoi(m[2])
	if nextStart != shownEnd+1 {
		t.Fatalf("nextStart=%d != shownEnd+1=%d", nextStart, shownEnd+1)
	}
	lastKeptLine := lines[shownEnd-1]
	if !strings.Contains(chunk1, lastKeptLine+"\nOutput truncated") {
		t.Fatalf("首段未按整行边界截断于第 %d 行", shownEnd)
	}

	chunk2 := formatRepoGitOutput(multi, nextStart, 0)
	if len(chunk2) > repoGitMaxBytes {
		t.Fatalf("续读段超出上限: len=%d > %d", len(chunk2), repoGitMaxBytes)
	}
	expectedNextLine := lines[nextStart-1]
	if !strings.HasPrefix(chunk2, expectedNextLine) {
		t.Fatalf("续读段未从第 %d 行开始: got prefix=%q", nextStart, chunk2[:min(80, len(chunk2))])
	}

	// 单行超 32KB 输出在总行数=1 和 >1 时均不超过上限。
	single := strings.Repeat("界", repoGitMaxBytes)
	gotSingle := formatRepoGitOutput(single, 0, 0)
	if len(gotSingle) > repoGitMaxBytes || !strings.Contains(gotSingle, "line 1 of 1 exceeds limit") {
		t.Fatalf("单行超长截断不符合预期: len=%d tail=%q", len(gotSingle), gotSingle[max(0, len(gotSingle)-120):])
	}

	multiWithLongFirst := single + "\ntail"
	gotLongFirst := formatRepoGitOutput(multiWithLongFirst, 1, 0)
	if len(gotLongFirst) > repoGitMaxBytes || !strings.Contains(gotLongFirst, "Pass start_line=2 for next line") {
		t.Fatalf("首行超长多行输出应提示 start_line=2: len=%d tail=%q", len(gotLongFirst), gotLongFirst[max(0, len(gotLongFirst)-120):])
	}
}
