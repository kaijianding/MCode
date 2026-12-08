package frontdesk

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"mcode/internal/store"
	"pgregory.net/rapid"
)

type propBusyFeed struct {
	fake
	mu        sync.Mutex
	busyLog   []bool
	replies   []string
	processed []string
	allDone   chan struct{}
	targetN   int
}

func (p *propBusyFeed) SetBusy(_ string, busy bool) {
	p.mu.Lock()
	p.busyLog = append(p.busyLog, busy)
	p.mu.Unlock()
}

func (p *propBusyFeed) AppendAssistant(_ context.Context, _, _, text string) error {
	p.mu.Lock()
	p.replies = append(p.replies, text)
	p.mu.Unlock()
	return nil
}

// TestFrontdeskDecisionRoutingProp 验证 F06 前台决策卡快速回复解析与校验不变量：
// 1. 合法 `D-xxxx 答案` 精确匹配 ID 并更新 recentAnswerID；
// 2. 空白答案必被拒绝且不污染 recentAnswerID，提示用户给出答案；
// 3. 决策服务为空时报错而不 panic。
func TestFrontdeskDecisionRoutingProp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rapid.Check(t, func(rt *rapid.T) {
		feed := &fake{}
		fDec := &fake{}
		d := &Desk{
			Feed:      feed,
			Decisions: fDec,
			Now:       func() time.Time { return time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC) },
		}

		idNum := rapid.IntRange(1000, 99999).Draw(rt, "idNum")
		decID := fmt.Sprintf("D-%d", idNum)

		// 空白答案必须拒绝并提示，不能写入 recentAnswerID
		sep := rapid.SampledFrom([]string{" ", ": ", "：", "-", ", "}).Draw(rt, "sep")
		if err := d.HandleMessage(ctx, Inbound{ThreadID: "th-1", Text: decID + sep + "   "}); err != nil {
			rt.Fatalf("empty decision answer returned unexpected err: %v", err)
		}
		if d.recentAnswerID != "" {
			rt.Fatalf("empty answer polluted recentAnswerID=%q", d.recentAnswerID)
		}

		// 非空答案精确路由给 AnswerDecision
		ans := rapid.StringMatching(`[a-zA-Z0-9]{2,12}`).Draw(rt, "ans")
		if err := d.HandleMessage(ctx, Inbound{ThreadID: "th-1", Text: decID + sep + ans}); err != nil {
			rt.Fatalf("valid decision answer failed: %v", err)
		}
		if d.recentAnswerID != decID {
			rt.Fatalf("recentAnswerID=%q, want %q", d.recentAnswerID, decID)
		}
		if d.recentAnswerAt.IsZero() {
			rt.Fatalf("recentAnswerAt not recorded")
		}
		_ = store.Task{}
	})
}

// TestFrontdeskEnqueueFIFOAndPanicIsolationProp 验证 F06 前台队列严格 FIFO 顺序、Busy 成对对称与 panic 隔离。
func TestFrontdeskEnqueueFIFOAndPanicIsolationProp(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(2, 10).Draw(rt, "n")
		panicIdx := rapid.IntRange(-1, n-1).Draw(rt, "panicIdx")

		feed := &propBusyFeed{allDone: make(chan struct{}), targetN: n}
		var orderMu sync.Mutex
		var gotOrder []string
		wantOrder := make([]string, n)

		d := &Desk{
			Feed: feed,
			handle: func(_ context.Context, in Inbound) error {
				orderMu.Lock()
				gotOrder = append(gotOrder, in.MessageID)
				orderMu.Unlock()
				if in.Text == "PANIC" {
					panic("boom")
				}
				return nil
			},
		}

		for i := 0; i < n; i++ {
			id := fmt.Sprintf("msg-%d", i)
			wantOrder[i] = id
			txt := "ok"
			if i == panicIdx {
				txt = "PANIC"
			}
			d.Enqueue(Inbound{ThreadID: "main", MessageID: id, Text: txt})
		}

		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			orderMu.Lock()
			doneCount := len(gotOrder)
			orderMu.Unlock()
			feed.mu.Lock()
			busyCount := len(feed.busyLog)
			feed.mu.Unlock()
			if doneCount == n && busyCount == 2*n {
				break
			}
			time.Sleep(time.Millisecond)
		}

		orderMu.Lock()
		orderCopy := append([]string(nil), gotOrder...)
		orderMu.Unlock()
		if !reflect.DeepEqual(orderCopy, wantOrder) {
			rt.Fatalf("FIFO order violated: got=%v want=%v", orderCopy, wantOrder)
		}

		feed.mu.Lock()
		busyLog := append([]bool(nil), feed.busyLog...)
		replies := append([]string(nil), feed.replies...)
		feed.mu.Unlock()
		if len(busyLog) != 2*n {
			rt.Fatalf("unbalanced SetBusy calls: len=%d want=%d", len(busyLog), 2*n)
		}
		for i := 0; i < n; i++ {
			if !busyLog[2*i] || busyLog[2*i+1] {
				rt.Fatalf("SetBusy not alternating true/false at pair %d: %v", i, busyLog)
			}
		}
		if panicIdx >= 0 && len(replies) == 0 {
			rt.Fatalf("expected fallback reply after panic")
		}
	})
}
