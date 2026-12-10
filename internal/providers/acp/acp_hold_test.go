package acp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"mcode/internal/harness"
	"mcode/internal/locale"
)

type agyCancelApprover struct{ cancel context.CancelFunc }

func (a agyCancelApprover) Approve(ctx context.Context, _ harness.ApprovalRequest) (harness.Decision, error) {
	a.cancel()
	return harness.DecisionDeny, ctx.Err()
}

func TestAgyCancelWaitsForPrompt(t *testing.T) {
	for _, resident := range []bool{true, false} {
		t.Run(fmt.Sprintf("resident=%t", resident), func(t *testing.T) {
			f := newACPHoldFixture(t, "feature_agy_cancel")
			f.h.opts.HoldBackgroundTasks = resident
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			turn := f.turn
			turn.Mode = harness.ModeSupervised
			turn.Approver = agyCancelApprover{cancel: cancel}
			var pid int
			var done bool
			err := f.h.Run(ctx, turn, func(event harness.Event) {
				if event.Type == harness.EventSession {
					pid = f.h.ProcessRootPIDs(turn.ThreadID)[0]
				}
				done = done || event.Type == harness.EventDone
			})
			if !errors.Is(err, context.Canceled) || done {
				t.Fatalf("Run = %v, emitted done = %t", err, done)
			}
			messages := f.messages(t)
			if cancels := featureParams(messages, "session/cancel"); len(cancels) != 1 || cancels[0]["sessionId"] != "feature-session" {
				t.Fatalf("session/cancel = %v", cancels)
			}
			if outcome := permissionReply(t, messages); outcome["outcome"] != "cancelled" {
				t.Fatalf("permission outcome = %v", outcome)
			}
			if !resident {
				if len(f.h.ProcessRootPIDs(turn.ThreadID)) != 0 || testProcessAlive(pid) {
					t.Fatal("non-resident process leaked")
				}
				return
			}
			if !f.h.HasResidentProcess(turn.ThreadID) || !reflect.DeepEqual(f.h.ProcessRootPIDs(turn.ThreadID), []int{pid}) {
				t.Fatal("cancelled prompt lost the resident process")
			}
			turn.SessionID = "feature-session"
			reuseCtx, cancelReuse := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancelReuse()
			reused, err := f.h.RunResident(reuseCtx, turn, func(event harness.Event) {
				if event.Type == harness.EventSession && !reflect.DeepEqual(f.h.ProcessRootPIDs(turn.ThreadID), []int{pid}) {
					t.Error("next prompt used a different process")
				}
			})
			if !reused || err != nil {
				t.Fatalf("RunResident = %t, %v", reused, err)
			}
			messages = f.messages(t)
			prompts := featureParams(messages, "session/prompt")
			if len(prompts) != 2 || prompts[0]["sessionId"] != prompts[1]["sessionId"] ||
				len(featureParams(messages, "initialize")) != 1 || len(featureParams(messages, "authenticate")) != 1 ||
				len(featureParams(messages, "session/new")) != 1 || len(featureParams(messages, "session/resume")) != 0 {
				t.Fatalf("process or session not reused: %v", messages)
			}
		})
	}
}

func TestAgyCancelTransientKillsProcess(t *testing.T) {
	f := newACPHoldFixture(t, "feature_agy_cancel")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	turn := f.turn
	turn.Mode = harness.ModeSupervised
	turn.Transient = true
	turn.Approver = agyCancelApprover{cancel: cancel}
	var pid int
	err := f.h.Run(ctx, turn, func(event harness.Event) {
		if event.Type == harness.EventSession {
			pid = f.h.ProcessRootPIDs(turn.ThreadID)[0]
		}
	})
	if !errors.Is(err, context.Canceled) || pid == 0 {
		t.Fatalf("Run = %v, pid = %d", err, pid)
	}
	if len(featureParams(f.messages(t), "session/cancel")) != 1 {
		t.Fatal("agent did not receive exactly one session/cancel")
	}
	if f.h.HasResidentProcess(turn.ThreadID) || len(f.h.ProcessRootPIDs(turn.ThreadID)) != 0 || testProcessAlive(pid) {
		t.Fatal("cancelled transient turn kept the process")
	}
}

func TestAgyCancelKillsAfterTimeout(t *testing.T) {
	previous := agyCancelWait
	agyCancelWait = 200 * time.Millisecond
	t.Cleanup(func() { agyCancelWait = previous })
	for _, mode := range []string{"feature_agy_cancel_timeout", "feature_agy_cancel_exit"} {
		t.Run(mode, func(t *testing.T) {
			f := newACPHoldFixture(t, mode)
			f.h.opts.StopKillGrace = 50 * time.Millisecond
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			var pid int
			var cancelAt time.Time
			err := f.h.Run(ctx, f.turn, func(event harness.Event) {
				switch event.Type {
				case harness.EventSession:
					pid = f.h.ProcessRootPIDs(f.turn.ThreadID)[0]
				case harness.EventText:
					cancelAt = time.Now()
					cancel()
				case harness.EventDone:
					t.Error("emitted done for a cancelled prompt")
				}
			})
			if !errors.Is(err, context.Canceled) || cancelAt.IsZero() || time.Since(cancelAt) > 8*time.Second {
				t.Fatalf("Run = %v, time since cancellation = %s", err, time.Since(cancelAt))
			}
			if mode == "feature_agy_cancel_timeout" && time.Since(cancelAt) < agyCancelWait {
				t.Fatal("process shut down before the cancellation timeout")
			}
			if len(featureParams(f.messages(t), "session/cancel")) != 1 {
				t.Fatal("agent did not receive exactly one session/cancel")
			}
			if f.h.HasResidentProcess(f.turn.ThreadID) || len(f.h.ProcessRootPIDs(f.turn.ThreadID)) != 0 || testProcessAlive(pid) {
				t.Fatal("agent process was not reaped")
			}
		})
	}
}

func TestACPHoldBackgroundTasks(t *testing.T) {
	for _, mode := range []string{"feature_hold_content", "feature_hold_raw", "feature_hold_output", "feature_hold_legacy"} {
		t.Run(mode, func(t *testing.T) {
			f := newACPHoldFixture(t, mode)
			f.h.opts.BackgroundPollInterval = 20 * time.Millisecond
			calls := make(chan string, 10)
			f.h.SetUnsolicitedTurnHandler(func(threadID string) {
				// 回调必须在表锁外运行。
				if !f.h.HasUnsolicitedOutput(threadID) {
					t.Error("通知没有待上报任务")
				}
				calls <- threadID
			})
			events := f.run(t, f.turn)
			var starts []harness.Event
			for _, event := range events {
				if event.Type == harness.EventBackgroundTaskStart {
					starts = append(starts, event)
				}
			}
			if len(starts) != 2 {
				t.Fatalf("background starts = %v", starts)
			}
			for i, event := range starts {
				if event.ToolID != fmt.Sprintf("hold-tool-%d", i+1) || event.TaskID != fmt.Sprintf("%s/task-%d", fakeHoldSession, i+1) {
					t.Fatalf("background start = %+v", event)
				}
			}
			roots := f.h.ProcessRootPIDs(f.turn.ThreadID)
			if len(roots) != 1 || !testProcessAlive(roots[0]) {
				t.Fatalf("常驻进程已退出: %v", roots)
			}
			if got := len(featureParams(f.messages(t), "session/close")); got != 0 {
				t.Fatalf("premature close count = %d", got)
			}
			f.complete(t, 1, "finished")
			waitACPHold(t, func() bool { return len(calls) > 0 })
			if threadID := <-calls; threadID != f.turn.ThreadID {
				t.Fatalf("notified thread = %s", threadID)
			}
			// 再等一次轮询，尚未取走的同一批任务不能重复通知。
			timer := time.NewTimer(80 * time.Millisecond)
			select {
			case <-calls:
				t.Error("同一批后台任务重复通知")
			case <-timer.C:
			}
			timer.Stop()
			f.h.EvictThread(f.turn.ThreadID)
			if testProcessAlive(roots[0]) || len(f.h.ProcessRootPIDs(f.turn.ThreadID)) != 0 || f.h.HasUnsolicitedOutput(f.turn.ThreadID) {
				t.Fatal("驱逐后进程或后台任务状态未清理")
			}
		})
	}
}

func TestACPHoldAttachContinues(t *testing.T) {
	f := newACPHoldFixture(t, "feature_hold_content")
	f.h.opts.BackgroundPollInterval = 20 * time.Millisecond
	f.h.opts.AttachIdleTimeout = 50 * time.Millisecond
	calls := make(chan string, 10)
	f.h.SetUnsolicitedTurnHandler(func(threadID string) { calls <- threadID })
	f.run(t, f.turn)
	roots := f.h.ProcessRootPIDs(f.turn.ThreadID)
	attach := f.turn
	attach.Attach, attach.SessionID = true, fakeHoldSession
	if events := f.run(t, attach); len(events) != 0 {
		t.Fatalf("任务未结束的 Attach 产生了事件: %v", events)
	}
	// 日志中的顺序必须保留，且取消状态要转为 canceled。
	f.complete(t, 2, "was canceled")
	f.complete(t, 1, "finished")
	waitACPHold(t, func() bool {
		if len(calls) == 0 {
			return false
		}
		f.h.residentMu.Lock()
		defer f.h.residentMu.Unlock()
		return len(f.h.finishedTasks[f.turn.ThreadID]) == 2
	})
	events := f.run(t, attach)
	if len(events) < 3 || events[0].Type != harness.EventBackgroundTaskEnd || events[0].TaskID != fakeHoldSession+"/task-2" || events[0].TaskStatus != "canceled" || events[1].Type != harness.EventBackgroundTaskEnd || events[1].TaskID != fakeHoldSession+"/task-1" || events[1].TaskStatus != "completed" || events[2].Type != harness.EventSession {
		t.Fatalf("Attach 事件顺序错误: %v", events)
	}
	messages := f.messages(t)
	if len(featureParams(messages, "initialize")) != 1 || len(featureParams(messages, "session/new")) != 1 || len(featureParams(messages, "session/prompt")) != 2 || len(featureParams(messages, "session/close")) != 1 {
		t.Fatalf("会话或进程未复用: %v", messages)
	}
	prompts := featureParams(messages, "session/prompt")
	if prompts[0]["sessionId"] != prompts[1]["sessionId"] || prompts[1]["prompt"].([]any)[0].(map[string]any)["text"] != attachContinuePrompt {
		t.Fatalf("Attach prompt = %v", prompts[1])
	}
	if testProcessAlive(roots[0]) || f.h.HasUnsolicitedOutput(f.turn.ThreadID) {
		t.Fatal("所有任务完成后进程或待上报状态未清理")
	}
	if events := f.run(t, attach); len(events) != 0 {
		t.Fatalf("没有任务的 Attach 产生了事件: %v", events)
	}
	if got := len(featureParams(f.messages(t), "initialize")); got != 1 {
		t.Fatalf("空 Attach 启动了新进程: %d", got)
	}
}

func TestACPHoldNormalReuseAndFailure(t *testing.T) {
	previous := agyCancelWait
	agyCancelWait = 200 * time.Millisecond
	t.Cleanup(func() { agyCancelWait = previous })
	for _, mode := range []string{"feature_hold_error", "feature_hold_cancel"} {
		t.Run(mode, func(t *testing.T) {
			f := newACPHoldFixture(t, mode)
			f.run(t, f.turn)
			roots := f.h.ProcessRootPIDs(f.turn.ThreadID)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			err := f.h.Run(ctx, f.turn, func(e harness.Event) {
				if mode == "feature_hold_cancel" && e.Type == harness.EventText {
					// 忙时驱逐不影响当前轮；随后取消必须杀掉进程。
					f.h.EvictThread(f.turn.ThreadID)
					cancel()
				}
			})
			if err == nil || mode == "feature_hold_cancel" && !errors.Is(err, context.Canceled) {
				t.Fatalf("unexpected error = %v", err)
			}
			messages := f.messages(t)
			if len(featureParams(messages, "initialize")) != 1 || len(featureParams(messages, "session/prompt")) != 2 || testProcessAlive(roots[0]) {
				t.Fatalf("复用或失败回收错误: %v", messages)
			}
		})
	}
}

func TestACPHoldProcessExitAndAttachRecovery(t *testing.T) {
	f := newACPHoldFixture(t, "feature_hold_content")
	f.h.opts.BackgroundPollInterval = 20 * time.Millisecond
	f.h.opts.AttachIdleTimeout = 50 * time.Millisecond
	exits := make(chan string, 10)
	f.h.SetProcessExitHandler(func(threadID string, before time.Time) {
		if !before.IsZero() || f.h.HasResidentProcess(threadID) {
			t.Error("退出通知仍有常驻进程")
		}
		exits <- threadID
	})
	f.run(t, f.turn)
	f.complete(t, 1, "finished")
	f.complete(t, 2, "finished")
	waitACPHold(t, func() bool {
		if !f.h.HasUnsolicitedOutput(f.turn.ThreadID) {
			return false
		}
		f.h.residentMu.Lock()
		defer f.h.residentMu.Unlock()
		return len(f.h.finishedTasks[f.turn.ThreadID]) == 2
	})
	roots := f.h.ProcessRootPIDs(f.turn.ThreadID)
	if err := testKillProcess(roots[0]); err != nil {
		t.Fatal(err)
	}
	waitACPHold(t, func() bool { return len(exits) > 0 })
	if threadID := <-exits; threadID != f.turn.ThreadID {
		t.Fatalf("exited thread = %s", threadID)
	}
	attach := f.turn
	attach.Attach, attach.SessionID = true, fakeHoldSession
	events := f.run(t, attach)
	if len(events) < 2 || events[0].Type != harness.EventBackgroundTaskEnd || events[1].Type != harness.EventBackgroundTaskEnd {
		t.Fatalf("恢复未补报任务结束: %v", events)
	}
	messages := f.messages(t)
	if len(featureParams(messages, "initialize")) != 2 || len(featureParams(messages, "session/resume")) != 1 || len(featureParams(messages, "session/close")) != 1 {
		t.Fatalf("恢复未启动新进程并恢复会话: %v", messages)
	}
}

func TestACPHoldAgyRecords(t *testing.T) {
	f := newACPHoldFixture(t, "feature_hold_agy_records")
	f.h.opts.BackgroundPollInterval = 20 * time.Millisecond
	f.h.opts.AttachIdleTimeout = 50 * time.Millisecond
	calls := make(chan string, 2)
	f.h.SetUnsolicitedTurnHandler(func(threadID string) { calls <- threadID })
	events := f.run(t, f.turn)
	startAt, toolEndAt := -1, -1
	for i, event := range events {
		if event.Type == harness.EventBackgroundTaskStart {
			if event.TaskID != fakeHoldSession+"/task-1" || event.ToolID != "agy-record-tool" {
				t.Fatalf("后台任务开始事件 = %+v", event)
			}
			startAt = i
		}
		if event.Type == harness.EventToolEnd && event.ToolID == "agy-record-tool" {
			toolEndAt = i
		}
	}
	if startAt < 0 || toolEndAt < 0 || startAt > toolEndAt {
		t.Fatalf("后台任务开始未先于工具结束: %v", events)
	}
	roots := f.h.ProcessRootPIDs(f.turn.ThreadID)
	if len(roots) != 1 || !testProcessAlive(roots[0]) || len(featureParams(f.messages(t), "session/close")) != 0 {
		t.Fatal("轮末未保留后台任务进程")
	}
	f.complete(t, 1, "finished")
	waitACPHold(t, func() bool { return len(calls) > 0 })
	if got := <-calls; got != f.turn.ThreadID {
		t.Fatalf("unsolicited thread = %q", got)
	}
	attach := f.turn
	attach.Attach, attach.SessionID = true, fakeHoldSession
	attachEvents := f.run(t, attach)
	if len(attachEvents) < 1 || attachEvents[0].Type != harness.EventBackgroundTaskEnd || attachEvents[0].TaskID != fakeHoldSession+"/task-1" || attachEvents[0].TaskStatus != "completed" {
		t.Fatalf("Attach 结束事件 = %v", attachEvents)
	}
	if testProcessAlive(roots[0]) {
		t.Fatal("Attach 完成后常驻进程仍存活")
	}
}

func TestACPHoldClose(t *testing.T) {
	fixture := newACPHoldFixture(t, "feature_hold_content")
	fixture.h.opts.BackgroundPollInterval = 20 * time.Millisecond
	var _ io.Closer = fixture.h
	fixture.run(t, fixture.turn)
	threadID := fixture.turn.ThreadID
	roots := fixture.h.ProcessRootPIDs(threadID)
	if len(roots) != 1 || !fixture.h.HasResidentProcess(threadID) {
		t.Fatal("没有保留空闲的 ACP 进程")
	}
	fixture.complete(t, 1, "finished")
	waitACPHold(t, func() bool { return fixture.h.HasUnsolicitedOutput(threadID) })
	if err := fixture.h.Close(); err != nil {
		t.Fatal(err)
	}
	if len(fixture.h.ProcessRootPIDs(threadID)) != 0 || fixture.h.HasResidentProcess(threadID) || testProcessAlive(roots[0]) {
		t.Fatal("Close 返回时 ACP 进程尚未退出")
	}
	if fixture.h.HasUnsolicitedOutput(threadID) {
		t.Fatal("Close 未清除待上报的后台任务结果")
	}
	if err := fixture.h.Close(); err != nil {
		t.Fatal(err)
	}
}

func runACPHoldWithRelease(t *testing.T, f acpHoldFixture) []harness.Event {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var mu sync.Mutex
	var events []harness.Event
	started := make(chan harness.Event, 4)
	result := make(chan error, 1)
	go func() {
		result <- f.h.Run(ctx, f.turn, func(event harness.Event) {
			mu.Lock()
			events = append(events, event)
			mu.Unlock()
			if event.Type == harness.EventBackgroundTaskStart {
				started <- event
			}
		})
	}()
	select {
	case <-started:
	case err := <-result:
		t.Fatalf("session/prompt 在后台任务开始前返回: %v", err)
	case <-ctx.Done():
		t.Fatal("等待后台任务开始事件超时")
	}
	if err := os.WriteFile(f.control+".release", nil, 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("等待 session/prompt 结束超时")
	}
	mu.Lock()
	defer mu.Unlock()
	return append([]harness.Event(nil), events...)
}

func TestACPHoldMultilineAndIgnoresSchedule(t *testing.T) {
	f := newACPHoldFixture(t, "feature_hold_multiline_schedule")
	f.h.opts.AttachIdleTimeout = 40 * time.Millisecond
	f.h.opts.BackgroundPollInterval = 20 * time.Millisecond
	calls := make(chan string, 4)
	f.h.SetUnsolicitedTurnHandler(func(threadID string) { calls <- threadID })

	events := runACPHoldWithRelease(t, f)
	var starts []harness.Event
	for _, ev := range events {
		if ev.Type == harness.EventBackgroundTaskStart {
			starts = append(starts, ev)
		}
	}
	if len(starts) != 1 || starts[0].ToolID != "cmd-multi" || starts[0].TaskID != fakeHoldSession+"/task-1" {
		t.Fatalf("background starts = %+v", starts)
	}
	f.h.residentMu.Lock()
	proc := f.h.residents[f.turn.ThreadID]
	var taskCount int
	var hasSchedule bool
	if proc != nil {
		taskCount = len(proc.tasks)
		_, hasSchedule = proc.tasks[fakeHoldSession+"/task-2"]
	}
	f.h.residentMu.Unlock()
	if proc == nil || taskCount != 1 || hasSchedule {
		t.Fatalf("unexpected resident tasks: proc=%v count=%d hasSchedule=%t", proc != nil, taskCount, hasSchedule)
	}

	f.complete(t, 1, "finished")
	waitACPHold(t, func() bool { return len(calls) > 0 })
	attach := f.turn
	attach.Attach, attach.SessionID = true, fakeHoldSession
	attachEvents := f.run(t, attach)
	if len(attachEvents) == 0 || attachEvents[0].Type != harness.EventBackgroundTaskEnd || attachEvents[0].TaskID != fakeHoldSession+"/task-1" {
		t.Fatalf("attachEvents = %+v", attachEvents)
	}
	if f.h.HasResidentProcess(f.turn.ThreadID) {
		t.Fatal("唯一真实命令结束后常驻进程仍未退出")
	}
}

func TestACPHoldHookRewriteFallbackAndIgnoresDoneEchoAndCron(t *testing.T) {
	f := newACPHoldFixture(t, "feature_hold_hook_rewrite_echo")
	f.h.opts.AttachIdleTimeout = 40 * time.Millisecond
	f.h.opts.BackgroundPollInterval = 20 * time.Millisecond

	events := runACPHoldWithRelease(t, f)
	var starts []harness.Event
	for _, ev := range events {
		if ev.Type == harness.EventBackgroundTaskStart {
			starts = append(starts, ev)
		}
	}
	if len(starts) != 1 || starts[0].ToolID != "cmd-hook" || starts[0].TaskID != fakeHoldSession+"/task-1" {
		t.Fatalf("background starts = %+v", starts)
	}
}

func TestACPHoldStopBackgroundTask(t *testing.T) {
	var _ interface {
		StopBackgroundTask(context.Context, string, string) error
	} = (*Harness)(nil)

	t.Run("unsupported_when_not_holding", func(t *testing.T) {
		h := New(Options{HoldBackgroundTasks: false})
		err := h.StopBackgroundTask(context.Background(), "t1", fakeHoldSession+"/task-1")
		if err == nil || !strings.Contains(err.Error(), locale.T("rpcBgTaskStopUnsupported")) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("idle_single_task_exits_without_exit_handler", func(t *testing.T) {
		f := newACPHoldFixture(t, "feature_hold_single")
		f.h.opts.StopKillGrace = 50 * time.Millisecond
		exits := make(chan string, 2)
		f.h.SetProcessExitHandler(func(threadID string, _ time.Time) { exits <- threadID })
		f.run(t, f.turn)
		roots := f.h.ProcessRootPIDs(f.turn.ThreadID)
		if len(roots) != 1 || !testProcessAlive(roots[0]) {
			t.Fatalf("roots = %v", roots)
		}
		if err := f.h.StopBackgroundTask(context.Background(), f.turn.ThreadID, fakeHoldSession+"/task-1"); err != nil {
			t.Fatal(err)
		}
		if f.h.HasResidentProcess(f.turn.ThreadID) || len(f.h.ProcessRootPIDs(f.turn.ThreadID)) != 0 || testProcessAlive(roots[0]) {
			t.Fatal("停止唯一后台任务后常驻进程未退出")
		}
		select {
		case id := <-exits:
			t.Fatalf("正常停止不应触发 processExitHandler: %s", id)
		case <-time.After(60 * time.Millisecond):
		}
	})

	t.Run("idle_two_tasks_keeps_resident_until_last", func(t *testing.T) {
		f := newACPHoldFixture(t, "feature_hold_content")
		f.h.opts.StopKillGrace = 50 * time.Millisecond
		exits := make(chan string, 2)
		f.h.SetProcessExitHandler(func(threadID string, _ time.Time) { exits <- threadID })
		f.run(t, f.turn)
		roots := f.h.ProcessRootPIDs(f.turn.ThreadID)
		if len(roots) != 1 || !testProcessAlive(roots[0]) {
			t.Fatalf("roots = %v", roots)
		}
		if err := f.h.StopBackgroundTask(context.Background(), f.turn.ThreadID, fakeHoldSession+"/task-1"); err != nil {
			t.Fatal(err)
		}
		if !f.h.HasResidentProcess(f.turn.ThreadID) || !testProcessAlive(roots[0]) {
			t.Fatal("仍有其他后台任务时提前杀掉了常驻进程")
		}
		if err := f.h.StopBackgroundTask(context.Background(), f.turn.ThreadID, fakeHoldSession+"/task-2"); err != nil {
			t.Fatal(err)
		}
		if f.h.HasResidentProcess(f.turn.ThreadID) || len(f.h.ProcessRootPIDs(f.turn.ThreadID)) != 0 || testProcessAlive(roots[0]) || f.h.HasUnsolicitedOutput(f.turn.ThreadID) {
			t.Fatal("停止最后一个后台任务后常驻进程或状态未清理")
		}
		select {
		case id := <-exits:
			t.Fatalf("正常停止不应触发 processExitHandler: %s", id)
		case <-time.After(60 * time.Millisecond):
		}
	})

	t.Run("already_exited_clears_finished", func(t *testing.T) {
		f := newACPHoldFixture(t, "feature_hold_content")
		f.h.opts.BackgroundPollInterval = 20 * time.Millisecond
		exits := make(chan string, 2)
		f.h.SetProcessExitHandler(func(threadID string, _ time.Time) { exits <- threadID })
		f.run(t, f.turn)
		f.complete(t, 1, "finished")
		waitACPHold(t, func() bool { return f.h.HasUnsolicitedOutput(f.turn.ThreadID) })
		roots := f.h.ProcessRootPIDs(f.turn.ThreadID)
		if err := testKillProcess(roots[0]); err != nil {
			t.Fatal(err)
		}
		waitACPHold(t, func() bool { return len(exits) > 0 })
		if err := f.h.StopBackgroundTask(context.Background(), f.turn.ThreadID, fakeHoldSession+"/task-1"); err != nil {
			t.Fatal(err)
		}
		if f.h.HasUnsolicitedOutput(f.turn.ThreadID) {
			t.Fatal("StopBackgroundTask 未清理 finishedTasks")
		}
	})

	t.Run("stops_real_child_while_keeping_resident", func(t *testing.T) {
		f := newACPHoldFixture(t, "feature_hold_stop_child")
		f.h.opts.StopKillGrace = 50 * time.Millisecond
		f.run(t, f.turn)
		roots := f.h.ProcessRootPIDs(f.turn.ThreadID)
		if len(roots) != 1 || !testProcessAlive(roots[0]) {
			t.Fatalf("roots = %v", roots)
		}
		rawPID, err := os.ReadFile(f.control + ".childpid")
		if err != nil {
			t.Fatal(err)
		}
		childPID, err := strconv.Atoi(strings.TrimSpace(string(rawPID)))
		if err != nil || childPID <= 0 {
			t.Fatalf("childPID = %q, err = %v", string(rawPID), err)
		}
		if !testProcessAlive(childPID) {
			t.Fatalf("child %d 未处于运行状态", childPID)
		}
		if err := f.h.StopBackgroundTask(context.Background(), f.turn.ThreadID, fakeHoldSession+"/task-1"); err != nil {
			t.Fatal(err)
		}
		waitACPHold(t, func() bool { return !testProcessAlive(childPID) })
		if !f.h.HasResidentProcess(f.turn.ThreadID) || !testProcessAlive(roots[0]) {
			t.Fatal("杀掉子进程时误杀了常驻进程")
		}
		if err := f.h.StopBackgroundTask(context.Background(), f.turn.ThreadID, fakeHoldSession+"/task-2"); err != nil {
			t.Fatal(err)
		}
		if f.h.HasResidentProcess(f.turn.ThreadID) || testProcessAlive(roots[0]) {
			t.Fatal("停止最后一个任务后常驻进程未退出")
		}
	})
}
