package swarm

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"mcode/internal/git"
)

const landingBase = "one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\n"

// TestMain 在测试二进制被临时链接成 git 替身时走替身分支，否则正常跑测试。
func TestMain(m *testing.M) {
	if cfg, ok := gitWrapperConfigPath(); ok {
		os.Exit(runGitWrapperHelper(cfg))
	}
	home, err := os.MkdirTemp("", "mcode-swarm-test-home-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create test home: %v\n", err)
		os.Exit(1)
	}
	if err := os.Setenv("HOME", home); err != nil {
		_ = os.RemoveAll(home)
		fmt.Fprintf(os.Stderr, "set HOME: %v\n", err)
		os.Exit(1)
	}
	if err := os.Setenv("USERPROFILE", home); err != nil {
		_ = os.RemoveAll(home)
		fmt.Fprintf(os.Stderr, "set USERPROFILE: %v\n", err)
		os.Exit(1)
	}
	code := m.Run()
	cleanupTestRepoTemplate()
	_ = os.RemoveAll(home)
	os.Exit(code)
}

// gitWrapperConfigPath 判断当前进程是否是 git 替身：替身旁边放着配置文件。
func gitWrapperConfigPath() (string, bool) {
	exe, err := os.Executable()
	if err != nil {
		return "", false
	}
	cfg := filepath.Join(filepath.Dir(exe), "git-wrapper.conf")
	if _, err := os.Stat(cfg); err != nil {
		return "", false
	}
	return cfg, true
}

// runGitWrapperHelper 把命令转发给真实 git；首次 update-ref HEAD 时改用配置里的外部提交，
// 用于模拟落地期间 HEAD 被外部移动。
func runGitWrapperHelper(cfg string) int {
	realGit, other, flag := "", "", ""
	if data, err := os.ReadFile(cfg); err == nil {
		fields := strings.Split(strings.TrimSpace(string(data)), "\n")
		if len(fields) == 3 {
			realGit, other, flag = fields[0], fields[1], fields[2]
		}
	}
	if realGit == "" {
		if path, err := exec.LookPath("git"); err == nil {
			realGit = path
		}
	}
	if realGit == "" {
		return 127
	}
	args := os.Args[1:]
	if other == "fail-reset" && len(args) >= 4 && args[0] == "reset" && args[1] == "-q" {
		if err := os.Remove(flag); err == nil {
			fmt.Fprintln(os.Stderr, "模拟索引同步失败")
			return 1
		}
	}
	if len(args) >= 6 && args[0] == "update-ref" && args[3] == "HEAD" && other != "" && other != "fail-reset" {
		if err := os.Remove(flag); err == nil {
			// 先替外部把 HEAD 挪走，再让原来的 update-ref 因旧值不匹配而失败。
			if code := runGitCommand(realGit, []string{"update-ref", "HEAD", other, args[5]}); code != 0 {
				return code
			}
		}
	}
	return runGitCommand(realGit, args)
}

func runGitCommand(realGit string, args []string) int {
	cmd := exec.Command(realGit, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return exitErr.ExitCode()
		}
		return 1
	}
	return 0
}

// linkOrCopyFile 优先硬链接测试二进制，跨卷时退回复制。
func linkOrCopyFile(src, dst string) error {
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func writeGitWrapper(t *testing.T, dir, realGit, other, flag string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		wrapper := filepath.Join(dir, "git.exe")
		if err := linkOrCopyFile(os.Args[0], wrapper); err != nil {
			t.Fatalf("创建 git 替身失败: %v", err)
		}
		cfg := filepath.Join(dir, "git-wrapper.conf")
		if err := os.WriteFile(cfg, []byte(realGit+"\n"+other+"\n"+flag+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		return wrapper
	}
	quote := func(s string) string {
		return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
	}
	var body string
	if other == "fail-reset" {
		body = fmt.Sprintf(`#!/bin/sh
set -eu
real_git=%s
flag=%s
if [ "$#" -ge 4 ] && [ "$1" = "reset" ] && [ "$2" = "-q" ] && rm "$flag" 2>/dev/null; then
  printf '模拟索引同步失败\n' >&2
  exit 1
fi
exec "$real_git" "$@"
`, quote(realGit), quote(flag))
	} else {
		body = fmt.Sprintf(`#!/bin/sh
set -eu
real_git=%s
other=%s
flag=%s
if [ "$#" -ge 6 ] && [ "$1" = "update-ref" ] && [ "$4" = "HEAD" ] && rm "$flag" 2>/dev/null; then
  "$real_git" update-ref HEAD "$other" "$6"
fi
exec "$real_git" "$@"
`, quote(realGit), quote(other), quote(flag))
	}
	wrapper := filepath.Join(dir, "git")
	if err := os.WriteFile(wrapper, []byte(body), 0o755); err != nil {
		t.Fatalf("创建 git 替身失败: %v", err)
	}
	return wrapper
}

func newCommitLandingManager(t *testing.T) (*Manager, *fakeDriver, string) {
	t.Helper()
	runner, root := initTestRepo(t)
	writePipelineFile(t, root, "lines.txt", landingBase)
	gitTestRun(t, root, "add", "lines.txt")
	gitTestRun(t, root, "commit", "-qm", "base lines")
	driver := newFakeDriver()
	m := NewManager(Options{Git: runner, Driver: driver, WorktreeDir: filepath.Join(t.TempDir(), "worktrees")})
	m.SetSettingsFunc(func() Settings { return Settings{AutoMerge: true} })
	return m, driver, root
}

func startCommitLandingBee(t *testing.T, m *Manager, root, lead string, index int) Bee {
	t.Helper()
	bee, err := m.startSingleBee(context.Background(), lead, "project", root, BeeSpec{Name: fmt.Sprintf("Bee-%d", index), Task: "修改文本", Prompt: "修改文本"}, index, lead)
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	if m.leads[lead] == nil {
		m.leads[lead] = &leadState{leadThreadID: lead, leadWorkDir: root, enabled: true}
	}
	m.leads[lead].bees = append(m.leads[lead].bees, bee)
	m.mu.Unlock()
	return bee
}

func landCommitBee(m *Manager, root, lead string, bee *Bee) bool {
	mu := m.getLeadMergeMutex(lead)
	mu.Lock()
	defer mu.Unlock()
	return m.mergeBee(context.Background(), lead, root, bee)
}

func assertLandingFile(t *testing.T, root, want string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "lines.txt"))
	if err != nil || string(data) != want {
		t.Fatalf("文件=%q want=%q err=%v", data, want, err)
	}
}

func assertLandingCommit(t *testing.T, m *Manager, root string, bee Bee) {
	t.Helper()
	if !bee.Merged || bee.LandedCommit == "" || bee.LandedPatchPath == "" {
		t.Fatalf("落地失败: %+v", bee)
	}
	if got := gitTestRun(t, root, "rev-parse", "HEAD"); got != bee.LandedCommit {
		t.Fatalf("HEAD=%s want=%s", got, bee.LandedCommit)
	}
}

func TestManager_CommitLanding_BaseIsHead(t *testing.T) {
	t.Parallel()
	m, _, root := newCommitLandingManager(t)
	head := gitTestRun(t, root, "rev-parse", "HEAD")
	writePipelineFile(t, root, "lines.txt", "user dirty\n")
	writePipelineFile(t, root, "user.txt", "untracked\n")
	bee := startCommitLandingBee(t, m, root, "lead-base", 0)
	if bee.BaseCommit != head {
		t.Fatalf("基线=%s want=%s", bee.BaseCommit, head)
	}
	assertLandingFile(t, bee.WorktreePath, landingBase)
	if _, err := os.Stat(filepath.Join(bee.WorktreePath, "user.txt")); !os.IsNotExist(err) {
		t.Fatalf("用户未提交文件进入 bee 副本: %v", err)
	}
}

func TestManager_CommitLanding_HeadMoved(t *testing.T) {
	t.Parallel()
	m, _, root := newCommitLandingManager(t)
	bee := startCommitLandingBee(t, m, root, "lead-cas", 0)
	old := gitTestRun(t, root, "rev-parse", "HEAD")
	tree := gitTestRun(t, root, "rev-parse", "HEAD^{tree}")
	other, err := m.opts.Git.CommitTree(context.Background(), root, tree, old, "外部提交")
	if err != nil {
		t.Fatal(err)
	}
	realGit := m.opts.Git.Bin
	scriptDir := t.TempDir()
	flag := filepath.Join(scriptDir, "once")
	if err := os.WriteFile(flag, nil, 0600); err != nil {
		t.Fatal(err)
	}
	// 非 Windows 下使用轻量 sh 替身：在 -race 模式下重复启动整个测试二进制开销过高。
	wrapper := writeGitWrapper(t, scriptDir, realGit, other, flag)
	m.opts.Git = git.NewRunner(wrapper, 4)
	beeText := strings.Replace(landingBase, "one\n", "bee\n", 1)
	writePipelineFile(t, bee.WorktreePath, "lines.txt", beeText)
	if landCommitBee(m, root, "lead-cas", &bee) || bee.MergeWaitSince == nil {
		t.Fatalf("CAS 失败应等待: %+v", bee)
	}
	if got := gitTestRun(t, root, "rev-parse", "HEAD"); got != other {
		t.Fatalf("HEAD=%s want=%s", got, other)
	}
	assertLandingFile(t, root, landingBase)
	if got := gitTestRun(t, root, "status", "--porcelain"); got != "" {
		t.Fatalf("CAS 失败污染 index: %s", got)
	}
	if !landCommitBee(m, root, "lead-cas", &bee) {
		t.Fatal("重试仍等待")
	}
	assertLandingCommit(t, m, root, bee)
	assertLandingFile(t, root, beeText)
}

func TestLandingIndexSyncFailureAfterCommitIsNotMergeError(t *testing.T) {
	t.Parallel()
	m, _, root := newCommitLandingManager(t)
	const lead = "lead-index-sync"
	bee := startCommitLandingBee(t, m, root, lead, 0)
	old := gitTestRun(t, root, "rev-parse", "HEAD")
	dir := t.TempDir()
	flag := filepath.Join(dir, "once")
	if err := os.WriteFile(flag, nil, 0600); err != nil {
		t.Fatal(err)
	}
	wrapper := writeGitWrapper(t, dir, m.opts.Git.Bin, "fail-reset", flag)
	m.opts.Git = git.NewRunner(wrapper, 4)
	writePipelineFile(t, bee.WorktreePath, "lines.txt", strings.Replace(landingBase, "one\n", "bee\n", 1))
	bee.MergeError = "旧错误"
	if !landCommitBee(m, root, lead, &bee) {
		t.Fatal("落地不应等待")
	}
	if _, err := os.Stat(flag); !os.IsNotExist(err) {
		t.Fatalf("未触发索引同步失败: %v", err)
	}
	assertLandingCommit(t, m, root, bee)
	if bee.LandedCommit == old || bee.MergeError != "" {
		t.Fatalf("落地状态错误: %+v", bee)
	}
}

func TestManager_CommitLanding_SerialAcrossManagers(t *testing.T) {
	t.Parallel()
	m, _, root := newCommitLandingManager(t)
	second := NewManager(Options{Git: m.opts.Git, Driver: newFakeDriver(), WorktreeDir: filepath.Join(t.TempDir(), "worktrees")})
	second.SetSettingsFunc(func() Settings { return Settings{AutoMerge: true} })
	a := startCommitLandingBee(t, m, root, "lead-a", 0)
	b := startCommitLandingBee(t, second, root, "lead-b", 0)
	before := gitTestRun(t, root, "rev-parse", "HEAD")
	writePipelineFile(t, a.WorktreePath, "lines.txt", strings.Replace(landingBase, "one\n", "bee one\n", 1))
	writePipelineFile(t, b.WorktreePath, "lines.txt", strings.Replace(landingBase, "nine\n", "bee nine\n", 1))
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); landCommitBee(m, root, "lead-a", &a) }()
	go func() { defer wg.Done(); landCommitBee(second, root, "lead-b", &b) }()
	wg.Wait()
	if !a.Merged || !b.Merged {
		t.Fatalf("落地失败: a=%+v b=%+v", a, b)
	}
	if got := gitTestRun(t, root, "rev-list", "--count", before+"..HEAD"); got != "2" {
		t.Fatalf("提交数=%s", got)
	}
	if got := gitTestRun(t, root, "status", "--porcelain"); got != "" {
		t.Fatalf("工作区不干净: %s", got)
	}
}

func TestManager_CommitLanding_ConflictMarkersAndTimeout(t *testing.T) {
	t.Parallel()
	m, _, root := newCommitLandingManager(t)
	now := time.Now()
	m.opts.Now = func() time.Time { return now }
	m.opts.SettleTimeout = time.Minute
	bee := startCommitLandingBee(t, m, root, "lead-marker", 0)
	before := gitTestRun(t, root, "rev-parse", "HEAD")
	markers := strings.Replace(landingBase, "one\n", "<<<<<<< user\na\n=======\nb\n>>>>>>> other\n", 1)
	writePipelineFile(t, root, "lines.txt", markers)
	writePipelineFile(t, bee.WorktreePath, "lines.txt", strings.Replace(landingBase, "nine\n", "bee\n", 1))
	if landCommitBee(m, root, "lead-marker", &bee) {
		t.Fatal("冲突标记应等待")
	}
	assertLandingFile(t, root, markers)
	now = now.Add(2 * time.Minute)
	if !landCommitBee(m, root, "lead-marker", &bee) || bee.Merged || bee.MergeWaitSince != nil {
		t.Fatalf("超时未结束: %+v", bee)
	}
	if got := gitTestRun(t, root, "rev-parse", "HEAD"); got != before {
		t.Fatal("超时移动 HEAD")
	}
	assertLandingFile(t, root, markers)
}

func initLeadForCommitLanding(t *testing.T, m *Manager, root, lead string) {
	t.Helper()
	m.mu.Lock()
	if m.leads[lead] == nil {
		m.leads[lead] = &leadState{leadThreadID: lead, leadWorkDir: root, enabled: true}
	}
	m.mu.Unlock()
	m.BeginLeadRequest(lead)
}

func TestManager_CommitLanding_FoldSameRequest(t *testing.T) {
	t.Parallel()
	m, _, root := newCommitLandingManager(t)
	const lead = "lead-fold-same-1234"
	before := gitTestRun(t, root, "rev-parse", "HEAD")
	initLeadForCommitLanding(t, m, root, lead)
	reqID := m.requestID(lead)
	if reqID == "" {
		t.Fatal("应生成请求 ID")
	}

	a := startCommitLandingBee(t, m, root, lead, 0)
	b := startCommitLandingBee(t, m, root, lead, 1)
	writePipelineFile(t, a.WorktreePath, "lines.txt", strings.Replace(landingBase, "one\n", "bee one\n", 1))
	writePipelineFile(t, b.WorktreePath, "lines.txt", strings.Replace(landingBase, "nine\n", "bee nine\n", 1))

	if !landCommitBee(m, root, lead, &a) {
		t.Fatal("首个 bee 不应等待")
	}
	firstSHA := a.LandedCommit
	if firstSHA == "" {
		t.Fatal("首个 bee 未记录 LandedCommit")
	}

	if !landCommitBee(m, root, lead, &b) {
		t.Fatal("第二个 bee 不应等待")
	}
	head := gitTestRun(t, root, "rev-parse", "HEAD")
	if head == firstSHA {
		t.Fatal("折叠后应生成新提交哈希")
	}
	if parent := gitTestRun(t, root, "rev-parse", "HEAD^"); parent != before {
		t.Fatalf("HEAD^=%s want=%s", parent, before)
	}
	if count := gitTestRun(t, root, "rev-list", "--count", before+"..HEAD"); count != "1" {
		t.Fatalf("提交数=%s want=1", count)
	}
	content := gitTestRun(t, root, "show", "HEAD:lines.txt")
	if !strings.Contains(content, "bee one") || !strings.Contains(content, "bee nine") {
		t.Fatalf("折叠提交未包含两份改动: %s", content)
	}
	msg := gitTestRun(t, root, "show", "-s", "--format=%B", head)
	if !strings.Contains(msg, "- Bee-0: 修改文本") || !strings.Contains(msg, "- Bee-1: 修改文本") {
		t.Fatalf("提交说明缺少 bee 列表: %q", msg)
	}
	if !hasRequestTrailer(msg, reqID) {
		t.Fatalf("提交说明缺少请求 trailer %q: %q", requestTrailer(reqID), msg)
	}
	bees := m.State(lead).Bees
	if len(bees) != 2 || bees[0].LandedCommit != head || bees[1].LandedCommit != head {
		t.Fatalf("两个 bee 的 LandedCommit 均应等于 HEAD(%s): %+v", head, bees)
	}
	foldRef := fmt.Sprintf("refs/mcode/swarm-fold/%s/%d", leadPrefixID(lead), b.Index)
	if got := gitTestRun(t, root, "rev-parse", foldRef); got != firstSHA {
		t.Fatalf("追溯引用 %s=%s want=%s", foldRef, got, firstSHA)
	}
}

func TestManager_CommitLanding_FoldConcurrentBees(t *testing.T) {
	t.Parallel()
	m, _, root := newCommitLandingManager(t)
	const lead = "lead-concurrent"
	before := gitTestRun(t, root, "rev-parse", "HEAD")
	initLeadForCommitLanding(t, m, root, lead)

	a := startCommitLandingBee(t, m, root, lead, 0)
	b := startCommitLandingBee(t, m, root, lead, 1)
	writePipelineFile(t, a.WorktreePath, "lines.txt", strings.Replace(landingBase, "one\n", "bee one\n", 1))
	writePipelineFile(t, b.WorktreePath, "lines.txt", strings.Replace(landingBase, "nine\n", "bee nine\n", 1))

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); landCommitBee(m, root, lead, &a) }()
	go func() { defer wg.Done(); landCommitBee(m, root, lead, &b) }()
	wg.Wait()

	if !a.Merged || !b.Merged {
		t.Fatalf("并发落地失败: a=%+v b=%+v", a, b)
	}
	if count := gitTestRun(t, root, "rev-list", "--count", before+"..HEAD"); count != "1" {
		t.Fatalf("并发折叠后提交数=%s want=1", count)
	}
	content := gitTestRun(t, root, "show", "HEAD:lines.txt")
	if !strings.Contains(content, "bee one") || !strings.Contains(content, "bee nine") {
		t.Fatalf("并发折叠缺少改动: %s", content)
	}
	if st := gitTestRun(t, root, "status", "--porcelain"); st != "" {
		t.Fatalf("工作区不干净: %s", st)
	}
}
