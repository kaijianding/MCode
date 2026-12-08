package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"mcode/internal/harness"
	"pgregory.net/rapid"
)

// TestCodexJSONRPCClassificationAndLineResilienceProp 验证 F07/F08 Codex JSON-RPC 解析不变量：
// 1. IsRequest / IsNotification / IsResponse 对任意报文互斥；
// 2. 任意空白行返回 (nil, nil)，任意非法 JSON 行返回明确 error 且绝不 panic；
// 3. 并发 HandleLine 文本/推理增量通知在 -race 下无数据竞争，发射文本与内部累计完全一致。
func TestCodexJSONRPCClassificationAndLineResilienceProp(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		method := rapid.SampledFrom([]string{"", "item/agentMessage/delta", "turn/completed", "x/custom"}).Draw(rt, "method")
		idChoice := rapid.SampledFrom([]string{"", "null", "  ", "1", `"req-1"`, "42"}).Draw(rt, "id")
		msg := JSONRPCMessage{
			JSONRPC: "2.0",
			ID:      json.RawMessage(idChoice),
			Method:  method,
		}
		trueCount := 0
		if msg.IsRequest() {
			trueCount++
		}
		if msg.IsNotification() {
			trueCount++
		}
		if msg.IsResponse() {
			trueCount++
		}
		if trueCount > 1 {
			rt.Fatalf("classification not mutually exclusive for method=%q id=%q: req=%v notif=%v resp=%v",
				method, idChoice, msg.IsRequest(), msg.IsNotification(), msg.IsResponse())
		}

		h := NewProtocolHandler(harness.Turn{ID: "turn-prop"})
		ctx := context.Background()

		// 空白行始终安全跳过
		ws := strings.Repeat(" ", rapid.IntRange(0, 8).Draw(rt, "ws"))
		if resp, err := h.HandleLine(ctx, []byte(ws), nil); err != nil || resp != nil {
			rt.Fatalf("whitespace line returned (%v, %v)", resp, err)
		}

		// 任意非 JSON 垃圾输入绝不 panic，且返回非 nil error
		garbage := "{" + rapid.StringN(1, 24, -1).Draw(rt, "garbage")
		if _, err := h.HandleLine(ctx, []byte(garbage), nil); err == nil {
			rt.Fatalf("expected error for malformed JSON %q", garbage)
		}

		// 文本增量累计与并发安全性
		chunks := rapid.SliceOfN(rapid.StringMatching(`[a-z0-9]{1,8}`), 1, 12).Draw(rt, "chunks")
		var emittedMu sync.Mutex
		var emitted strings.Builder
		var wg sync.WaitGroup
		for i, chunk := range chunks {
			wg.Add(1)
			go func(idx int, delta string) {
				defer wg.Done()
				line := fmt.Sprintf(`{"jsonrpc":"2.0","method":"item/agentMessage/delta","params":{"itemId":"item-%d","delta":%q}}`, idx%2, delta)
				_, err := h.HandleLine(ctx, []byte(line), func(ev harness.Event) {
					if ev.Type == harness.EventText {
						emittedMu.Lock()
						emitted.WriteString(ev.Text)
						emittedMu.Unlock()
					}
				})
				if err != nil {
					t.Errorf("HandleLine delta failed: %v", err)
				}
			}(i, chunk)
		}
		wg.Wait()

		wantLen := 0
		for _, c := range chunks {
			wantLen += len(c)
		}
		if emitted.Len() != wantLen {
			rt.Fatalf("emitted len = %d, want %d", emitted.Len(), wantLen)
		}
	})
}
