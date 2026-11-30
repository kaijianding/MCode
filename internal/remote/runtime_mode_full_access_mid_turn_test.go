package remote

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"mcode/internal/harness"
	"mcode/internal/remote/wire"
	"mcode/internal/testenv"
)

func TestRuntimeModeFullAccessMidTurn_ReleasesPendingAndAllowsSubsequent(t *testing.T) {
	testenv.TempHome(t)

	hub := NewStreamHub(StreamHubOptions{Interval: 5 * time.Millisecond})
	defer hub.Close()
	backend := NewMemoryBackend(hub)
	defer backend.Close()

	ctx := context.Background()
	threadID := "00000000-0000-0000-0000-00000000fa01"
	backend.AddThread(wire.ThreadSummary{
		ID:          threadID,
		Title:       "MidTurn FullAccess Thread",
		RuntimeMode: string(harness.ModeAuto),
	}, nil)

	firstStarted := make(chan struct{})
	secondReady := make(chan struct{})
	subsequentDone := make(chan struct{})
	releaseTurn := make(chan struct{})

	var (
		firstDec     harness.Decision
		firstErr     error
		subsequentOK = true
		subsequentMu = make(chan struct{}, 1)
	)
	subsequentMu <- struct{}{}

	backend.SetHarness(&mockHarness{
		runFunc: func(runCtx context.Context, turn harness.Turn, emit func(harness.Event)) error {
			close(firstStarted)
			firstDec, firstErr = turn.Approver.Approve(runCtx, harness.ApprovalRequest{
				ToolID:   "call_midturn_1",
				ToolName: "Bash",
				Kind:     harness.RequestKindCommand,
				Input:    json.RawMessage(`{"command":"go test ./internal/remote"}`),
				Summary:  "go test ./internal/remote",
			})
			<-secondReady

			// 切到 fullAccess 后新到的各类普通非敏感审批应直接放行、不入 pending
			for _, req := range []harness.ApprovalRequest{
				{
					ToolID:   "call_midturn_2",
					ToolName: "Bash",
					Kind:     harness.RequestKindCommand,
					Input:    json.RawMessage(`{"command":"echo ok"}`),
				},
				{
					ToolID:   "call_midturn_3",
					ToolName: "Edit",
					Kind:     harness.RequestKindFileChange,
					Input:    json.RawMessage(`{"file_path":"/workspace/a.go"}`),
				},
				{
					ToolID:   "call_midturn_4",
					ToolName: "custom_tool",
					Kind:     harness.RequestKindTool,
				},
				{
					ToolID:   "call_midturn_5",
					ToolName: "git_commit",
					Kind:     harness.RequestKindCommit,
				},
				{
					ToolID:   "call_midturn_6",
					ToolName: "request_permissions",
					Kind:     harness.RequestKindPermissions,
				},
			} {
				dec, err := turn.Approver.Approve(runCtx, req)
				if err != nil || dec != harness.DecisionAllow {
					<-subsequentMu
					subsequentOK = false
					subsequentMu <- struct{}{}
				}
			}

			close(subsequentDone)
			<-releaseTurn
			return nil
		},
	}, "/workspace", harness.ModeAuto)

	conn := newMockStreamConn()
	changedCh := make(chan wire.RequestsChangedParams, 16)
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
		Text:     "轮内切换全权限",
		ActionID: newUUID(),
	}); err != nil {
		t.Fatalf("SendMessage failed: %v", err)
	}
	<-firstStarted

	// (a) 等待第一条普通审批进入 pending 并推送给前端
	select {
	case first := <-changedCh:
		if len(first.Requests) != 1 {
			t.Fatalf("expected 1 pending request, got %d", len(first.Requests))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial pending request")
	}

	// 轮内切到 fullAccess
	modeFull := string(harness.ModeFullAccess)
	upRes, err := backend.UpdateThread(ctx, wire.ThreadUpdateParams{
		ThreadID:    threadID,
		RuntimeMode: &modeFull,
	})
	if err != nil {
		t.Fatalf("UpdateThread failed: %v", err)
	}
	if upRes.Thread.RuntimeMode != string(harness.ModeFullAccess) {
		t.Fatalf("RuntimeMode = %q, want %q", upRes.Thread.RuntimeMode, harness.ModeFullAccess)
	}
	if upRes.Thread.HasPendingRequest {
		t.Fatalf("expected HasPendingRequest false after UpdateThread, got true")
	}

	listAfter, err := backend.ListRequests(ctx, threadID)
	if err != nil {
		t.Fatalf("ListRequests failed: %v", err)
	}
	if len(listAfter.Requests) != 0 {
		t.Fatalf("expected pending cleared after UpdateThread, got %d", len(listAfter.Requests))
	}

	// 卡片应像用户点击允许一样通过 requests.changed 消失
	select {
	case cleared := <-changedCh:
		if len(cleared.Requests) != 0 {
			t.Fatalf("expected empty requests.changed after UpdateThread, got %d", len(cleared.Requests))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for cleared requests.changed")
	}

	// (b) 切到 fullAccess 后继续发普通工具审批：应直接 Allow，不产生 pending/requests.changed
	close(secondReady)
	select {
	case <-subsequentDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for subsequent approvals")
	}
	select {
	case extra := <-changedCh:
		t.Fatalf("unexpected requests.changed after fullAccess switch: %+v", extra.Requests)
	default:
	}

	if listNow, err := backend.ListRequests(ctx, threadID); err != nil || len(listNow.Requests) != 0 {
		t.Fatalf("expected no pending requests for subsequent ordinary approvals, err=%v len=%d", err, len(listNow.Requests))
	}

	close(releaseTurn)
	waitThreadIdle(t, backend, ctx, threadID)

	if firstErr != nil || firstDec != harness.DecisionAllow {
		t.Fatalf("first approval got (%v, %v), want (Allow, nil)", firstDec, firstErr)
	}
	<-subsequentMu
	if !subsequentOK {
		t.Fatal("expected all subsequent ordinary requests in fullAccess to return DecisionAllow")
	}
}

func TestRuntimeModeFullAccessMidTurn_QuestionSensitiveAndPlanStayPending(t *testing.T) {
	testenv.TempHome(t)

	cases := []struct {
		name      string
		setupMode harness.PermissionMode
		midTurn   bool
		req       harness.ApprovalRequest
		respond   func(t *testing.T, b *MemoryBackend, threadID string, req wire.RemoteRequest)
	}{
		{
			name:      "已挂起的提问卡在切到fullAccess后仍等待用户",
			setupMode: harness.ModeAuto,
			midTurn:   true,
			req: harness.ApprovalRequest{
				ToolName:  "AskUserQuestion",
				Kind:      harness.RequestKindQuestion,
				Questions: []harness.Question{{ID: "q1", Prompt: "继续吗？"}},
			},
			respond: func(t *testing.T, b *MemoryBackend, threadID string, req wire.RemoteRequest) {
				t.Helper()
				if _, err := b.RespondRequest(context.Background(), wire.RequestsRespondParams{
					ThreadID:  threadID,
					RunID:     req.RunID,
					RequestID: req.RequestID,
					Answers:   json.RawMessage(`{"q1":["继续"]}`),
				}); err != nil {
					t.Fatalf("RespondRequest question failed: %v", err)
				}
			},
		},
		{
			name:      "fullAccess下新到的提问卡仍挂起",
			setupMode: harness.ModeFullAccess,
			req: harness.ApprovalRequest{
				ToolName:  "AskUserQuestion",
				Kind:      harness.RequestKindQuestion,
				Questions: []harness.Question{{ID: "q1", Prompt: "选哪一项？"}},
			},
			respond: func(t *testing.T, b *MemoryBackend, threadID string, req wire.RemoteRequest) {
				t.Helper()
				if _, err := b.RespondRequest(context.Background(), wire.RequestsRespondParams{
					ThreadID:  threadID,
					RunID:     req.RunID,
					RequestID: req.RequestID,
					Answers:   json.RawMessage(`{"q1":["A"]}`),
				}); err != nil {
					t.Fatalf("RespondRequest question failed: %v", err)
				}
			},
		},
		{
			name:      "已挂起的敏感请求在切到fullAccess后仍等待用户",
			setupMode: harness.ModeAuto,
			midTurn:   true,
			req: harness.ApprovalRequest{
				ToolID:    "call_sens_1",
				ToolName:  "read_file",
				Kind:      harness.RequestKindTool,
				Sensitive: "credential",
				Input:     json.RawMessage(`{"file_path":"~/.ssh/id_rsa"}`),
			},
			respond: func(t *testing.T, b *MemoryBackend, threadID string, req wire.RemoteRequest) {
				t.Helper()
				allow := "allow"
				if _, err := b.RespondRequest(context.Background(), wire.RequestsRespondParams{
					ThreadID:  threadID,
					RunID:     req.RunID,
					RequestID: req.RequestID,
					OptionID:  &allow,
				}); err != nil {
					t.Fatalf("RespondRequest sensitive failed: %v", err)
				}
			},
		},
		{
			name:      "fullAccess下新到的敏感请求仍挂起",
			setupMode: harness.ModeFullAccess,
			req: harness.ApprovalRequest{
				ToolID:    "call_sens_2",
				ToolName:  "Bash",
				Kind:      harness.RequestKindCommand,
				Sensitive: "controlPlane",
				Input:     json.RawMessage(`{"command":"cat ~/.ssh/id_rsa"}`),
			},
			respond: func(t *testing.T, b *MemoryBackend, threadID string, req wire.RemoteRequest) {
				t.Helper()
				allow := "allow"
				if _, err := b.RespondRequest(context.Background(), wire.RequestsRespondParams{
					ThreadID:  threadID,
					RunID:     req.RunID,
					RequestID: req.RequestID,
					OptionID:  &allow,
				}); err != nil {
					t.Fatalf("RespondRequest sensitive failed: %v", err)
				}
			},
		},
		{
			name:      "fullAccess下计划审批仍等待用户",
			setupMode: harness.ModeFullAccess,
			req: harness.ApprovalRequest{
				ToolName: "ExitPlanMode",
				Kind:     harness.RequestKindPlan,
				Plan:     "1. 改代码",
			},
			respond: func(t *testing.T, b *MemoryBackend, threadID string, req wire.RemoteRequest) {
				t.Helper()
				allow := "allow"
				if _, err := b.RespondRequest(context.Background(), wire.RequestsRespondParams{
					ThreadID:  threadID,
					RunID:     req.RunID,
					RequestID: req.RequestID,
					OptionID:  &allow,
				}); err != nil {
					t.Fatalf("RespondRequest plan failed: %v", err)
				}
			},
		},
	}

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hub := NewStreamHub(StreamHubOptions{Interval: 5 * time.Millisecond})
			defer hub.Close()
			backend := NewMemoryBackend(hub)
			defer backend.Close()

			ctx := context.Background()
			threadID := newUUID()
			_ = i
			backend.AddThread(wire.ThreadSummary{
				ID:          threadID,
				Title:       tc.name,
				RuntimeMode: string(tc.setupMode),
			}, nil)

			var gotResp harness.ApprovalResponse
			var gotErr error
			backend.SetHarness(&mockHarness{
				runFunc: func(runCtx context.Context, turn harness.Turn, emit func(harness.Event)) error {
					gotResp, gotErr = turn.Approver.(harness.Interactor).Interact(runCtx, tc.req)
					return nil
				},
			}, "/workspace", tc.setupMode)

			conn := newMockStreamConn()
			changedCh := make(chan wire.RequestsChangedParams, 8)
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
				Text:     "触发请求",
				ActionID: newUUID(),
			}); err != nil {
				t.Fatalf("SendMessage failed: %v", err)
			}

			var first wire.RequestsChangedParams
			select {
			case first = <-changedCh:
			case <-time.After(2 * time.Second):
				t.Fatal("timed out waiting for pending request")
			}
			if len(first.Requests) != 1 {
				t.Fatalf("expected 1 pending request, got %d", len(first.Requests))
			}

			if tc.midTurn {
				modeFull := string(harness.ModeFullAccess)
				upRes, err := backend.UpdateThread(ctx, wire.ThreadUpdateParams{
					ThreadID:    threadID,
					RuntimeMode: &modeFull,
				})
				if err != nil {
					t.Fatalf("UpdateThread failed: %v", err)
				}
				if !upRes.Thread.HasPendingRequest {
					t.Fatal("expected HasPendingRequest to stay true")
				}
			}

			listNow, err := backend.ListRequests(ctx, threadID)
			if err != nil {
				t.Fatalf("ListRequests failed: %v", err)
			}
			if len(listNow.Requests) != 1 {
				t.Fatalf("expected request to remain pending, got %d", len(listNow.Requests))
			}

			tc.respond(t, backend, threadID, listNow.Requests[0])
			waitThreadIdle(t, backend, ctx, threadID)

			if gotErr != nil || gotResp.Decision != harness.DecisionAllow {
				t.Fatalf("expected DecisionAllow after user response, got (%+v, %v)", gotResp, gotErr)
			}
		})
	}
}

func TestRuntimeModeFullAccessMidTurn_DeliveryConfirmRelease(t *testing.T) {
	testenv.TempHome(t)

	hub := NewStreamHub(StreamHubOptions{Interval: 5 * time.Millisecond})
	defer hub.Close()
	backend := NewMemoryBackend(hub)
	defer backend.Close()

	ctx := context.Background()
	threadID := "00000000-0000-0000-0000-00000000fa02"
	backend.AddThread(wire.ThreadSummary{
		ID:          threadID,
		Title:       "Delivery Confirm MidTurn",
		RuntimeMode: string(harness.ModeAuto),
	}, nil)

	reqSent := harness.ApprovalRequest{
		ToolID:   "call_delivery_mid_1",
		ToolName: "bash",
		Kind:     harness.RequestKindCommand,
		Input:    json.RawMessage(`{"command":"go build ./..."}`),
		Summary:  "go build ./...",
	}

	var dec harness.Decision
	var approveErr error
	backend.SetHarness(&fakeDeliveryHarness{
		confirmsDelivery: true,
		runFn: func(runCtx context.Context, turn harness.Turn, emit func(harness.Event)) error {
			dec, approveErr = turn.Approver.Approve(runCtx, reqSent)
			if dec == harness.DecisionAllow {
				harness.AckDelivery(turn.Approver, reqSent, nil)
			}
			return nil
		},
	}, "/workspace", harness.ModeAuto)

	conn := newMockStreamConn()
	changedCh := make(chan wire.RequestsChangedParams, 8)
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
		Text:     "带送达确认的轮内切换",
		ActionID: newUUID(),
	}); err != nil {
		t.Fatalf("SendMessage failed: %v", err)
	}

	select {
	case first := <-changedCh:
		if len(first.Requests) != 1 {
			t.Fatalf("expected 1 pending request, got %d", len(first.Requests))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for pending request")
	}

	modeFull := string(harness.ModeFullAccess)
	upRes, err := backend.UpdateThread(ctx, wire.ThreadUpdateParams{
		ThreadID:    threadID,
		RuntimeMode: &modeFull,
	})
	if err != nil {
		t.Fatalf("UpdateThread failed: %v", err)
	}
	if upRes.Thread.HasPendingRequest {
		t.Fatal("expected HasPendingRequest false after delivery confirm")
	}

	listAfter, err := backend.ListRequests(ctx, threadID)
	if err != nil {
		t.Fatalf("ListRequests failed: %v", err)
	}
	if len(listAfter.Requests) != 0 {
		t.Fatalf("expected 0 pending requests after delivery confirm, got %d", len(listAfter.Requests))
	}

	waitThreadIdle(t, backend, ctx, threadID)
	if approveErr != nil || dec != harness.DecisionAllow {
		t.Fatalf("expected (Allow, nil), got (%v, %v)", dec, approveErr)
	}
}

func TestRuntimeModeFullAccessMidTurn_HardLockBoundaryPreserved(t *testing.T) {
	testenv.TempHome(t)

	hub := NewStreamHub(StreamHubOptions{Interval: 5 * time.Millisecond})
	defer hub.Close()
	backend := NewMemoryBackend(hub)
	defer backend.Close()

	threadID := "00000000-0000-0000-0000-00000000fa03"
	backend.AddThread(wire.ThreadSummary{
		ID:          threadID,
		Title:       "HardLock FullAccess",
		RuntimeMode: string(harness.ModeFullAccess),
	}, nil)

	backend.mu.Lock()
	td := backend.threads[threadID]
	td.runTurnID = "turn-hardlock"
	td.sessionEpoch = 1
	backend.mu.Unlock()

	approver := &hardLockApprover{
		inner: &threadApprover{
			b:            backend,
			threadID:     threadID,
			turnID:       "turn-hardlock",
			sessionEpoch: 1,
		},
		b:          backend,
		threadID:   threadID,
		hardLocked: true,
	}

	resp, err := approver.Interact(context.Background(), commandRequest("gh pr merge 12"))
	if err != nil {
		t.Fatalf("Interact failed: %v", err)
	}
	if resp.Decision != harness.DecisionDeny || !resp.AutoDenied {
		t.Fatalf("expected hardLock to auto-deny even in fullAccess, got %+v", resp)
	}
}
