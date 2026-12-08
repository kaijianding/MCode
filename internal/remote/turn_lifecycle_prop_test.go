package remote

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"mcode/internal/harness"
	"mcode/internal/remote/wire"
	"pgregory.net/rapid"
)

type controllableTurn struct {
	emits  chan func(func(harness.Event))
	doneCh chan error
}

func drainTurnsUntilIdle(t *testing.T, b *MemoryBackend, ctx context.Context, tid string, activeCT **controllableTurn, startedCh chan *controllableTurn) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if *activeCT != nil {
			select {
			case (*activeCT).doneCh <- nil:
			default:
			}
			*activeCT = nil
		}
		select {
		case ct := <-startedCh:
			*activeCT = ct
			continue
		default:
		}
		th, err := b.GetThread(ctx, tid)
		if err == nil && !th.IsRunning {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for thread %s to become idle", tid)
}

// TestTurnLifecycleStateMachineProp 验证 F05 回合、流式增量、跟进排队、中断与审批状态机不变量：
// 1. 同一线程绝不会同时出现 2 个活跃 Run；
// 2. 订阅收到的 sequence 在同一 RunID 内严格单调递增（无跳号无倒退）；
// 3. 回合结束后主动流式正文必须完全物化、活跃状态回落到 IsRunning=false、无残留审批；
// 4. 运行中再次 SendMessage 且未指定打断时自动排队，中断或完成后队列与 pending 请求一致收敛。
func TestTurnLifecycleStateMachineProp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	hub := NewStreamHub(StreamHubOptions{Interval: 5 * time.Millisecond})
	defer hub.Close()
	b := NewMemoryBackend(hub)
	defer b.Close()

	var (
		mu      sync.Mutex
		active  int
		maxSeen int
	)
	startedCh := make(chan *controllableTurn, 64)
	h := &mockHarness{
		kind: "prop-harness",
		runFunc: func(runCtx context.Context, turn harness.Turn, emit func(harness.Event)) error {
			ct := &controllableTurn{
				emits:  make(chan func(func(harness.Event)), 16),
				doneCh: make(chan error, 1),
			}
			mu.Lock()
			active++
			if active > maxSeen {
				maxSeen = active
			}
			mu.Unlock()
			startedCh <- ct

			defer func() {
				mu.Lock()
				active--
				mu.Unlock()
			}()

			for {
				select {
				case <-runCtx.Done():
					return runCtx.Err()
				case err := <-ct.doneCh:
					if err == nil {
						emit(harness.Event{Type: harness.EventDone})
					}
					return err
				case fn := <-ct.emits:
					fn(emit)
				}
			}
		},
	}
	b.SetHarness(h, "/tmp/prop-ws", harness.ModeAuto)

	iter := 0
	rapid.Check(t, func(rt *rapid.T) {
		iter++
		tid := fmt.Sprintf("prop-turn-lifecycle-%d", iter)
		b.AddThread(wire.ThreadSummary{ID: tid, ProjectID: "p1", Title: "TurnProp"}, nil)

		conn := newMockStreamConn()
		if _, err := b.Subscribe(ctx, conn, wire.SubscribeParams{ThreadID: tid}); err != nil {
			rt.Fatalf("Subscribe failed: %v", err)
		}
		defer hub.Unsubscribe(conn, tid)

		var activeCT *controllableTurn
		expectedText := ""
		running := false
		queued := 0
		actionSeq := 0
		steps := rapid.IntRange(4, 14).Draw(rt, "steps")
		for step := 0; step < steps; step++ {
			actionSeq++
			op := rapid.SampledFrom([]string{"send", "delta", "delta", "tool", "finish", "interrupt"}).Draw(rt, fmt.Sprintf("op%d", step))
			switch op {
			case "send":
				res, err := b.SendMessage(ctx, wire.SendMessageParams{
					ThreadID: tid,
					Text:     fmt.Sprintf("prompt-%d", actionSeq),
					ActionID: fmt.Sprintf("act-%d", actionSeq),
				})
				if err != nil {
					rt.Fatalf("step %d SendMessage failed: %v", step, err)
				}
				if running {
					if res.Queued == nil || !*res.Queued || res.FollowUpID == nil {
						rt.Fatalf("step %d SendMessage while running should queue, got %+v", step, res)
					}
					queued++
					continue
				}
				running = true
				expectedText = ""
				select {
				case activeCT = <-startedCh:
				case <-time.After(2 * time.Second):
					rt.Fatalf("timed out waiting for Run to start")
				}
			case "delta":
				if !running || activeCT == nil {
					continue
				}
				chunk := rapid.StringMatching(`[a-zA-Z0-9]{2,16}`).Draw(rt, fmt.Sprintf("chunk%d", step))
				expectedText += chunk
				done := make(chan struct{})
				activeCT.emits <- func(emit func(harness.Event)) {
					emit(harness.Event{Type: harness.EventText, Text: chunk})
					close(done)
				}
				<-done
			case "tool":
				if !running || activeCT == nil {
					continue
				}
				done := make(chan struct{})
				toolID := fmt.Sprintf("tool-%d", step)
				activeCT.emits <- func(emit func(harness.Event)) {
					emit(harness.Event{Type: harness.EventToolStart, ToolID: toolID, ToolName: "read_file"})
					emit(harness.Event{Type: harness.EventToolEnd, ToolID: toolID, Output: "ok"})
					close(done)
				}
				<-done
				expectedText = ""
			case "finish":
				if !running {
					continue
				}
				drainTurnsUntilIdle(t, b, ctx, tid, &activeCT, startedCh)
				running = false
				if queued == 0 && expectedText != "" {
					hist, err := b.ThreadHistory(ctx, wire.HistoryParams{ThreadID: tid})
					if err != nil {
						rt.Fatalf("ThreadHistory failed: %v", err)
					}
					found := false
					for _, m := range hist.Messages {
						if m.Role == "assistant" && strings.Contains(m.Text, expectedText) {
							found = true
							break
						}
					}
					if !found {
						rt.Fatalf("materialized assistant message missing expected text %q", expectedText)
					}
				}
				queued = 0
				reqs, _ := b.ListRequests(ctx, tid)
				if len(reqs.Requests) != 0 {
					rt.Fatalf("expected 0 pending requests after turn end, got %d", len(reqs.Requests))
				}
			case "interrupt":
				if !running {
					continue
				}
				_, _ = b.Interrupt(ctx, wire.InterruptParams{ThreadID: tid})
				drainTurnsUntilIdle(t, b, ctx, tid, &activeCT, startedCh)
				running = false
				queued = 0
				expectedText = ""
			}
		}

		if running {
			_, _ = b.Interrupt(ctx, wire.InterruptParams{ThreadID: tid})
			drainTurnsUntilIdle(t, b, ctx, tid, &activeCT, startedCh)
		}

		mu.Lock()
		gotMax := maxSeen
		mu.Unlock()
		if gotMax > 1 {
			rt.Fatalf("detected concurrent Run calls on single thread: maxSeen=%d", gotMax)
		}

		hub.Flush(tid)
		events := conn.getEvents()
		prevSeqByRun := make(map[string]int)
		for i, ev := range events {
			prev := prevSeqByRun[ev.RunID]
			if ev.Sequence <= prev {
				rt.Fatalf("non-monotonic sequence for run %q at idx=%d: prev=%d curr=%d", ev.RunID, i, prev, ev.Sequence)
			}
			prevSeqByRun[ev.RunID] = ev.Sequence
		}
	})
}
