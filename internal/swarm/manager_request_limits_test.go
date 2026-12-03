package swarm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// 总时长预算：超时后 DispatchSingleEntry 拒绝派发并返回 ErrRequestTimeout，不启动 bee、不增加轮次。
func TestDispatchSingleEntry_RequestTimeout(t *testing.T) {
	t.Parallel()
	runner, dir := initTestRepo(t)
	ctx := context.Background()
	clock := newTestClock()

	mgr := NewManager(Options{
		Git:            runner,
		Driver:         newFakeDriver(),
		WorktreeDir:    t.TempDir(),
		Now:            clock.Now,
		RequestTimeout: 2 * time.Hour,
	})
	// 配置里的分钟数优先于 Options.RequestTimeout（90 分钟 < 2 小时）。
	mgr.SetSettingsFunc(func() Settings {
		return Settings{Enabled: true, AutoDelegate: true, MaxRounds: 0, RequestTimeoutMinutes: 90}
	})

	leadID := "lead-request-timeout"
	mgr.BeginLeadRequest(leadID)

	clock.Advance(89 * time.Minute)
	bee, _, err := mgr.DispatchSingleEntry(ctx, SingleEntryRequest{
		LeadThreadID: leadID,
		ProjectID:    "proj-1",
		LeadWorkDir:  dir,
		Entry:        Delegation{Task: "first", Prompt: "first"},
	})
	if err != nil || bee.ThreadID == "" {
		t.Fatalf("预算内应派出 bee: bee=%+v err=%v", bee, err)
	}

	clock.Advance(2 * time.Minute)
	bee, _, err = mgr.DispatchSingleEntry(ctx, SingleEntryRequest{
		LeadThreadID: leadID,
		ProjectID:    "proj-1",
		LeadWorkDir:  dir,
		Entry:        Delegation{Task: "second", Prompt: "second"},
	})
	if !errors.Is(err, ErrRequestTimeout) {
		t.Fatalf("超时后应返回 ErrRequestTimeout，实际 err=%v", err)
	}
	if bee.ThreadID != "" {
		t.Fatalf("超时后不应派发 bee，实际 %s", bee.ThreadID)
	}
	if got := mgr.DelegationRounds(leadID); got != 0 {
		t.Fatalf("被拒绝的派发不应消耗轮次，实际 %d 轮", got)
	}
	if got := len(mgr.State(leadID).Bees); got != 1 {
		t.Fatalf("超时后不应新增 bee，实际 %d 个", got)
	}
}

// 总时长预算：Settings.RequestTimeoutMinutes 生效于 Tick 看门狗。
func TestTick_RequestTimeoutFromSettings(t *testing.T) {
	t.Parallel()
	runner, dir := initTestRepo(t)
	ctx := context.Background()
	clock := newTestClock()

	var stopMu sync.Mutex
	var stopped []string
	mgr := NewManager(Options{
		Git:            runner,
		Driver:         newFakeDriver(),
		WorktreeDir:    t.TempDir(),
		Now:            clock.Now,
		RequestTimeout: 3 * time.Hour,
		StopSession: func(ctx context.Context, threadID string) error {
			stopMu.Lock()
			stopped = append(stopped, threadID)
			stopMu.Unlock()
			return nil
		},
	})
	mgr.SetSettingsFunc(func() Settings {
		return Settings{Enabled: true, AutoDelegate: true, RequestTimeoutMinutes: 30}
	})

	leadID := "lead-timeout-from-settings"
	mgr.BeginLeadRequest(leadID)
	bees, err := mgr.Dispatch(ctx, DispatchRequest{
		LeadThreadID: leadID,
		ProjectID:    "proj-1",
		LeadWorkDir:  dir,
		Bees:         []BeeSpec{{Name: "Aspen", Task: "task", Prompt: "prompt"}},
	})
	if err != nil || len(bees) != 1 {
		t.Fatalf("Dispatch 失败: bees=%d err=%v", len(bees), err)
	}

	// 配置的 30 分钟就触发看门狗，不等到 Options 的 3 小时。
	clock.Advance(31 * time.Minute)
	mgr.Tick(ctx)

	h := beeByThread(t, mgr, leadID, bees[0].ThreadID)
	if h.Status != StatusFailed {
		t.Fatalf("超时后 bee 应被标记失败，实际 %s", h.Status)
	}
	if !strings.Contains(h.Summary, "30 分钟") || !strings.Contains(h.Summary, "用户发送新消息后重新计时") {
		t.Fatalf("看门狗摘要应包含上限与新消息重新计时的说明，实际: %s", h.Summary)
	}
	stopMu.Lock()
	stoppedCount := len(stopped)
	stopMu.Unlock()
	if stoppedCount != 1 {
		t.Fatalf("应停止 1 个会话，实际 %d 个", stoppedCount)
	}
}

// RequestLimits 汇总本次请求的轮次、并发、bee 预算与时长上限。
func TestRequestLimitsSnapshot(t *testing.T) {
	t.Parallel()
	clock := newTestClock()
	mgr := NewManager(Options{
		Now:            clock.Now,
		RequestTimeout: 3 * time.Hour,
	})
	mgr.SetSettingsFunc(func() Settings {
		return Settings{Enabled: true, AutoDelegate: true, MaxBees: 6, RequestTimeoutMinutes: 120}
	})

	leadID := "lead-limits"
	mgr.BeginLeadRequest(leadID)
	mgr.NoteDelegationRound(leadID)
	clock.Advance(45 * time.Minute)

	limits := mgr.RequestLimits(leadID, 2)
	if limits.MaxRounds != 2 || limits.RoundsUsed != 1 {
		t.Fatalf("轮次上限不符: %+v", limits)
	}
	if limits.MaxConcurrent != 6 {
		t.Fatalf("并发上限应取 Settings.MaxBees，实际 %d", limits.MaxConcurrent)
	}
	if limits.BeeBudget != DefaultBeeBudget || limits.BeesStarted != 0 {
		t.Fatalf("bee 预算不符: %+v", limits)
	}
	if limits.Timeout != 2*time.Hour || limits.Elapsed != 45*time.Minute {
		t.Fatalf("时长预算不符: timeout=%s elapsed=%s", limits.Timeout, limits.Elapsed)
	}
}

// formatBudgetDuration 输出中文时长文本。
func TestFormatBudgetDuration(t *testing.T) {
	t.Parallel()
	cases := map[time.Duration]string{
		3 * time.Hour:                "3 小时",
		2*time.Hour + 30*time.Minute: "2 小时 30 分钟",
		45 * time.Minute:             "45 分钟",
		90 * time.Minute:             "1 小时 30 分钟",
		30 * time.Second:             "1 分钟",
	}
	for d, want := range cases {
		if got := formatBudgetDuration(d); got != want {
			t.Fatalf("formatBudgetDuration(%s)=%q，期望 %q", d, got, want)
		}
	}
}

// goal 模式：本次请求忽略轮次、总时长与 bee 数量上限，Tick 不停止 bee；下一次请求重设后限制恢复。
func TestGoalModeLiftsRequestLimits(t *testing.T) {
	t.Parallel()
	runner, dir := initTestRepo(t)
	ctx := context.Background()
	clock := newTestClock()

	mgr := NewManager(Options{
		Git:         runner,
		Driver:      newFakeDriver(),
		WorktreeDir: t.TempDir(),
		Now:         clock.Now,
		StopSession: func(ctx context.Context, threadID string) error { return nil },
	})
	mgr.SetSettingsFunc(func() Settings {
		return Settings{Enabled: true, AutoDelegate: true, MaxRounds: 1, RequestTimeoutMinutes: 5}
	})

	leadID := "lead-goal-mode"
	// 开始一次请求并把三项上限都用满：1 轮、bee 数达 DefaultBeeBudget、已过 6 分钟（小于 bee 无输出卡死阈值，只触发请求总时长）。
	saturate := func() Bee {
		mgr.BeginLeadRequest(leadID)
		bees, err := mgr.Dispatch(ctx, DispatchRequest{
			LeadThreadID: leadID,
			ProjectID:    "proj-1",
			LeadWorkDir:  dir,
			Bees:         []BeeSpec{{Name: "Aspen", Task: "task", Prompt: "prompt"}},
		})
		if err != nil || len(bees) != 1 {
			t.Fatalf("Dispatch 失败: bees=%d err=%v", len(bees), err)
		}
		mgr.NoteDelegationRound(leadID)
		mgr.mu.Lock()
		lead := mgr.leads[leadID]
		for i := 0; i < DefaultBeeBudget; i++ {
			lead.bees = append(lead.bees, Bee{
				ThreadID:  fmt.Sprintf("fabricated-%d-%d", clock.Now().UnixNano(), i),
				Index:     100 + i,
				Status:    StatusFailed,
				StartedAt: clock.Now(),
			})
		}
		mgr.mu.Unlock()
		clock.Advance(6 * time.Minute)
		return bees[0]
	}

	bee := saturate()
	if mgr.LeadGoal(leadID) {
		t.Fatal("默认不应处于 goal 模式")
	}
	if mgr.roundLimitError(leadID, false) == nil || !mgr.requestTimedOut(leadID) || !mgr.beeBudgetReached(leadID) {
		t.Fatal("非 goal 时三项上限都应已触达")
	}

	mgr.SetLeadGoal(leadID, true)
	if !mgr.LeadGoal(leadID) {
		t.Fatal("SetLeadGoal(true) 后 LeadGoal 应为 true")
	}
	if err := mgr.roundLimitError(leadID, false); err != nil {
		t.Fatalf("goal 下不应有轮次上限，实际 %v", err)
	}
	if mgr.requestTimedOut(leadID) {
		t.Fatal("goal 下不应判定请求超时")
	}
	if mgr.beeBudgetReached(leadID) {
		t.Fatal("goal 下不应触达 bee 预算")
	}
	mgr.Tick(ctx)
	if h := beeByThread(t, mgr, leadID, bee.ThreadID); h.Status != StatusRunning {
		t.Fatalf("goal 下看门狗不应停止 bee，实际 %s: %s / %s", h.Status, h.Summary, h.MergeError)
	}
	if limits := mgr.RequestLimits(leadID, 1); !limits.Goal {
		t.Fatal("RequestLimits 应带出 Goal")
	}

	// 下一条不带 /goal 的消息：BeginLeadRequest 后 SetLeadGoal(false)，限制恢复。
	if mgr.requestTimedOut("lead-goal-missing") {
		t.Fatal("未知 lead 不应超时")
	}
	mgr.SetLeadGoal("lead-goal-new", true)
	if !mgr.LeadGoal("lead-goal-new") {
		t.Fatal("SetLeadGoal 应在 lead 不存在时创建")
	}
	mgr.SetLeadGoal(leadID, false)
	bee = saturate()
	if mgr.roundLimitError(leadID, false) == nil || !mgr.requestTimedOut(leadID) || !mgr.beeBudgetReached(leadID) {
		t.Fatal("恢复非 goal 后三项上限都应重新生效")
	}
	if limits := mgr.RequestLimits(leadID, 1); limits.Goal {
		t.Fatal("非 goal 时 RequestLimits.Goal 应为 false")
	}
	mgr.Tick(ctx)
	if h := beeByThread(t, mgr, leadID, bee.ThreadID); h.Status != StatusFailed {
		t.Fatalf("非 goal 超时后看门狗应停止 bee，实际 %s", h.Status)
	}
}

// goal 模式的提示词不再提 bee 总数与时间预算。
func TestGoalModeLimitsPrompt(t *testing.T) {
	t.Parallel()
	got := LimitsPromptSection(RequestLimits{Goal: true, MaxConcurrent: 4, Timeout: time.Hour})
	if !strings.Contains(got, "Goal mode") || strings.Contains(got, "time budget") {
		t.Fatalf("goal 提示应含 Goal mode 且不含 time budget，实际: %s", got)
	}
	if normal := LimitsPromptSection(RequestLimits{MaxConcurrent: 4, Timeout: time.Hour}); !strings.Contains(normal, "time budget") {
		t.Fatalf("普通提示应含 time budget，实际: %s", normal)
	}
}

// StopAll 停止全部后清除 lead.goal，后续派发恢复上限。
func TestStopAllClearsGoal(t *testing.T) {
	t.Parallel()
	runner, dir := initTestRepo(t)
	ctx := context.Background()

	mgr := NewManager(Options{
		Git:         runner,
		Driver:      newFakeDriver(),
		WorktreeDir: t.TempDir(),
		StopSession: func(ctx context.Context, threadID string) error { return nil },
	})
	mgr.SetSettingsFunc(func() Settings {
		return Settings{Enabled: true, AutoDelegate: true, MaxRounds: 1, RequestTimeoutMinutes: 5}
	})

	leadID := "lead-stop-all-goal"
	mgr.BeginLeadRequest(leadID)
	mgr.SetLeadGoal(leadID, true)
	if !mgr.LeadGoal(leadID) {
		t.Fatal("SetLeadGoal(true) 后 LeadGoal 应为 true")
	}
	if err := mgr.StopAll(ctx, leadID); err != nil {
		t.Fatalf("StopAll 失败: %v", err)
	}
	if mgr.LeadGoal(leadID) {
		t.Fatal("StopAll 后 LeadGoal 应为 false")
	}

	// 存在运行中 bee 时 StopAll 同样清掉 goal，后续派发恢复轮次上限。
	if _, err := mgr.Dispatch(ctx, DispatchRequest{
		LeadThreadID: leadID,
		ProjectID:    "proj-1",
		LeadWorkDir:  dir,
		Bees:         []BeeSpec{{Name: "Aspen", Task: "task", Prompt: "prompt"}},
	}); err != nil {
		t.Fatalf("Dispatch 失败: %v", err)
	}
	mgr.SetLeadGoal(leadID, true)
	if err := mgr.StopAll(ctx, leadID); err != nil {
		t.Fatalf("带运行中 bee 时 StopAll 失败: %v", err)
	}
	if mgr.LeadGoal(leadID) {
		t.Fatal("StopAll 后 LeadGoal 应为 false")
	}
	mgr.NoteDelegationRound(leadID)
	if err := mgr.roundLimitError(leadID, false); err == nil {
		t.Fatal("StopAll 清除 goal 后轮次上限应恢复生效")
	}
}
