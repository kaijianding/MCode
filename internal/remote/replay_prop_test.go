package remote

import (
	"fmt"
	"testing"
	"time"

	"mcode/internal/remote/wire"
	"pgregory.net/rapid"
)

// TestStreamHubReplayAndCursorInvariantsProp 验证 F08 断线重连游标与重放缓冲区不变量：
// 1. 同一 run 连续 Publish+Flush 产生严格连续递增序号 1..N；
// 2. 非法游标（after < 0、after > curSeq、错配 runID、空 runID）绝不误判为可增量续传；
// 3. after == curSeq 返回 ok=true 且零重放条目；
// 4. 在未超出 journal 容量上限时，after ∈ [0, curSeq) 返回严格连续的 [after+1 .. curSeq]，且重放结果对调用方篡改隔离。
func TestStreamHubReplayAndCursorInvariantsProp(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		hub := NewStreamHub(StreamHubOptions{Interval: time.Hour})
		defer hub.Close()

		threadID := "t-replay"
		runID := hub.BeginRun(threadID)
		liveConn := &propLocalConn{isLocal: true}
		initRun, initSeq := hub.Subscribe(liveConn, threadID)
		if initRun != runID || initSeq != 0 {
			rt.Fatalf("initial subscribe got (%q, %d), want (%q, 0)", initRun, initSeq, runID)
		}

		n := rapid.IntRange(1, 15).Draw(rt, "flushes")
		for i := 1; i <= n; i++ {
			msg := wire.ThreadMessage{
				ID:   fmt.Sprintf("m-%d", i),
				Text: rapid.StringMatching(`[a-z]{1,16}`).Draw(rt, fmt.Sprintf("txt%d", i)),
			}
			hub.Publish(threadID, []wire.ThreadMessage{msg}, nil, wire.ThreadSummary{ID: threadID, IsRunning: true})
			hub.Flush(threadID)
		}

		reconn := &propLocalConn{isLocal: false}

		// 错误游标必须拒绝增量续传
		for _, badCase := range []struct {
			rid   string
			after int
		}{
			{"", 0},
			{"wrong-run-id", 0},
			{runID, -1},
			{runID, n + 1},
		} {
			if _, _, replay, ok := hub.SubscribeFrom(reconn, threadID, badCase.rid, badCase.after); ok || replay != nil {
				rt.Fatalf("expected ok=false for bad cursor %+v, got ok=%v replay=%d", badCase, ok, len(replay))
			}
		}

		// 已对齐水位返回 ok=true, replay=nil
		_, seqEq, replayEq, okEq := hub.SubscribeFrom(reconn, threadID, runID, n)
		if !okEq || replayEq != nil || seqEq != n {
			rt.Fatalf("at-head SubscribeFrom got (seq=%d, len=%d, ok=%v)", seqEq, len(replayEq), okEq)
		}

		// 合法历史游标返回连续严格递增子序列，且外部篡改不影响第二次重放
		after := rapid.IntRange(0, n-1).Draw(rt, "after")
		gotRun, gotSeq, replay, ok := hub.SubscribeFrom(reconn, threadID, runID, after)
		if !ok || gotRun != runID || gotSeq != n {
			rt.Fatalf("valid SubscribeFrom(after=%d) failed: run=%q seq=%d ok=%v", after, gotRun, gotSeq, ok)
		}
		if len(replay) != n-after {
			rt.Fatalf("replay len = %d, want %d", len(replay), n-after)
		}
		for i, ev := range replay {
			wantSeq := after + 1 + i
			if ev.Sequence != wantSeq {
				rt.Fatalf("replay[%d].Sequence = %d, want %d", i, ev.Sequence, wantSeq)
			}
		}
		if len(replay[0].Payload.Messages) > 0 {
			origText := replay[0].Payload.Messages[0].Text
			replay[0].Payload.Messages[0].Text = "MUTATED"
			_, _, replay2, ok2 := hub.SubscribeFrom(reconn, threadID, runID, after)
			if !ok2 || len(replay2) == 0 || replay2[0].Payload.Messages[0].Text != origText {
				rt.Fatalf("journal leaked slice mutation to caller")
			}
		}

		// 新 BeginRun 立刻清空旧 run 游标连续性
		nextRun := hub.BeginRun(threadID)
		if nextRun == runID {
			rt.Fatalf("BeginRun reused old runID %q", runID)
		}
		if _, _, _, okOld := hub.SubscribeFrom(reconn, threadID, runID, n); okOld {
			rt.Fatalf("old runID still accepted after BeginRun")
		}
	})
}
