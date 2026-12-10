package mcodeui

import (
	"fmt"
	"testing"
	"time"
)

func spanTestTime(sec int) string {
	return time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC).Add(time.Duration(sec) * time.Second).Format(time.RFC3339Nano)
}

// TestTurnSpanIndexMatchesScan 验证索引查询与逐条扫描的 turnSpanForMessage 结果一致，
// 覆盖：TurnID 回合、仅 TurnIndex 回合、TurnIndex<0、权威区间、权威 end 早于 start、时间戳解析失败、回合交错。
func TestTurnSpanIndexMatchesScan(t *testing.T) {
	msgs := []Message{
		// TurnID 回合：权威区间有效
		{ID: "a1", Role: "user", TurnID: "A", TurnIndex: 1, CreatedAt: spanTestTime(10), TurnStartedAt: spanTestTime(5), TurnCompletedAt: spanTestTime(50)},
		{ID: "a2", Role: "assistant", TurnID: "A", TurnIndex: 1, CreatedAt: spanTestTime(20)},
		// 仅 TurnIndex 回合（无权威时间，走回退）；与上面交错
		{ID: "i1", Role: "user", TurnIndex: 2, CreatedAt: spanTestTime(30)},
		{ID: "a3", Role: "assistant", TurnID: "A", TurnIndex: 1, CreatedAt: spanTestTime(40)},
		{ID: "i2", Role: "assistant", TurnIndex: 2, CreatedAt: spanTestTime(60)},
		{ID: "i0", Role: "user", TurnIndex: 2, CreatedAt: spanTestTime(25)},
		// 权威 end 早于 start：回退到消息时间
		{ID: "b1", Role: "user", TurnID: "B", TurnIndex: 3, CreatedAt: spanTestTime(100), TurnStartedAt: spanTestTime(90), TurnCompletedAt: spanTestTime(80)},
		{ID: "b2", Role: "assistant", TurnID: "B", TurnIndex: 3, CreatedAt: spanTestTime(110)},
		// 时间戳解析失败 + 只有 start 没有 end
		{ID: "c1", Role: "user", TurnID: "C", TurnIndex: 4, CreatedAt: "bad", TurnStartedAt: "bad", TurnCompletedAt: "bad"},
		{ID: "c2", Role: "assistant", TurnID: "C", TurnIndex: 4, CreatedAt: spanTestTime(120), TurnStartedAt: spanTestTime(115)},
		// 权威 start/end 分散在不同消息上
		{ID: "d1", Role: "user", TurnID: "D", TurnIndex: 5, CreatedAt: spanTestTime(130)},
		{ID: "d2", Role: "assistant", TurnID: "D", TurnIndex: 5, CreatedAt: spanTestTime(140), TurnStartedAt: spanTestTime(128), TurnCompletedAt: spanTestTime(150)},
		{ID: "d3", Role: "assistant", TurnID: "D", TurnIndex: 5, TurnStartedAt: spanTestTime(1), TurnCompletedAt: spanTestTime(2)},
		// 没有 user 消息的回合：start 为零
		{ID: "e1", Role: "assistant", TurnID: "E", TurnIndex: 6, CreatedAt: spanTestTime(160)},
		// TurnIndex<0 且无 TurnID：永远是零值
		{ID: "n1", Role: "assistant", TurnIndex: -1, CreatedAt: spanTestTime(170)},
		// TurnIndex 相同但带 TurnID 的消息，不得并入仅 TurnIndex 的回合
		{ID: "x1", Role: "assistant", TurnID: "X", TurnIndex: 2, CreatedAt: spanTestTime(900)},
	}
	idx := newTurnSpanIndex(msgs)
	targets := append([]Message(nil), msgs...)
	// 目标不一定在消息列表里：未知 TurnID、未知 TurnIndex
	targets = append(targets, Message{ID: "z1", TurnID: "nope", TurnIndex: 1}, Message{ID: "z2", TurnIndex: 99})
	for _, m := range targets {
		wantS, wantE := turnSpanForMessage(msgs, m)
		gotS, gotE := idx.lookup(m)
		if !wantS.Equal(gotS) || !wantE.Equal(gotE) {
			t.Errorf("%s: 索引 (%v, %v) 与扫描 (%v, %v) 不一致", m.ID, gotS, gotE, wantS, wantE)
		}
	}
	// 空索引不 panic，返回零值
	if s, e := newTurnSpanIndex(nil).lookup(Message{TurnID: "A"}); !s.IsZero() || !e.IsZero() {
		t.Errorf("空索引应返回零值: %v %v", s, e)
	}
}

// BenchmarkApplyTurnWorkFoldLongThread 约 3000 条消息、500 个回合，度量长会话切换时的整体折叠耗时。
func BenchmarkApplyTurnWorkFoldLongThread(b *testing.B) {
	var msgs []Message
	for turn := 1; turn <= 500; turn++ {
		base := turn * 100
		msgs = append(msgs,
			Message{ID: fmt.Sprintf("u%d", turn), Role: "user", Text: "请处理", TurnIndex: turn, CreatedAt: spanTestTime(base), IsFinal: true},
			Message{ID: fmt.Sprintf("r%d", turn), Role: "assistant", Kind: "reasoning", Text: "思考", TurnIndex: turn, CreatedAt: spanTestTime(base + 1)},
		)
		for k := 0; k < 3; k++ {
			msgs = append(msgs, Message{ID: fmt.Sprintf("t%d-%d", turn, k), Role: "tool", Text: fmt.Sprintf(`Bash {"command":"echo %d"}`, k), TurnIndex: turn, ToolStatus: "completed", CreatedAt: spanTestTime(base + 2 + k)})
		}
		msgs = append(msgs, Message{ID: fmt.Sprintf("a%d", turn), Role: "assistant", Kind: "text", Text: "完成", TurnIndex: turn, CreatedAt: spanTestTime(base + 10), IsFinal: true})
	}
	s := &chatState{threads: []Thread{{ID: "t1"}}, messages: msgs}
	items := buildTimelineItems(msgs)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		applyTurnWorkFold(s, "t1", items)
	}
}
