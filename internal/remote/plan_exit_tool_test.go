package remote

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"mcode/internal/harness"
	"mcode/internal/mcp"
	"mcode/internal/remote/wire"
)

type planExitTestHarness struct {
	mockHarness
	hostTools        bool
	confirmsDelivery bool
}

func (h *planExitTestHarness) HostToolsAvailable() bool {
	return h.hostTools
}

func (h *planExitTestHarness) ConfirmsApprovalDelivery() bool {
	return h.confirmsDelivery
}

func TestExitPlanModeApproval(t *testing.T) {
	t.Run("approved switches turn and thread to build", func(t *testing.T) {
		hub := NewStreamHub(StreamHubOptions{Interval: 5 * time.Millisecond})
		t.Cleanup(hub.Close)
		backend := NewMemoryBackend(hub)
		t.Cleanup(func() { backend.Close() })

		ctx := context.Background()
		threadID := "00000000-0000-0000-0000-000000000901"
		backend.AddThread(wire.ThreadSummary{
			ID:              threadID,
			Title:           "Vibe Plan Approved",
			Provider:        "vibe",
			InteractionMode: "plan",
		}, nil)

		turnStarted := make(chan harness.Turn, 1)
		releaseTurn := make(chan struct{})
		h := &planExitTestHarness{
			hostTools:        true,
			confirmsDelivery: true,
			mockHarness: mockHarness{
				kind: "vibe",
				runFunc: func(_ context.Context, turn harness.Turn, _ func(harness.Event)) error {
					turnStarted <- turn
					<-releaseTurn
					return nil
				},
			},
		}
		backend.SetHarness(h, "/workspace", harness.ModeAgent)

		conn := newMockStreamConn()
		changedCh := make(chan wire.RequestsChangedParams, 10)
		conn.notifyFn = func(method string, params any) error {
			if method == "requests.changed" {
				if p, ok := params.(wire.RequestsChangedParams); ok {
					changedCh <- p
				}
			}
			return nil
		}
		if _, err := backend.Subscribe(ctx, conn, wire.SubscribeParams{ThreadID: threadID}); err != nil {
			t.Fatalf("Subscribe failed: %v", err)
		}
		if _, err := backend.SendMessage(ctx, wire.SendMessageParams{
			ThreadID: threadID,
			Text:     "制定一个计划",
			ActionID: "00000000-0000-0000-0000-000000000911",
		}); err != nil {
			t.Fatalf("SendMessage failed: %v", err)
		}

		var gotTurn harness.Turn
		select {
		case gotTurn = <-turnStarted:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for turn to start")
		}
		defer close(releaseTurn)

		if gotTurn.InteractionModeNow == nil {
			t.Fatal("InteractionModeNow = nil, want non-nil")
		}
		if got := gotTurn.InteractionModeNow(); got != "plan" {
			t.Fatalf("InteractionModeNow() before approval = %q, want plan", got)
		}
		if !strings.Contains(gotTurn.Prompt, "exit_plan_mode") {
			t.Fatalf("plan prompt should mention exit_plan_mode, got %q", gotTurn.Prompt)
		}
		if !backend.PlanExitUsable(threadID) {
			t.Fatal("PlanExitUsable = false, want true")
		}

		type exitRes struct {
			status   mcp.PlanExitStatus
			feedback string
			err      error
		}
		resCh := make(chan exitRes, 1)
		planBody := "# 计划\n1. 修改代码\n2. 补齐测试"
		go func() {
			status, feedback, err := backend.ExitPlanMode(ctx, threadID, planBody)
			resCh <- exitRes{status: status, feedback: feedback, err: err}
		}()

		var req wire.RemoteRequest
		select {
		case change := <-changedCh:
			if len(change.Requests) != 1 {
				t.Fatalf("expected 1 pending request, got %d", len(change.Requests))
			}
			req = change.Requests[0]
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for requests.changed")
		}
		if req.Kind != string(harness.RequestKindPlan) {
			t.Fatalf("request kind = %q, want %q", req.Kind, harness.RequestKindPlan)
		}
		if req.Detail == nil || *req.Detail != planBody {
			t.Fatalf("request detail = %v, want %q", req.Detail, planBody)
		}

		allow := "allow"
		if _, err := backend.RespondRequest(ctx, wire.RequestsRespondParams{
			ThreadID:  threadID,
			TurnID:    req.TurnID,
			RunID:     req.RunID,
			RequestID: req.RequestID,
			OptionID:  &allow,
		}); err != nil {
			t.Fatalf("RespondRequest failed: %v", err)
		}

		select {
		case res := <-resCh:
			if res.err != nil || res.status != mcp.PlanExitApproved || res.feedback != "" {
				t.Fatalf("ExitPlanMode = (%q, %q, %v), want (%q, \"\", nil)", res.status, res.feedback, res.err, mcp.PlanExitApproved)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for ExitPlanMode")
		}

		if got := backend.TurnInteractionMode(threadID); got != "build" {
			t.Fatalf("TurnInteractionMode = %q, want build", got)
		}
		if got := gotTurn.InteractionModeNow(); got != "build" {
			t.Fatalf("turn.InteractionModeNow() = %q, want build", got)
		}
		if backend.PlanExitUsable(threadID) {
			t.Fatal("PlanExitUsable after approval = true, want false")
		}
	})

	t.Run("rejected returns feedback and stays in plan", func(t *testing.T) {
		hub := NewStreamHub(StreamHubOptions{Interval: 5 * time.Millisecond})
		t.Cleanup(hub.Close)
		backend := NewMemoryBackend(hub)
		t.Cleanup(func() { backend.Close() })

		ctx := context.Background()
		threadID := "00000000-0000-0000-0000-000000000902"
		backend.AddThread(wire.ThreadSummary{
			ID:              threadID,
			Title:           "Vibe Plan Rejected",
			Provider:        "vibe",
			InteractionMode: "plan",
		}, nil)

		turnStarted := make(chan struct{}, 1)
		releaseTurn := make(chan struct{})
		h := &planExitTestHarness{
			hostTools:        true,
			confirmsDelivery: true,
			mockHarness: mockHarness{
				kind: "vibe",
				runFunc: func(_ context.Context, _ harness.Turn, _ func(harness.Event)) error {
					turnStarted <- struct{}{}
					<-releaseTurn
					return nil
				},
			},
		}
		backend.SetHarness(h, "/workspace", harness.ModeAgent)

		conn := newMockStreamConn()
		changedCh := make(chan wire.RequestsChangedParams, 10)
		conn.notifyFn = func(method string, params any) error {
			if method == "requests.changed" {
				if p, ok := params.(wire.RequestsChangedParams); ok {
					changedCh <- p
				}
			}
			return nil
		}
		if _, err := backend.Subscribe(ctx, conn, wire.SubscribeParams{ThreadID: threadID}); err != nil {
			t.Fatalf("Subscribe failed: %v", err)
		}
		if _, err := backend.SendMessage(ctx, wire.SendMessageParams{
			ThreadID: threadID,
			Text:     "制定一个计划",
			ActionID: "00000000-0000-0000-0000-000000000912",
		}); err != nil {
			t.Fatalf("SendMessage failed: %v", err)
		}

		select {
		case <-turnStarted:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for turn to start")
		}
		defer close(releaseTurn)

		type exitRes struct {
			status   mcp.PlanExitStatus
			feedback string
			err      error
		}
		resCh := make(chan exitRes, 1)
		go func() {
			status, feedback, err := backend.ExitPlanMode(ctx, threadID, "# 初稿")
			resCh <- exitRes{status: status, feedback: feedback, err: err}
		}()

		var req wire.RemoteRequest
		select {
		case change := <-changedCh:
			if len(change.Requests) != 1 {
				t.Fatalf("expected 1 pending request, got %d", len(change.Requests))
			}
			req = change.Requests[0]
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for requests.changed")
		}

		deny := "deny"
		if _, err := backend.RespondRequest(ctx, wire.RequestsRespondParams{
			ThreadID:  threadID,
			TurnID:    req.TurnID,
			RunID:     req.RunID,
			RequestID: req.RequestID,
			OptionID:  &deny,
			Answers:   json.RawMessage(`{"feedback":["  请先补测试  "]}`),
		}); err != nil {
			t.Fatalf("RespondRequest failed: %v", err)
		}

		select {
		case res := <-resCh:
			if res.err != nil || res.status != mcp.PlanExitRejected || res.feedback != "请先补测试" {
				t.Fatalf("ExitPlanMode = (%q, %q, %v), want (%q, %q, nil)", res.status, res.feedback, res.err, mcp.PlanExitRejected, "请先补测试")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for ExitPlanMode")
		}

		if got := backend.TurnInteractionMode(threadID); got != "plan" {
			t.Fatalf("TurnInteractionMode = %q, want plan", got)
		}
		if !backend.PlanExitUsable(threadID) {
			t.Fatal("PlanExitUsable after rejection = false, want true")
		}
	})

	t.Run("claude does not use host plan exit", func(t *testing.T) {
		hub := NewStreamHub(StreamHubOptions{Interval: 5 * time.Millisecond})
		t.Cleanup(hub.Close)
		backend := NewMemoryBackend(hub)
		t.Cleanup(func() { backend.Close() })

		ctx := context.Background()
		threadID := "00000000-0000-0000-0000-000000000903"
		backend.AddThread(wire.ThreadSummary{
			ID:              threadID,
			Title:           "Claude Plan",
			Provider:        "claude",
			InteractionMode: "plan",
		}, nil)

		turnStarted := make(chan harness.Turn, 1)
		releaseTurn := make(chan struct{})
		h := &planExitTestHarness{
			hostTools: true,
			mockHarness: mockHarness{
				kind: "claude",
				runFunc: func(_ context.Context, turn harness.Turn, _ func(harness.Event)) error {
					turnStarted <- turn
					<-releaseTurn
					return nil
				},
			},
		}
		backend.SetHarness(h, "/workspace", harness.ModeAgent)

		if _, err := backend.SendMessage(ctx, wire.SendMessageParams{
			ThreadID: threadID,
			Text:     "制定计划",
			ActionID: "00000000-0000-0000-0000-000000000913",
		}); err != nil {
			t.Fatalf("SendMessage failed: %v", err)
		}

		var gotTurn harness.Turn
		select {
		case gotTurn = <-turnStarted:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for turn to start")
		}
		defer close(releaseTurn)

		if backend.PlanExitUsable(threadID) {
			t.Fatal("PlanExitUsable for claude = true, want false")
		}
		if strings.Contains(gotTurn.Prompt, "exit_plan_mode") {
			t.Fatalf("claude plan prompt should not mention exit_plan_mode, got %q", gotTurn.Prompt)
		}
	})
}

func startPlanExitTestTurn(t *testing.T, threadID, actionID string) (*MemoryBackend, chan wire.RequestsChangedParams, func()) {
	t.Helper()
	hub := NewStreamHub(StreamHubOptions{Interval: 5 * time.Millisecond})
	t.Cleanup(hub.Close)
	backend := NewMemoryBackend(hub)
	t.Cleanup(func() { backend.Close() })

	ctx := context.Background()
	backend.AddThread(wire.ThreadSummary{
		ID:              threadID,
		Title:           "Vibe Plan Pending",
		Provider:        "vibe",
		InteractionMode: "plan",
	}, nil)

	turnStarted := make(chan struct{}, 1)
	releaseTurn := make(chan struct{})
	h := &planExitTestHarness{
		hostTools:        true,
		confirmsDelivery: true,
		mockHarness: mockHarness{
			kind: "vibe",
			runFunc: func(_ context.Context, _ harness.Turn, _ func(harness.Event)) error {
				turnStarted <- struct{}{}
				<-releaseTurn
				return nil
			},
		},
	}
	backend.SetHarness(h, "/workspace", harness.ModeAgent)

	conn := newMockStreamConn()
	changedCh := make(chan wire.RequestsChangedParams, 10)
	conn.notifyFn = func(method string, params any) error {
		if method == "requests.changed" {
			if p, ok := params.(wire.RequestsChangedParams); ok {
				changedCh <- p
			}
		}
		return nil
	}
	if _, err := backend.Subscribe(ctx, conn, wire.SubscribeParams{ThreadID: threadID}); err != nil {
		t.Fatalf("Subscribe failed: %v", err)
	}
	if _, err := backend.SendMessage(ctx, wire.SendMessageParams{
		ThreadID: threadID,
		Text:     "制定一个计划",
		ActionID: actionID,
	}); err != nil {
		t.Fatalf("SendMessage failed: %v", err)
	}

	select {
	case <-turnStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for turn to start")
	}
	var closeOnce bool
	return backend, changedCh, func() {
		if !closeOnce {
			closeOnce = true
			close(releaseTurn)
		}
	}
}

func TestExitPlanModePendingThenApproved(t *testing.T) {
	type exitRes struct {
		status   mcp.PlanExitStatus
		feedback string
		err      error
	}

	t.Run("pending then approved reuses single card", func(t *testing.T) {
		origSlice := planExitWaitSlice
		planExitWaitSlice = 30 * time.Millisecond
		t.Cleanup(func() { planExitWaitSlice = origSlice })

		ctx := context.Background()
		threadID := "00000000-0000-0000-0000-000000000921"
		backend, changedCh, endTurn := startPlanExitTestTurn(t, threadID, "00000000-0000-0000-0000-000000000931")
		defer endTurn()

		planBody := "# 分段计划\n1. 先等一会\n2. 再批准"
		status, feedback, err := backend.ExitPlanMode(ctx, threadID, planBody)
		if err != nil || status != mcp.PlanExitPending || feedback != "" {
			t.Fatalf("first ExitPlanMode = (%q, %q, %v), want (%q, \"\", nil)", status, feedback, err, mcp.PlanExitPending)
		}

		var req wire.RemoteRequest
		select {
		case change := <-changedCh:
			if len(change.Requests) != 1 {
				t.Fatalf("expected 1 pending request, got %d", len(change.Requests))
			}
			req = change.Requests[0]
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for requests.changed")
		}
		if req.Kind != string(harness.RequestKindPlan) {
			t.Fatalf("request kind = %q, want %q", req.Kind, harness.RequestKindPlan)
		}

		planExitWaitSlice = 2 * time.Second
		resCh := make(chan exitRes, 1)
		go func() {
			st, fb, e := backend.ExitPlanMode(ctx, threadID, "  "+planBody+"\n")
			resCh <- exitRes{status: st, feedback: fb, err: e}
		}()

		select {
		case extra := <-changedCh:
			t.Fatalf("second ExitPlanMode with same plan should not emit new card, got %+v", extra)
		case <-time.After(50 * time.Millisecond):
		}

		backend.mu.Lock()
		pendingCount := len(backend.threads[threadID].pending)
		backend.mu.Unlock()
		if pendingCount != 1 {
			t.Fatalf("pending card count = %d, want 1", pendingCount)
		}

		allow := "allow"
		if _, err := backend.RespondRequest(ctx, wire.RequestsRespondParams{
			ThreadID:  threadID,
			TurnID:    req.TurnID,
			RunID:     req.RunID,
			RequestID: req.RequestID,
			OptionID:  &allow,
		}); err != nil {
			t.Fatalf("RespondRequest failed: %v", err)
		}

		select {
		case res := <-resCh:
			if res.err != nil || res.status != mcp.PlanExitApproved || res.feedback != "" {
				t.Fatalf("second ExitPlanMode = (%q, %q, %v), want (%q, \"\", nil)", res.status, res.feedback, res.err, mcp.PlanExitApproved)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for second ExitPlanMode")
		}

		if got := backend.TurnInteractionMode(threadID); got != "build" {
			t.Fatalf("TurnInteractionMode = %q, want build", got)
		}
		if backend.PlanExitUsable(threadID) {
			t.Fatal("PlanExitUsable after approval = true, want false")
		}
	})

	t.Run("canceled request ctx keeps pending card", func(t *testing.T) {
		origSlice := planExitWaitSlice
		planExitWaitSlice = 2 * time.Second
		t.Cleanup(func() { planExitWaitSlice = origSlice })

		ctx := context.Background()
		threadID := "00000000-0000-0000-0000-000000000922"
		backend, changedCh, endTurn := startPlanExitTestTurn(t, threadID, "00000000-0000-0000-0000-000000000932")
		defer endTurn()

		planBody := "# 取消请求上下文后卡片仍在"
		reqCtx, reqCancel := context.WithCancel(ctx)
		resCh1 := make(chan exitRes, 1)
		go func() {
			st, fb, e := backend.ExitPlanMode(reqCtx, threadID, planBody)
			resCh1 <- exitRes{status: st, feedback: fb, err: e}
		}()

		var req wire.RemoteRequest
		select {
		case change := <-changedCh:
			if len(change.Requests) != 1 {
				t.Fatalf("expected 1 pending request, got %d", len(change.Requests))
			}
			req = change.Requests[0]
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for requests.changed")
		}

		reqCancel()
		select {
		case res := <-resCh1:
			if res.err != nil || res.status != mcp.PlanExitPending || res.feedback != "" {
				t.Fatalf("canceled ExitPlanMode = (%q, %q, %v), want (%q, \"\", nil)", res.status, res.feedback, res.err, mcp.PlanExitPending)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for canceled ExitPlanMode")
		}

		select {
		case extra := <-changedCh:
			t.Fatalf("request ctx cancellation should not withdraw card, got %+v", extra)
		case <-time.After(50 * time.Millisecond):
		}

		backend.mu.Lock()
		pending := backend.threads[threadID].pending
		stillPresent := pending[req.RequestID] != nil
		pendingCount := len(pending)
		backend.mu.Unlock()
		if !stillPresent || pendingCount != 1 {
			t.Fatalf("pending card missing after request ctx cancel: present=%v count=%d", stillPresent, pendingCount)
		}

		resCh2 := make(chan exitRes, 1)
		go func() {
			st, fb, e := backend.ExitPlanMode(ctx, threadID, planBody)
			resCh2 <- exitRes{status: st, feedback: fb, err: e}
		}()

		allow := "allow"
		if _, err := backend.RespondRequest(ctx, wire.RequestsRespondParams{
			ThreadID:  threadID,
			TurnID:    req.TurnID,
			RunID:     req.RunID,
			RequestID: req.RequestID,
			OptionID:  &allow,
		}); err != nil {
			t.Fatalf("RespondRequest failed: %v", err)
		}

		select {
		case res := <-resCh2:
			if res.err != nil || res.status != mcp.PlanExitApproved || res.feedback != "" {
				t.Fatalf("follow-up ExitPlanMode = (%q, %q, %v), want (%q, \"\", nil)", res.status, res.feedback, res.err, mcp.PlanExitApproved)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for follow-up ExitPlanMode")
		}
	})

	t.Run("approved between calls still returns approved", func(t *testing.T) {
		origSlice := planExitWaitSlice
		planExitWaitSlice = 30 * time.Millisecond
		t.Cleanup(func() { planExitWaitSlice = origSlice })

		ctx := context.Background()
		threadID := "00000000-0000-0000-0000-000000000923"
		backend, changedCh, endTurn := startPlanExitTestTurn(t, threadID, "00000000-0000-0000-0000-000000000933")
		defer endTurn()

		planBody := "# 间隙批准"
		status, _, err := backend.ExitPlanMode(ctx, threadID, planBody)
		if err != nil || status != mcp.PlanExitPending {
			t.Fatalf("first ExitPlanMode = (%q, %v), want (%q, nil)", status, err, mcp.PlanExitPending)
		}

		var req wire.RemoteRequest
		select {
		case change := <-changedCh:
			if len(change.Requests) != 1 {
				t.Fatalf("expected 1 pending request, got %d", len(change.Requests))
			}
			req = change.Requests[0]
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for requests.changed")
		}

		allow := "allow"
		if _, err := backend.RespondRequest(ctx, wire.RequestsRespondParams{
			ThreadID:  threadID,
			TurnID:    req.TurnID,
			RunID:     req.RunID,
			RequestID: req.RequestID,
			OptionID:  &allow,
		}); err != nil {
			t.Fatalf("RespondRequest failed: %v", err)
		}

		if !backend.PlanExitUsable(threadID) {
			t.Fatal("PlanExitUsable = false while approved result not yet consumed, want true")
		}

		planExitWaitSlice = 2 * time.Second
		status, feedback, err := backend.ExitPlanMode(ctx, threadID, planBody)
		if err != nil || status != mcp.PlanExitApproved || feedback != "" {
			t.Fatalf("second ExitPlanMode = (%q, %q, %v), want (%q, \"\", nil)", status, feedback, err, mcp.PlanExitApproved)
		}
		if backend.PlanExitUsable(threadID) {
			t.Fatal("PlanExitUsable after consuming approved result = true, want false")
		}
	})

	t.Run("turn end cancels pending plan exit", func(t *testing.T) {
		origSlice := planExitWaitSlice
		planExitWaitSlice = 30 * time.Millisecond
		t.Cleanup(func() { planExitWaitSlice = origSlice })

		ctx := context.Background()
		threadID := "00000000-0000-0000-0000-000000000924"
		backend, changedCh, endTurn := startPlanExitTestTurn(t, threadID, "00000000-0000-0000-0000-000000000934")

		status, _, err := backend.ExitPlanMode(ctx, threadID, "# 轮次结束清理")
		if err != nil || status != mcp.PlanExitPending {
			t.Fatalf("first ExitPlanMode = (%q, %v), want (%q, nil)", status, err, mcp.PlanExitPending)
		}
		select {
		case change := <-changedCh:
			if len(change.Requests) != 1 {
				t.Fatalf("expected 1 pending request, got %d", len(change.Requests))
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for requests.changed")
		}

		endTurn()

		deadline := time.After(2 * time.Second)
		for {
			select {
			case change := <-changedCh:
				if len(change.Requests) == 0 {
					backend.mu.Lock()
					_, exists := backend.planExits[threadID]
					backend.mu.Unlock()
					if exists {
						t.Fatal("planExits entry still exists after turn end")
					}
					return
				}
			case <-deadline:
				t.Fatal("timed out waiting for pending plan request cleanup on turn end")
			}
		}
	})
}
