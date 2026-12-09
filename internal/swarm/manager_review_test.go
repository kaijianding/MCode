package swarm

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"mcode/internal/kanban"
)

// humanReviewSettings 让管理器按人工审查档运行，替代已删除的 Options.ReviewBeforeMerge。
// 未显式注入的设置字段保持 Settings() 的默认值，与旧测试依赖的口径一致。
func humanReviewSettings(m *Manager) *Manager {
	m.SetSettingsFunc(func() Settings {
		return Settings{
			Enabled:       true,
			AutoDelegate:  true,
			WorkspaceMode: "worktree",
			ReviewMode:    "human",
		}
	})
	return m
}

func pendingReviewBee(t *testing.T) (*Manager, string, Bee) {
	t.Helper()
	runner, dir := initTestRepo(t)
	driver := newFakeDriver()
	m := humanReviewSettings(NewManager(Options{
		Git: runner, Driver: driver, WorktreeDir: t.TempDir(),
		Persister: newFakePersister(),
	}))
	bees, err := m.Dispatch(context.Background(), DispatchRequest{
		LeadThreadID: "lead-review", LeadWorkDir: dir,
		Bees: []BeeSpec{{Name: "Aspen", Task: "新增文件"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bees[0].WorktreePath, "review.txt"), []byte("reviewed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	driver.setSessionState(bees[0].ThreadID, kanban.SessionState{LastAssistantText: "已新增 review.txt"})
	m.Tick(context.Background())
	bee := m.State("lead-review").Bees[0]
	if !bee.PendingMerge {
		t.Fatal("bee 未进入待审查状态")
	}
	return m, dir, bee
}

func TestReviewMerge_UsesPersistedSnapshot(t *testing.T) {
	t.Parallel()
	m, dir, bee := pendingReviewBee(t)
	ctx := context.Background()
	reviewed, err := m.MergeDiff(ctx, "lead-review", bee.ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(reviewed) == 0 {
		t.Fatal("缺少审查补丁")
	}
	// 返回值和 State 快照不能反向修改管理器内的补丁。
	reviewed[0] = '!'
	bee.MergePatch[0] = '?'
	if err := os.WriteFile(filepath.Join(bee.WorktreePath, "review.txt"), []byte("not reviewed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bee.WorktreePath, "extra.txt"), []byte("not reviewed\n"), 0600); err != nil {
		t.Fatal(err)
	}

	restarted := NewManager(m.opts)
	if err := restarted.Restore(ctx); err != nil {
		t.Fatal(err)
	}
	patch, err := restarted.MergeDiff(ctx, "lead-review", bee.ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(patch, []byte("not reviewed")) || patch[0] != 'd' {
		t.Fatalf("审查快照被改变: %s", patch)
	}
	approved, err := restarted.ApproveMerge(ctx, "lead-review", bee.ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	if !approved.Merged || approved.PendingMerge {
		t.Fatalf("批准状态错误: %+v", approved)
	}
	got, err := os.ReadFile(filepath.Join(dir, "review.txt"))
	if err != nil || string(got) != "reviewed\n" {
		t.Fatalf("合入了未审查内容: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "extra.txt")); !os.IsNotExist(err) {
		t.Fatalf("不应合入新增文件: %v", err)
	}
	after, err := restarted.MergeDiff(ctx, "lead-review", bee.ThreadID)
	if err != nil || !bytes.Equal(patch, after) {
		t.Fatalf("批准后的差异不再是审查快照: %v", err)
	}
}

func TestReviewMerge_ApplyFailureRemainsPending(t *testing.T) {
	t.Parallel()
	m, dir, bee := pendingReviewBee(t)
	ctx := context.Background()
	m.mu.Lock()
	m.leads["lead-review"].bees[0].TargetWorkDir = filepath.Join(dir, "missing")
	m.mu.Unlock()
	failed, err := m.ApproveMerge(ctx, "lead-review", bee.ThreadID)
	if err == nil || failed.MergeError == "" || !failed.PendingMerge || failed.Merged {
		t.Fatalf("合并失败应返回错误并保留待审查: %+v, %v", failed, err)
	}
	if err := m.ClearFinished(ctx, "lead-review"); err != nil {
		t.Fatal(err)
	}
	if len(m.State("lead-review").Bees) != 1 {
		t.Fatal("失败的待审查 bee 被清理")
	}
	m.mu.Lock()
	m.leads["lead-review"].bees[0].TargetWorkDir = dir
	m.mu.Unlock()
	approved, err := m.ApproveMerge(ctx, "lead-review", bee.ThreadID)
	if err != nil || !approved.Merged || approved.MergeError != "" {
		t.Fatalf("修复目标后应可重试: %+v, %v", approved, err)
	}
}

func TestReviewMerge_ConcurrentDecisions(t *testing.T) {
	t.Parallel()
	m, _, bee := pendingReviewBee(t)
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, err := m.ApproveMerge(context.Background(), "lead-review", bee.ThreadID)
		results <- err
	}()
	go func() {
		defer wg.Done()
		<-start
		results <- m.DiscardMerge(context.Background(), "lead-review", bee.ThreadID)
	}()
	close(start)
	wg.Wait()
	close(results)
	var accepted, rejected int
	for err := range results {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, ErrNoPendingMerge):
			rejected++
		default:
			t.Fatal(err)
		}
	}
	final := m.State("lead-review").Bees[0]
	if accepted != 1 || rejected != 1 || final.PendingMerge || final.Merged == final.MergeDiscarded {
		t.Fatalf("批准与放弃必须互斥: accepted=%d rejected=%d bee=%+v", accepted, rejected, final)
	}
}

// TestReviewMerge_ReportsOnlyAfterAllDecisions 覆盖待审查期间的汇报语义：整批 bee 都等审查有结论，
// 期间不汇报；最后一个决定做出后的下一个 Tick 一次性汇报全部 bee，之后不再重复投递。
func TestReviewMerge_ReportsOnlyAfterAllDecisions(t *testing.T) {
	t.Parallel()
	m, dir, first := pendingReviewBee(t)
	ctx := context.Background()
	driver := m.opts.Driver.(*fakeDriver)
	// 主会话显式登记为未运行：汇报只在主会话空闲的 tick 投递。
	driver.setSessionState("lead-review", kanban.SessionState{Running: false})
	var reports []string
	m.opts.OnReport = func(_, message string) error {
		reports = append(reports, message)
		return nil
	}
	bees, err := m.Dispatch(ctx, DispatchRequest{
		LeadThreadID: "lead-review", LeadWorkDir: dir,
		Bees: []BeeSpec{{Name: "Birch", Task: "另一项改动"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	second := bees[0]
	if err := os.WriteFile(filepath.Join(second.WorktreePath, "other.txt"), []byte("other\n"), 0600); err != nil {
		t.Fatal(err)
	}
	driver.setSessionState(second.ThreadID, kanban.SessionState{Running: false, LastAssistantText: "已新增 other.txt"})
	// bee 结束后的第一次 Tick：两个 bee 都待审查，不汇报。
	m.Tick(ctx)
	if len(reports) != 0 {
		t.Fatalf("审查决定前不应汇报: %v", reports)
	}
	// 待审查结果必须保留，即使还没有汇报。
	if err := m.ClearFinished(ctx, "lead-review"); err != nil {
		t.Fatal(err)
	}
	if len(m.State("lead-review").Bees) != 2 {
		t.Fatal("审查决定前不应清理待审查结果")
	}
	if _, err := m.ApproveMerge(ctx, "lead-review", first.ThreadID); err != nil {
		t.Fatal(err)
	}
	m.Tick(ctx)
	if len(reports) != 0 {
		t.Fatalf("仍有 bee 待审查时不应汇报: %v", reports)
	}
	if err := m.DiscardMerge(ctx, "lead-review", second.ThreadID); err != nil {
		t.Fatal(err)
	}
	m.Tick(ctx)
	if len(reports) != 1 {
		t.Fatalf("审查决定完成后应一次性汇报: %v", reports)
	}
	for _, name := range []string{first.Name, second.Name} {
		if !bytes.Contains([]byte(reports[0]), []byte(name)) {
			t.Fatalf("汇报缺少 bee 名字 %s: %s", name, reports[0])
		}
	}
	for _, h := range m.State("lead-review").Bees {
		if !h.Reported {
			t.Fatalf("汇报后 bee 应标记为已汇报: %+v", h)
		}
	}
	m.Tick(ctx)
	if len(reports) != 1 {
		t.Fatalf("不应重复汇报: %v", reports)
	}
	restarted := NewManager(m.opts)
	if err := restarted.Restore(ctx); err != nil {
		t.Fatal(err)
	}
	state := restarted.State("lead-review")
	if !state.Bees[0].Merged || !state.Bees[1].MergeDiscarded || state.Bees[1].PendingMerge {
		t.Fatalf("审查决定未保存: %+v", state)
	}
	if err := m.ClearFinished(ctx, "lead-review"); err != nil {
		t.Fatal(err)
	}
	if len(m.State("lead-review").Bees) != 0 {
		t.Fatal("审查决定完成后应允许清理")
	}
}
