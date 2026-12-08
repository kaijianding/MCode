package remote

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"mcode/internal/harness"
	"mcode/internal/remote/wire"
	"pgregory.net/rapid"
)

type propLocalConn struct {
	mu      sync.Mutex
	events  []wire.ThreadEvent
	isLocal bool
}

func (c *propLocalConn) Info() ClientInfo                         { return ClientInfo{Authenticated: true} }
func (c *propLocalConn) MarkAuthenticated(deviceID, label string) {}
func (c *propLocalConn) Close() error                             { return nil }
func (c *propLocalConn) IsDirectLocal() bool                      { return c.isLocal }
func (c *propLocalConn) Notify(method string, params any) error {
	if method != "threads.event" {
		return nil
	}
	ev, ok := params.(wire.ThreadEvent)
	if !ok {
		return nil
	}
	c.mu.Lock()
	c.events = append(c.events, ev)
	c.mu.Unlock()
	return nil
}

type propRawRemoteConn struct {
	mu     sync.Mutex
	frames [][]byte
	events []wire.ThreadEvent
}

func (c *propRawRemoteConn) Info() ClientInfo                         { return ClientInfo{Authenticated: true} }
func (c *propRawRemoteConn) MarkAuthenticated(deviceID, label string) {}
func (c *propRawRemoteConn) Close() error                             { return nil }
func (c *propRawRemoteConn) Notify(method string, params any) error {
	raw, err := json.Marshal(rpcNotification{JSONRPC: "2.0", Method: method, Params: params})
	if err != nil {
		return err
	}
	return c.NotifyRaw(raw)
}
func (c *propRawRemoteConn) NotifyRaw(frame []byte) error {
	var msg struct {
		Method string           `json:"method"`
		Params wire.ThreadEvent `json:"params"`
	}
	if err := json.Unmarshal(frame, &msg); err != nil {
		return err
	}
	c.mu.Lock()
	c.frames = append(c.frames, append([]byte(nil), frame...))
	c.events = append(c.events, msg.Params)
	c.mu.Unlock()
	return nil
}

// TestThreadSummaryEqualMatchesReflectProp 验证手写零反射 threadSummaryEqual 与 reflect.DeepEqual 完全等价。
func TestThreadSummaryEqualMatchesReflectProp(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		genOptStr := func() *string {
			if rapid.Bool().Draw(t, "hasStr") {
				s := rapid.StringN(0, 16, -1).Draw(t, "str")
				return &s
			}
			return nil
		}
		mk := func() wire.ThreadSummary {
			return wire.ThreadSummary{
				ID:                  rapid.StringN(1, 8, -1).Draw(t, "id"),
				ProjectID:           rapid.StringN(0, 8, -1).Draw(t, "proj"),
				Title:               rapid.StringN(0, 12, -1).Draw(t, "title"),
				Provider:            rapid.SampledFrom([]string{"claude", "codex", "mcode"}).Draw(t, "prov"),
				Model:               genOptStr(),
				Effort:              genOptStr(),
				Account:             rapid.StringN(0, 8, -1).Draw(t, "acct"),
				IsRunning:           rapid.Bool().Draw(t, "run"),
				IsArchived:          rapid.Bool().Draw(t, "arch"),
				IsPinned:            rapid.Bool().Draw(t, "pin"),
				IsDormant:           rapid.Bool().Draw(t, "dorm"),
				HasUnread:           rapid.Bool().Draw(t, "unread"),
				Attention:           rapid.StringN(0, 6, -1).Draw(t, "attn"),
				LastActivityText:    genOptStr(),
				LastErrorText:       rapid.StringN(0, 12, -1).Draw(t, "err"),
				Section:             rapid.StringN(0, 6, -1).Draw(t, "sec"),
				OrderKey:            rapid.StringN(0, 6, -1).Draw(t, "ord"),
				UpdatedAt:           rapid.StringN(0, 8, -1).Draw(t, "upd"),
				LastUserMessageAt:   genOptStr(),
				LastStatus:          genOptStr(),
				HasPendingRequest:   rapid.Bool().Draw(t, "pend"),
				TaskID:              genOptStr(),
				GoalID:              genOptStr(),
				RuntimeMode:         rapid.StringN(0, 6, -1).Draw(t, "rm"),
				InteractionMode:     rapid.StringN(0, 6, -1).Draw(t, "im"),
				Persona:             rapid.StringN(0, 6, -1).Draw(t, "per"),
				ContextUsedTokens:   rapid.Int64Range(0, 100000).Draw(t, "cu"),
				ContextWindow:       rapid.Int64Range(0, 200000).Draw(t, "cw"),
				AIDurationMs:        rapid.Int64Range(0, 10000).Draw(t, "aid"),
				TotalDurationMs:     rapid.Int64Range(0, 10000).Draw(t, "td"),
				LastTurnCostUSD:     rapid.Float64Range(0, 10).Draw(t, "cost"),
				UsageInputTokens:    rapid.Int64Range(0, 100000).Draw(t, "ui"),
				UsageCachedTokens:   rapid.Int64Range(0, 100000).Draw(t, "uc"),
				FastMode:            rapid.Bool().Draw(t, "fast"),
				SpeedTier:           genOptStr(),
				WorktreeRequested:   rapid.Bool().Draw(t, "wt"),
				SwarmEnabled:        rapid.Bool().Draw(t, "se"),
				SwarmPairID:         genOptStr(),
				SwarmBeeTiers:       rapid.StringN(0, 6, -1).Draw(t, "sbt"),
				SwarmMode:           rapid.StringN(0, 6, -1).Draw(t, "sm"),
				SwarmBeesProvider:   genOptStr(),
				SwarmBeesModel:      genOptStr(),
				SwarmBeesEffort:     genOptStr(),
				SwarmBeesAccount:    genOptStr(),
				IsProvisional:       rapid.Bool().Draw(t, "provflag"),
				ParentThreadID:      genOptStr(),
				IsHelper:            rapid.Bool().Draw(t, "helper"),
				IsSteward:           rapid.Bool().Draw(t, "steward"),
				ForkedFromThreadID:  genOptStr(),
				ForkedFromMessageID: genOptStr(),
				SwarmBusy:           rapid.Bool().Draw(t, "sb"),
				BackgroundTasks:     rapid.IntRange(0, 5).Draw(t, "bg"),
				MCPDisabled:         rapid.SliceOfN(rapid.StringN(1, 6, -1), 0, 3).Draw(t, "mcp"),
				AgentSessionID:      rapid.StringN(0, 8, -1).Draw(t, "asid"),
			}
		}
		a := mk()
		b := a
		if rapid.Bool().Draw(t, "same") {
			// 深拷贝指针验证不同地址同值返回 true
			if a.Model != nil {
				v := *a.Model
				b.Model = &v
			}
			b.MCPDisabled = append([]string(nil), a.MCPDisabled...)
		} else {
			b = mk()
		}
		got := threadSummaryEqual(a, b)
		want := reflect.DeepEqual(a, b)
		if got != want {
			t.Fatalf("threadSummaryEqual = %v, want %v (reflect.DeepEqual)", got, want)
		}
	})
}

// TestStreamBufferAndDirectDeliveryOracleProp 验证流式文本缓冲、Retract 裁剪、以及本地直连与远程 WS 帧发送的逐字节等价性。
func TestStreamBufferAndDirectDeliveryOracleProp(t *testing.T) {
	t.Parallel()
	workDir := t.TempDir()
	hub := NewStreamHub(StreamHubOptions{Interval: time.Hour})
	defer hub.Close()
	backend := NewMemoryBackend(hub)
	defer backend.Close()

	type propOp struct {
		kind string // "text", "reason", "retract", "flush"
		arg  string
	}
	var (
		runMu    sync.Mutex
		runByTID = make(map[string]struct {
			ops []propOp
		})
	)
	backend.SetHarness(&mockHarness{runFunc: func(ctx context.Context, turn harness.Turn, emit func(harness.Event)) error {
		runMu.Lock()
		spec := runByTID[turn.ThreadID]
		runMu.Unlock()
		for _, o := range spec.ops {
			switch o.kind {
			case "text":
				emit(harness.Event{Type: harness.EventText, Text: o.arg})
			case "reason":
				emit(harness.Event{Type: harness.EventReasoning, Text: o.arg})
			case "retract":
				emit(harness.Event{Type: harness.EventTextRetract, Text: o.arg})
			case "flush":
				hub.Flush(turn.ThreadID)
			}
		}
		return nil
	}}, workDir, harness.ModeAgent)

	iter := 0
	rapid.Check(t, func(rt *rapid.T) {
		iter++
		threadID := fmt.Sprintf("00000000-0000-0000-0000-%012d", iter)
		backend.AddThread(wire.ThreadSummary{ID: threadID}, nil)

		localC := &propLocalConn{isLocal: true}
		remoteC := &propRawRemoteConn{}
		hub.Subscribe(localC, threadID)
		hub.Subscribe(remoteC, threadID)
		defer func() {
			hub.Unsubscribe(localC, threadID)
			hub.Unsubscribe(remoteC, threadID)
		}()

		nOps := rapid.IntRange(5, 40).Draw(rt, "nOps")
		ops := make([]propOp, nOps)
		for i := range ops {
			k := rapid.SampledFrom([]string{"text", "text", "text", "reason", "retract", "flush"}).Draw(rt, "opKind")
			var arg string
			switch k {
			case "text", "reason":
				arg = rapid.StringMatching(`[a-zA-Z0-9 \n]{1,40}`).Draw(rt, "chunk")
			case "retract":
				arg = rapid.StringMatching(`[a-zA-Z0-9 ]{1,12}`).Draw(rt, "retract")
			}
			ops[i] = propOp{kind: k, arg: arg}
		}

		var refText, refReason string
		for _, o := range ops {
			switch o.kind {
			case "text":
				cleaned := withoutEmDashes(o.arg)
				if refText == "" {
					if isBlankDelta(cleaned) {
						continue
					}
					cleaned = strings.TrimLeft(cleaned, "\r\n")
				}
				refText += cleaned
			case "reason":
				refReason += o.arg
			case "retract":
				retracted := withoutEmDashes(o.arg)
				if rest, ok := strings.CutSuffix(refText, retracted); ok {
					if isBlankDelta(rest) {
						refText = ""
					} else {
						refText = rest
					}
				} else if strings.HasSuffix(retracted, refText) {
					refText = ""
				}
			}
		}

		runMu.Lock()
		runByTID[threadID] = struct{ ops []propOp }{ops: ops}
		runMu.Unlock()

		if _, err := backend.SendMessage(context.Background(), wire.SendMessageParams{
			ThreadID: threadID,
			Text:     "go",
			ActionID: newUUID(),
		}); err != nil {
			rt.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			th, err := backend.GetThread(context.Background(), threadID)
			if err == nil && !th.IsRunning {
				break
			}
			time.Sleep(time.Millisecond)
		}

		page, err := backend.ThreadHistory(context.Background(), wire.HistoryParams{ThreadID: threadID})
		if err != nil {
			rt.Fatal(err)
		}
		var gotText, gotReason string
		for _, m := range page.Messages {
			if m.Role != "assistant" || m.Kind == nil {
				continue
			}
			switch *m.Kind {
			case "assistant", "text":
				gotText += m.Text
			case "thinking", "reasoning":
				gotReason += m.Text
			}
		}
		if gotText != refText {
			rt.Fatalf("assistant text mismatch: got %q, want %q", gotText, refText)
		}
		if gotReason != refReason {
			rt.Fatalf("reasoning text mismatch: got %q, want %q", gotReason, refReason)
		}

		// 验证本地直连与远程 WS 收到完全相同数量的帧与序列号
		localC.mu.Lock()
		remoteC.mu.Lock()
		defer localC.mu.Unlock()
		defer remoteC.mu.Unlock()
		if len(localC.events) != len(remoteC.events) {
			rt.Fatalf("event count mismatch: local=%d remote=%d", len(localC.events), len(remoteC.events))
		}
		for i := range localC.events {
			if localC.events[i].Sequence != remoteC.events[i].Sequence || localC.events[i].Kind != remoteC.events[i].Kind {
				rt.Fatalf("frame %d mismatch: local=%+v remote=%+v", i, localC.events[i], remoteC.events[i])
			}
		}
	})
}
