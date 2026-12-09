package remote

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"mcode/internal/config"
	"mcode/internal/git"
	"mcode/internal/harness"
	"mcode/internal/remote/wire"
	"mcode/internal/store"
	"mcode/internal/testenv"
)

func runAutoGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Tester",
		"GIT_AUTHOR_EMAIL=tester@example.com",
		"GIT_COMMITTER_NAME=Tester",
		"GIT_COMMITTER_EMAIL=tester@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func newAutoCommitEnv(t *testing.T, h harness.Harness, withInitialCommit bool) (*MemoryBackend, string) {
	t.Helper()
	testenv.TempHome(t)
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not found")
	}

	root := t.TempDir()
	repoDir := filepath.Join(root, "repo")
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatalf("mkdir repo: %v", err)
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatalf("mkdir data: %v", err)
	}
	runAutoGit(t, repoDir, "init", "-q")
	runAutoGit(t, repoDir, "config", "user.name", "Tester")
	runAutoGit(t, repoDir, "config", "user.email", "tester@example.com")
	if withInitialCommit {
		writeRepoFile(t, repoDir, "a.txt", "line 1: base\nline 2: base\nline 3: base\n")
		writeRepoFile(t, repoDir, "user.txt", "user base\n")
		runAutoGit(t, repoDir, "add", ".")
		runAutoGit(t, repoDir, "commit", "-q", "-m", "initial")
	}

	hub := NewStreamHub(StreamHubOptions{Interval: time.Hour})
	t.Cleanup(hub.Close)
	st, err := store.OpenTestPath(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatalf("store.OpenTestPath: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	b := NewMemoryBackend(hub)
	t.Cleanup(b.Close)
	if err := b.AttachStore(context.Background(), st); err != nil {
		t.Fatalf("AttachStore: %v", err)
	}
	b.SetDataDir(dataDir)
	b.SetGitRunner(git.NewRunner("", 4))
	b.SetHarness(h, repoDir, harness.ModeAgent)
	b.SetGeneralSettingsFunc(func() config.Config {
		return config.Defaults()
	})
	b.SetAutoCommit(true, nil)
	b.AddProject(wire.ProjectSummary{ID: "p1", Name: "Proj", Path: repoDir})
	return b, repoDir
}

func commitCount(t *testing.T, dir string) int {
	t.Helper()
	out := runAutoGit(t, dir, "rev-list", "--count", "HEAD")
	n, err := strconv.Atoi(out)
	if err != nil {
		t.Fatalf("parse rev-list count %q: %v", out, err)
	}
	return n
}

func findAutoCommitMessages(msgs []wire.ThreadMessage) []wire.ThreadMessage {
	var out []wire.ThreadMessage
	for _, m := range msgs {
		if m.Kind != nil && (*m.Kind == autoCommitMessageKind || *m.Kind == autoCommitUndoneMessageKind) {
			out = append(out, m)
		}
	}
	return out
}

func TestAutoCommit_TurnCommitFoldAndExternalReset(t *testing.T) {
	ctx := context.Background()
	step := 0
	h := &customRunHarness{runFn: func(ctx context.Context, turn harness.Turn, emit func(harness.Event)) error {
		step++
		switch step {
		case 1:
			writeRepoFile(t, turn.WorkDir, "a.txt", "line 1: user-unstaged\nline 2: base\nline 3: agent-1\n")
		case 2:
			writeRepoFile(t, turn.WorkDir, "a.txt", "line 1: user-unstaged\nline 2: base\nline 3: agent-2\n")
		case 3:
			writeRepoFile(t, turn.WorkDir, "a.txt", "line 1: user-unstaged\nline 2: base\nline 3: agent-3\n")
		}
		emit(harness.Event{Type: harness.EventText, Text: "done"})
		return nil
	}}

	b, repoDir := newAutoCommitEnv(t, h, true)
	baseHead := runAutoGit(t, repoDir, "rev-parse", "HEAD")

	// 用户预先修改 a.txt 第 1 行（未提交）以及 user.txt（已暂存）。
	writeRepoFile(t, repoDir, "user.txt", "user staged\n")
	runAutoGit(t, repoDir, "add", "user.txt")
	writeRepoFile(t, repoDir, "a.txt", "line 1: user-unstaged\nline 2: base\nline 3: base\n")

	created, err := b.CreateThread(ctx, wire.ThreadCreateParams{ProjectID: "p1"})
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	tid := created.ThreadID

	// 第 1 轮：自动生成第 1 个活提交。
	if _, err := b.SendMessage(ctx, wire.SendMessageParams{ThreadID: tid, Text: "实现第 1 步"}); err != nil {
		t.Fatalf("SendMessage 1: %v", err)
	}
	waitThreadIdle(t, b, ctx, tid)

	if got := commitCount(t, repoDir); got != 2 {
		t.Fatalf("第 1 轮后提交数 = %d, want 2", got)
	}
	head1 := runAutoGit(t, repoDir, "rev-parse", "HEAD")
	if got := runAutoGit(t, repoDir, "cat-file", "-p", head1+":a.txt"); got != "line 1: base\nline 2: base\nline 3: agent-1" {
		t.Fatalf("第 1 轮提交内容混入了用户未提交第 1 行:\n%s", got)
	}
	if got := readRepoFile(t, repoDir, "a.txt"); got != "line 1: user-unstaged\nline 2: base\nline 3: agent-1\n" {
		t.Fatalf("第 1 轮后工作区内容被改写:\n%s", got)
	}
	if cached := runAutoGit(t, repoDir, "diff", "--cached", "user.txt"); !strings.Contains(cached, "user staged") {
		t.Fatalf("user.txt 暂存区丢失: %s", cached)
	}

	// 第 2 轮：自动折叠进 baseHead，总提交数仍为 2，且旧消息不再可撤销。
	if _, err := b.SendMessage(ctx, wire.SendMessageParams{ThreadID: tid, Text: "完善第 2 步"}); err != nil {
		t.Fatalf("SendMessage 2: %v", err)
	}
	waitThreadIdle(t, b, ctx, tid)

	if got := commitCount(t, repoDir); got != 2 {
		t.Fatalf("第 2 轮折叠后提交数 = %d, want 2", got)
	}
	head2 := runAutoGit(t, repoDir, "rev-parse", "HEAD")
	if head2 == head1 {
		t.Fatal("折叠后 HEAD 应更新为新哈希")
	}
	if parent := runAutoGit(t, repoDir, "rev-parse", head2+"^"); parent != baseHead {
		t.Fatalf("折叠提交父节点 = %s, want %s", parent, baseHead)
	}
	hist, _ := b.ThreadHistory(ctx, wire.HistoryParams{ThreadID: tid})
	acMsgs := findAutoCommitMessages(hist.Messages)
	if len(acMsgs) != 1 || *acMsgs[0].Kind != autoCommitMessageKind {
		t.Fatalf("折叠后应只保留 1 条 auto_commit 消息，实得 %+v", acMsgs)
	}

	// 外部手动新建提交后，第 3 轮开启新提交（不改写外部提交）。
	writeRepoFile(t, repoDir, "ext.txt", "external\n")
	runAutoGit(t, repoDir, "add", "ext.txt")
	runAutoGit(t, repoDir, "commit", "-q", "-m", "manual external")
	extHead := runAutoGit(t, repoDir, "rev-parse", "HEAD")

	if _, err := b.SendMessage(ctx, wire.SendMessageParams{ThreadID: tid, Text: "第 3 步"}); err != nil {
		t.Fatalf("SendMessage 3: %v", err)
	}
	waitThreadIdle(t, b, ctx, tid)

	if got := commitCount(t, repoDir); got != 4 {
		t.Fatalf("外部提交后第 3 轮提交数 = %d, want 4", got)
	}
	head3 := runAutoGit(t, repoDir, "rev-parse", "HEAD")
	if parent := runAutoGit(t, repoDir, "rev-parse", head3+"^"); parent != extHead {
		t.Fatalf("第 3 轮不应折叠外部提交：parent=%s want=%s", parent, extHead)
	}
}

func TestAutoCommit_DescribeUpgradeAndUndo(t *testing.T) {
	ctx := context.Background()
	h := &customRunHarness{runFn: func(ctx context.Context, turn harness.Turn, emit func(harness.Event)) error {
		writeRepoFile(t, turn.WorkDir, "a.txt", "line 1: base\nline 2: upgraded\nline 3: base\n")
		emit(harness.Event{Type: harness.EventText, Text: "updated"})
		return nil
	}}
	b, repoDir := newAutoCommitEnv(t, h, true)

	descDone := make(chan struct{})
	b.SetAutoCommit(true, func(_ context.Context, diff string) (string, error) {
		defer close(descDone)
		if !strings.Contains(diff, "+line 2: upgraded") {
			t.Errorf("Describe diff 缺少改动: %s", diff)
		}
		return "feat(core): AI 升级提交说明", nil
	})

	writeRepoFile(t, repoDir, "user.txt", "keep staged\n")
	runAutoGit(t, repoDir, "add", "user.txt")

	created, err := b.CreateThread(ctx, wire.ThreadCreateParams{ProjectID: "p1"})
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	tid := created.ThreadID
	if _, err := b.SendMessage(ctx, wire.SendMessageParams{ThreadID: tid, Text: "改第二行"}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	waitThreadIdle(t, b, ctx, tid)

	select {
	case <-descDone:
	case <-time.After(5 * time.Second):
		t.Fatal("等待异步 Describe 超时")
	}

	deadline := time.Now().Add(5 * time.Second)
	var commitMsg wire.ThreadMessage
	for time.Now().Before(deadline) {
		headMsg := runAutoGit(t, repoDir, "log", "-1", "--format=%s")
		hist, _ := b.ThreadHistory(ctx, wire.HistoryParams{ThreadID: tid})
		msgs := findAutoCommitMessages(hist.Messages)
		if headMsg == "feat(core): AI 升级提交说明" && len(msgs) == 1 && strings.Contains(msgs[0].Text, "AI 升级提交说明") {
			commitMsg = msgs[0]
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if commitMsg.ID == "" {
		t.Fatalf("异步提交说明未完成更新，HEAD=%q", runAutoGit(t, repoDir, "log", "-1", "--format=%B"))
	}

	// 若被其他分支包含，拒绝撤销。
	runAutoGit(t, repoDir, "branch", "pinned-branch")
	if err := b.UndoAutoCommit(ctx, tid, commitMsg.ID); err == nil {
		t.Fatal("提交被其他分支引用时应拒绝撤销")
	}
	runAutoGit(t, repoDir, "branch", "-D", "pinned-branch")

	// 一键撤销成功：HEAD 回退、工作区保留改动、user.txt 暂存不丢。
	if err := b.UndoAutoCommit(ctx, tid, commitMsg.ID); err != nil {
		t.Fatalf("UndoAutoCommit: %v", err)
	}
	if got := commitCount(t, repoDir); got != 1 {
		t.Fatalf("撤销后提交数 = %d, want 1", got)
	}
	if got := readRepoFile(t, repoDir, "a.txt"); !strings.Contains(got, "line 2: upgraded") {
		t.Fatalf("撤销后改动应留在工作区:\n%s", got)
	}
	if cached := runAutoGit(t, repoDir, "diff", "--cached", "user.txt"); !strings.Contains(cached, "keep staged") {
		t.Fatalf("撤销后 user.txt 暂存区丢失: %s", cached)
	}
	hist, _ := b.ThreadHistory(ctx, wire.HistoryParams{ThreadID: tid})
	msgs := findAutoCommitMessages(hist.Messages)
	if len(msgs) != 1 || *msgs[0].Kind != autoCommitUndoneMessageKind {
		t.Fatalf("撤销后消息状态不对: %+v", msgs)
	}
}

func TestAutoCommit_SkipsAndEmptyRepo(t *testing.T) {
	ctx := context.Background()

	// 1. 开关关闭、Plan、编排开启、代理自提交、冲突标记均跳过自动提交。
	mode := "none"
	h := &customRunHarness{runFn: func(ctx context.Context, turn harness.Turn, emit func(harness.Event)) error {
		switch mode {
		case "self-commit":
			writeRepoFile(t, turn.WorkDir, "self.txt", "self\n")
			runAutoGit(t, turn.WorkDir, "add", "self.txt")
			runAutoGit(t, turn.WorkDir, "commit", "-q", "-m", "agent commit")
		case "conflict-marker":
			writeRepoFile(t, turn.WorkDir, "a.txt", "<<<<<<< HEAD\na\n=======\nb\n>>>>>>> x\n")
		default:
			writeRepoFile(t, turn.WorkDir, "edit.txt", mode+"\n")
		}
		emit(harness.Event{Type: harness.EventText, Text: "ok"})
		return nil
	}}

	b, repoDir := newAutoCommitEnv(t, h, true)
	var autoEnabled atomicBool
	autoEnabled.set(false)
	b.SetGeneralSettingsFunc(func() config.Config {
		cfg := config.Defaults()
		v := autoEnabled.get()
		cfg.SourceControl.AutoCommit = &v
		return cfg
	})
	created, _ := b.CreateThread(ctx, wire.ThreadCreateParams{ProjectID: "p1"})
	tid := created.ThreadID

	mode = "disabled"
	_, _ = b.SendMessage(ctx, wire.SendMessageParams{ThreadID: tid, Text: "disabled"})
	waitThreadIdle(t, b, ctx, tid)
	if commitCount(t, repoDir) != 1 {
		t.Fatalf("开关关闭不应提交")
	}
	_ = os.Remove(filepath.Join(repoDir, "edit.txt"))

	autoEnabled.set(true)
	mode = "plan"
	_, _ = b.SendMessage(ctx, wire.SendMessageParams{ThreadID: tid, Text: "plan", Options: &wire.ComposerOptions{InteractionMode: optionalString("plan")}})
	waitThreadIdle(t, b, ctx, tid)
	if commitCount(t, repoDir) != 1 {
		t.Fatalf("Plan 模式不应提交")
	}
	_ = os.Remove(filepath.Join(repoDir, "edit.txt"))
	// 切回 build 模式继续后续测试。
	_, _ = b.SendMessage(ctx, wire.SendMessageParams{ThreadID: tid, Text: "/plan"})

	swarmOn := false
	b.SetSwarm(true, func(string) bool { return swarmOn })
	swarmOn = true
	mode = "swarm"
	_, _ = b.SendMessage(ctx, wire.SendMessageParams{ThreadID: tid, Text: "swarm"})
	waitThreadIdle(t, b, ctx, tid)
	if commitCount(t, repoDir) != 1 {
		t.Fatalf("开启编排不应走单代理提交")
	}
	_ = os.Remove(filepath.Join(repoDir, "edit.txt"))
	swarmOn = false

	mode = "self-commit"
	_, _ = b.SendMessage(ctx, wire.SendMessageParams{ThreadID: tid, Text: "self"})
	waitThreadIdle(t, b, ctx, tid)
	if got := commitCount(t, repoDir); got != 2 {
		t.Fatalf("代理自提交后提交数 = %d, want 2", got)
	}
	if msg := runAutoGit(t, repoDir, "log", "-1", "--format=%s"); msg != "agent commit" {
		t.Fatalf("不应改写代理自己的提交: %q", msg)
	}

	mode = "conflict-marker"
	_, _ = b.SendMessage(ctx, wire.SendMessageParams{ThreadID: tid, Text: "markers"})
	waitThreadIdle(t, b, ctx, tid)
	if got := commitCount(t, repoDir); got != 2 {
		t.Fatalf("存在冲突标记应跳过自动提交，提交数=%d", got)
	}

	// 1b. 处于 rebase 中（OpState 非空）应跳过自动提交。
	gitDirPath := runAutoGit(t, repoDir, "rev-parse", "--git-dir")
	if !filepath.IsAbs(gitDirPath) {
		gitDirPath = filepath.Join(repoDir, gitDirPath)
	}
	rebaseDir := filepath.Join(gitDirPath, "rebase-merge")
	if err := os.MkdirAll(rebaseDir, 0o755); err != nil {
		t.Fatalf("mkdir rebase-merge: %v", err)
	}
	mode = "during-rebase"
	_, _ = b.SendMessage(ctx, wire.SendMessageParams{ThreadID: tid, Text: "rebase"})
	waitThreadIdle(t, b, ctx, tid)
	_ = os.RemoveAll(rebaseDir)
	_ = os.Remove(filepath.Join(repoDir, "edit.txt"))
	if got := commitCount(t, repoDir); got != 2 {
		t.Fatalf("rebase 期间不应自动提交，提交数=%d", got)
	}

	// 1c. 回合被中断应跳过自动提交。
	intEntered := make(chan struct{})
	intDone := make(chan struct{})
	bInt, intDir := newAutoCommitEnv(t, &customRunHarness{runFn: func(runCtx context.Context, turn harness.Turn, emit func(harness.Event)) error {
		writeRepoFile(t, turn.WorkDir, "a.txt", "line 1: interrupted\n")
		close(intEntered)
		<-runCtx.Done()
		close(intDone)
		return runCtx.Err()
	}}, true)
	cInt, _ := bInt.CreateThread(ctx, wire.ThreadCreateParams{ProjectID: "p1"})
	_, _ = bInt.SendMessage(ctx, wire.SendMessageParams{ThreadID: cInt.ThreadID, Text: "interrupt"})
	<-intEntered
	_, _ = bInt.InterruptCurrent(ctx, cInt.ThreadID)
	<-intDone
	waitThreadIdle(t, bInt, ctx, cInt.ThreadID)
	if got := commitCount(t, intDir); got != 1 {
		t.Fatalf("中断回合不应自动提交，提交数=%d", got)
	}

	// 2. 空仓库无 HEAD 首次修改走 CommitPaths 创建首个提交。
	emptyH := &customRunHarness{runFn: func(ctx context.Context, turn harness.Turn, emit func(harness.Event)) error {
		writeRepoFile(t, turn.WorkDir, "first.txt", "hello empty repo\n")
		emit(harness.Event{Type: harness.EventText, Text: "ok"})
		return nil
	}}
	bEmpty, emptyDir := newAutoCommitEnv(t, emptyH, false)
	c2, _ := bEmpty.CreateThread(ctx, wire.ThreadCreateParams{ProjectID: "p1"})
	_, _ = bEmpty.SendMessage(ctx, wire.SendMessageParams{ThreadID: c2.ThreadID, Text: "初始化文件"})
	waitThreadIdle(t, bEmpty, ctx, c2.ThreadID)
	if got := commitCount(t, emptyDir); got != 1 {
		t.Fatalf("空仓库首次提交数 = %d, want 1", got)
	}
}

func TestAutoCommit_ConcurrentUpgradeWorktreeAndCleanup(t *testing.T) {
	ctx := context.Background()
	aEntered := make(chan struct{})
	aRelease := make(chan struct{})
	var aReleaseOnce sync.Once
	releaseA := func() { aReleaseOnce.Do(func() { close(aRelease) }) }
	t.Cleanup(releaseA)

	var mu sync.Mutex
	workDirs := make(map[string]string)

	h := &customRunHarness{runFn: func(ctx context.Context, turn harness.Turn, emit func(harness.Event)) error {
		mu.Lock()
		workDirs[turn.ThreadID] = turn.WorkDir
		mu.Unlock()
		switch {
		case strings.Contains(turn.Prompt, "THREAD_A"):
			close(aEntered)
			<-aRelease
			writeRepoFile(t, turn.WorkDir, "file_a.txt", "from A\n")
		case strings.Contains(turn.Prompt, "THREAD_B"):
			writeRepoFile(t, turn.WorkDir, "file_b.txt", "from B\n")
		case strings.Contains(turn.Prompt, "THREAD_C"):
			writeRepoFile(t, turn.WorkDir, "a.txt", "line 1: C-conflict\nline 2: base\nline 3: base\n")
		}
		emit(harness.Event{Type: harness.EventText, Text: "done"})
		return nil
	}}

	b, repoDir := newAutoCommitEnv(t, h, true)
	tA, _ := b.CreateThread(ctx, wire.ThreadCreateParams{ProjectID: "p1"})
	tB, _ := b.CreateThread(ctx, wire.ThreadCreateParams{ProjectID: "p1"})

	// 主工作区放一份用户未提交改动：并发建 worktree 时绝不可搬走它。
	writeRepoFile(t, repoDir, "user.txt", "keep in main\n")

	if _, err := b.SendMessage(ctx, wire.SendMessageParams{ThreadID: tA.ThreadID, Text: "THREAD_A"}); err != nil {
		t.Fatalf("SendMessage A: %v", err)
	}
	<-aEntered

	// A 仍在主仓库运行时启动 B：B 必须自动切入独立 worktree 并三方合回主分支。
	if _, err := b.SendMessage(ctx, wire.SendMessageParams{ThreadID: tB.ThreadID, Text: "THREAD_B"}); err != nil {
		t.Fatalf("SendMessage B: %v", err)
	}
	waitThreadIdle(t, b, ctx, tB.ThreadID)

	mu.Lock()
	wtB := workDirs[tB.ThreadID]
	mu.Unlock()
	if wtB == "" || samePath(wtB, repoDir) {
		t.Fatalf("并发会话 B 应升级到独立 worktree，实得 workDir=%q", wtB)
	}
	// 主工作区的未提交 user.txt 必须保留，B 的 file_b.txt 已自动合回主分支！
	if got := readRepoFile(t, repoDir, "user.txt"); got != "keep in main\n" {
		t.Fatalf("主工作区未提交文件被搬走或改写: %q", got)
	}
	if got := readRepoFile(t, repoDir, "file_b.txt"); got != "from B\n" {
		t.Fatalf("B 的改动未合回主分支: %q", got)
	}

	// 放行 A，A 也完成后，B 的临时 worktree 应被自动清理且切回主工作区。
	releaseA()
	waitThreadIdle(t, b, ctx, tA.ThreadID)

	deadline := time.Now().Add(5 * time.Second)
	cleaned := false
	for time.Now().Before(deadline) {
		wd, _ := b.ThreadWorkDir(tB.ThreadID)
		if samePath(wd, repoDir) {
			if _, statErr := os.Stat(wtB); os.IsNotExist(statErr) {
				cleaned = true
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !cleaned {
		wd, _ := b.ThreadWorkDir(tB.ThreadID)
		t.Fatalf("并发结束后 B 的临时 worktree 未自动清理并切回主工作区: workDir=%q wtB=%q", wd, wtB)
	}

	// 冲突保护验证：A2 阻塞期间让 C 在旧 HEAD 切出并发 worktree，再推进主分支冲突修改并释放 C。
	a2Entered := make(chan struct{})
	a2Release := make(chan struct{})
	var a2ReleaseOnce sync.Once
	releaseA2 := func() { a2ReleaseOnce.Do(func() { close(a2Release) }) }
	t.Cleanup(releaseA2)

	cEntered := make(chan struct{})
	cRelease := make(chan struct{})
	var cReleaseOnce sync.Once
	releaseC := func() { cReleaseOnce.Do(func() { close(cRelease) }) }
	t.Cleanup(releaseC)

	h.runFn = func(ctx context.Context, turn harness.Turn, emit func(harness.Event)) error {
		mu.Lock()
		workDirs[turn.ThreadID] = turn.WorkDir
		mu.Unlock()
		if strings.Contains(turn.Prompt, "THREAD_A2") {
			close(a2Entered)
			<-a2Release
		} else if strings.Contains(turn.Prompt, "THREAD_C") {
			close(cEntered)
			<-cRelease
			writeRepoFile(t, turn.WorkDir, "a.txt", "line 1: C-conflict\nline 2: base\nline 3: base\n")
		}
		emit(harness.Event{Type: harness.EventText, Text: "done"})
		return nil
	}
	tC, _ := b.CreateThread(ctx, wire.ThreadCreateParams{ProjectID: "p1"})
	_, _ = b.SendMessage(ctx, wire.SendMessageParams{ThreadID: tA.ThreadID, Text: "THREAD_A2"})
	<-a2Entered

	_, _ = b.SendMessage(ctx, wire.SendMessageParams{ThreadID: tC.ThreadID, Text: "THREAD_C"})
	<-cEntered

	// C 已基于旧 HEAD 建好 worktree 后，主分支提交冲突修改到 a.txt 第 1 行。
	writeRepoFile(t, repoDir, "a.txt", "line 1: main-conflict\nline 2: base\nline 3: base\n")
	runAutoGit(t, repoDir, "add", "a.txt")
	runAutoGit(t, repoDir, "commit", "-q", "-m", "main conflict")

	releaseC()
	waitThreadIdle(t, b, ctx, tC.ThreadID)
	releaseA2()
	waitThreadIdle(t, b, ctx, tA.ThreadID)

	// 冲突未合回主分支，C 的 worktree 与分支必须保留，并有冲突提示。
	wdC, _ := b.ThreadWorkDir(tC.ThreadID)
	if samePath(wdC, repoDir) {
		t.Fatalf("存在冲突未合回的 worktree 不得被清理: workDir=%q", wdC)
	}
	if _, err := os.Stat(wdC); err != nil {
		t.Fatalf("冲突 worktree 目录应保留: %v", err)
	}
	if got := readRepoFile(t, repoDir, "a.txt"); !strings.Contains(got, "line 1: main-conflict") {
		t.Fatalf("主分支不应被冲突改动覆盖:\n%s", got)
	}
	histC, _ := b.ThreadHistory(ctx, wire.HistoryParams{ThreadID: tC.ThreadID})
	foundConflictNotice := false
	for _, m := range histC.Messages {
		if m.Role == "system" && strings.Contains(m.Text, "冲突") && strings.Contains(m.Text, "a.txt") {
			foundConflictNotice = true
			break
		}
	}
	if !foundConflictNotice {
		t.Fatalf("C 会话历史应包含合回冲突提示，实际消息：%v", histC.Messages)
	}
}

type atomicBool struct {
	mu sync.Mutex
	v  bool
}

func (a *atomicBool) set(v bool) {
	a.mu.Lock()
	a.v = v
	a.mu.Unlock()
}

func (a *atomicBool) get() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.v
}
