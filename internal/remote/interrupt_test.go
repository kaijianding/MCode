package remote

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mcode/internal/harness"
	"mcode/internal/remote/wire"
	"mcode/internal/store"
)

type blockingInterruptHarness struct {
	startedCh chan struct{}
}

func (h *blockingInterruptHarness) Kind() harness.Kind {
	return "mock"
}

func (h *blockingInterruptHarness) Run(ctx context.Context, turn harness.Turn, emit func(harness.Event)) error {
	emit(harness.Event{
		Type: harness.EventText,
		Text: "Hello, partial text before interrupt.",
	})
	if h.startedCh != nil {
		select {
		case h.startedCh <- struct{}{}:
		default:
		}
	}
	<-ctx.Done()
	return ctx.Err()
}

func TestMemoryBackend_Interrupt(t *testing.T) {
	ctx := context.Background()
	hub := NewStreamHub(StreamHubOptions{Interval: 10 * time.Millisecond})
	defer hub.Close()

	backend := NewMemoryBackend(hub)
	defer backend.Close()

	startedCh := make(chan struct{}, 1)
	mockH := &blockingInterruptHarness{startedCh: startedCh}
	backend.SetHarness(mockH, "/tmp", harness.ModeAgent)

	threadID := "00000000-0000-0000-0000-000000000001"
	backend.AddThread(wire.ThreadSummary{ID: threadID, Title: "Test Interrupt Thread"}, nil)

	// 1. SendMessage 返回非空 TurnID
	sendRes, err := backend.SendMessage(ctx, wire.SendMessageParams{
		ThreadID: threadID,
		Text:     "执行一个长任务",
		ActionID: "00000000-0000-0000-0000-000000000010",
	})
	if err != nil {
		t.Fatalf("SendMessage failed: %v", err)
	}
	if sendRes.TurnID == nil || *sendRes.TurnID == "" {
		t.Fatalf("expected non-empty TurnID in SendMessageResult, got: %+v", sendRes.TurnID)
	}
	activeTurnID := *sendRes.TurnID

	// 等待 harness 启动并输出第一段文本
	select {
	case <-startedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for harness to start")
	}

	// 2. 用错误的 turnID 调用 Interrupt 得到 -32013
	wrongTurnID := "00000000-0000-0000-0000-000000000099"
	_, err = backend.Interrupt(ctx, wire.InterruptParams{
		ThreadID: threadID,
		TurnID:   wrongTurnID,
	})
	if err == nil {
		t.Fatal("expected error for mismatched turnID, got nil")
	}
	var rpcErr *wire.RPCError
	if !errors.As(err, &rpcErr) {
		t.Fatalf("expected *wire.RPCError, got: %T (%v)", err, err)
	}
	if rpcErr.Code != wire.ErrCodeTurnMismatch {
		t.Fatalf("expected ErrCodeTurnMismatch (%d), got: %d", wire.ErrCodeTurnMismatch, rpcErr.Code)
	}

	// 3. 用正确的 turnID 调用得到 stopping，之后线程在 5 秒内变为空闲（用 waitThreadIdle）
	stopRes, err := backend.Interrupt(ctx, wire.InterruptParams{
		ThreadID: threadID,
		TurnID:   activeTurnID,
	})
	if err != nil {
		t.Fatalf("Interrupt with activeTurnID failed: %v", err)
	}
	if stopRes.State != wire.InterruptStateStopping {
		t.Fatalf("expected state %q, got: %q", wire.InterruptStateStopping, stopRes.State)
	}
	if stopRes.ThreadID != threadID || stopRes.TurnID != activeTurnID {
		t.Fatalf("unexpected stopRes: %+v", stopRes)
	}

	// 线程应变为空闲
	summary := waitThreadIdle(t, backend, ctx, threadID)
	if summary.IsRunning {
		t.Errorf("expected thread IsRunning to be false, got true")
	}

	// 已输出的那段 text 仍在历史中，且历史中没有错误消息
	hist, err := backend.ThreadHistory(ctx, wire.HistoryParams{ThreadID: threadID})
	if err != nil {
		t.Fatalf("ThreadHistory failed: %v", err)
	}
	var foundText bool
	for _, m := range hist.Messages {
		if strings.Contains(m.Text, "Hello, partial text before interrupt.") {
			foundText = true
		}
		if m.Kind != nil && *m.Kind == "error" {
			t.Errorf("expected no error message in history, found: %+v", m)
		}
		if strings.HasPrefix(m.Text, "出错：") {
			t.Errorf("expected no error prefix message, found: %s", m.Text)
		}
	}
	if !foundText {
		t.Error("expected emitted text to be preserved in thread history")
	}

	// 4. 再次调用 Interrupt 得到 already_stopped
	againRes, err := backend.Interrupt(ctx, wire.InterruptParams{
		ThreadID: threadID,
		TurnID:   activeTurnID,
	})
	if err != nil {
		t.Fatalf("second Interrupt call failed: %v", err)
	}
	if againRes.State != wire.InterruptStateAlreadyStopped {
		t.Fatalf("expected state %q, got: %q", wire.InterruptStateAlreadyStopped, againRes.State)
	}

	// 5. InterruptCurrent 能中断一轮新的运行
	newSendRes, err := backend.SendMessage(ctx, wire.SendMessageParams{
		ThreadID: threadID,
		Text:     "第二轮任务",
		ActionID: "00000000-0000-0000-0000-000000000011",
	})
	if err != nil {
		t.Fatalf("second SendMessage failed: %v", err)
	}
	select {
	case <-startedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for second harness run to start")
	}

	currentRes, err := backend.InterruptCurrent(ctx, threadID)
	if err != nil {
		t.Fatalf("InterruptCurrent failed: %v", err)
	}
	if currentRes.State != wire.InterruptStateStopping {
		t.Fatalf("expected InterruptCurrent state %q, got: %q", wire.InterruptStateStopping, currentRes.State)
	}
	if newSendRes.TurnID != nil && currentRes.TurnID != *newSendRes.TurnID {
		t.Errorf("expected InterruptCurrent turnID %s, got: %s", *newSendRes.TurnID, currentRes.TurnID)
	}

	waitThreadIdle(t, backend, ctx, threadID)

	// 对空闲线程调用 InterruptCurrent 得到 already_stopped
	idleRes, err := backend.InterruptCurrent(ctx, threadID)
	if err != nil {
		t.Fatalf("InterruptCurrent on idle thread failed: %v", err)
	}
	if idleRes.State != wire.InterruptStateAlreadyStopped {
		t.Fatalf("expected already_stopped, got: %q", idleRes.State)
	}
}

type ignoreCancelInterruptHarness struct {
	startedCh chan struct{}
	headText  string
	tailText  string
}

func (h *ignoreCancelInterruptHarness) Kind() harness.Kind {
	return "mock"
}

func (h *ignoreCancelInterruptHarness) Run(ctx context.Context, turn harness.Turn, emit func(harness.Event)) error {
	emit(harness.Event{Type: harness.EventText, Text: h.headText})
	emit(harness.Event{Type: harness.EventText, Text: h.tailText})
	if h.startedCh != nil {
		select {
		case h.startedCh <- struct{}{}:
		default:
		}
	}
	// 模拟子代理底层卡住且忽略取消信号，迫使 8s 看门狗强制收尾。
	<-time.After(300 * time.Millisecond)
	return nil
}

func TestMemoryBackend_ForceInterruptMaterializesBufferedText(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenTestPath(filepath.Join(t.TempDir(), "force_interrupt.db"))
	if err != nil {
		t.Fatalf("OpenTestPath failed: %v", err)
	}
	defer st.Close()

	now := time.Now().UTC()
	const projectID = "00000000-0000-0000-0000-000000000021"
	const threadID = "00000000-0000-0000-0000-000000000022"
	if err := st.UpsertProject(ctx, store.Project{
		ID: projectID, Name: "test", Path: t.TempDir(), CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("UpsertProject failed: %v", err)
	}
	if err := st.CreateThread(ctx, store.Thread{
		ID: threadID, ProjectID: projectID, Title: "force interrupt", Provider: "mock", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("CreateThread failed: %v", err)
	}

	hub := NewStreamHub(StreamHubOptions{Interval: 10 * time.Millisecond})
	defer hub.Close()

	backend := NewMemoryBackend(hub)
	defer backend.Close()
	if err := backend.AttachStore(ctx, st); err != nil {
		t.Fatalf("AttachStore failed: %v", err)
	}
	backend.mu.Lock()
	backend.interruptWatchdogTimeout = 50 * time.Millisecond
	backend.mu.Unlock()

	startedCh := make(chan struct{}, 1)
	const tail = "TAIL_BEFORE_FORCE_STOP"
	mockH := &ignoreCancelInterruptHarness{
		startedCh: startedCh,
		headText:  strings.Repeat("A", 300),
		tailText:  tail,
	}
	backend.SetHarness(mockH, "/tmp", harness.ModeAgent)

	if _, err := backend.SendMessage(ctx, wire.SendMessageParams{
		ThreadID: threadID,
		Text:     "触发强杀",
		ActionID: "00000000-0000-0000-0000-000000000023",
	}); err != nil {
		t.Fatalf("SendMessage failed: %v", err)
	}
	select {
	case <-startedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for harness to start")
	}

	if _, err := backend.InterruptCurrent(ctx, threadID); err != nil {
		t.Fatalf("InterruptCurrent failed: %v", err)
	}
	waitThreadIdle(t, backend, ctx, threadID)

	backend.mu.Lock()
	td := backend.threads[threadID]
	var histOp chan struct{}
	if td != nil {
		histOp = td.historyOp
	}
	backend.mu.Unlock()
	if histOp != nil {
		<-histOp
	}

	hist, err := backend.ThreadHistory(ctx, wire.HistoryParams{ThreadID: threadID})
	if err != nil {
		t.Fatalf("ThreadHistory failed: %v", err)
	}
	foundHist := false
	for _, m := range hist.Messages {
		if strings.Contains(m.Text, tail) {
			foundHist = true
			break
		}
	}
	if !foundHist {
		t.Fatalf("ThreadHistory 缺少强制收尾前的尾部缓冲文本 %q: %+v", tail, hist.Messages)
	}

	dbMsgs, _, err := st.ListMessages(ctx, threadID, 0, 50)
	if err != nil {
		t.Fatalf("ListMessages failed: %v", err)
	}
	foundDB := false
	for _, m := range dbMsgs {
		if strings.Contains(m.Text, tail) {
			foundDB = true
			break
		}
	}
	if !foundDB {
		t.Fatalf("数据库持久化缺少强制收尾前的尾部缓冲文本 %q: %+v", tail, dbMsgs)
	}
}
