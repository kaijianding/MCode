package frontdesk

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"mcode/internal/agent/llm"
	"mcode/internal/store"
)

type residentMemory struct {
	committingMemory
	hits     []MemoryHit
	resident int
	searches int
}

func (m *residentMemory) Resident(context.Context, string) ([]MemoryHit, error) {
	m.resident++
	return m.hits, nil
}
func (m *residentMemory) Search(context.Context, string, string, int) ([]MemoryHit, error) {
	m.searches++
	return nil, nil
}

func TestSnapshotSplitsStableSystem(t *testing.T) {
	now := time.Date(2026, 12, 4, 9, 30, 15, 0, time.UTC)
	f := &fake{tasks: []store.Task{{ID: "T-1", Status: "todo", Title: "第一个"}}}
	mem := &residentMemory{hits: []MemoryHit{{ID: "m1", Content: "偏好"}}}
	s := &scripted{replies: []*llm.Response{response(), response()}, texts: []string{"好", "好"}}
	d := Desk{Client: s, Tasks: f, Feed: f, Memory: mem, Now: func() time.Time { return now }}
	if err := d.HandleMessage(context.Background(), Inbound{Text: "一"}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	f.tasks = []store.Task{{ID: "T-2", Status: "doing", Title: "另一个"}}
	if err := d.HandleMessage(context.Background(), Inbound{Text: "二"}); err != nil {
		t.Fatal(err)
	}
	if len(s.requests) != 2 || s.requests[0].System != s.requests[1].System {
		t.Fatalf("System 不稳定:\n%q\n%q", s.requests[0].System, s.requests[len(s.requests)-1].System)
	}
	if !strings.Contains(s.requests[0].System, "Remembered:\nm1 偏好") || strings.Contains(s.requests[0].System, "Current time") {
		t.Fatalf("System 内容错误: %q", s.requests[0].System)
	}
	ctxText := s.requests[1].Messages[0].Content[0].Text
	if !strings.Contains(ctxText, "Current time: 2026-12-04 09:31 UTC") || !strings.Contains(ctxText, "T-2") || s.requests[1].Messages[0].Content[1].Text != "二" {
		t.Fatalf("Context 错误: %q", ctxText)
	}
}

func TestResidentMemory(t *testing.T) {
	now := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	line := strings.Repeat("x", 1000)
	var hits []MemoryHit
	for i := 0; i < 10; i++ {
		hits = append(hits, MemoryHit{ID: fmt.Sprintf("m%d", i), Content: line})
	}
	mem := &residentMemory{hits: hits}
	d := &Desk{Memory: mem, Now: func() time.Time { return now }}
	text := d.residentText(context.Background(), now)
	lines := strings.Split(text, "\n")
	if len(text) > residentMaxBytes || len(lines) != 8 || lines[7] != "m7 "+line {
		t.Fatalf("应整行截断到 8 行: 字节=%d 行=%d", len(text), len(lines))
	}
	d.residentText(context.Background(), now.Add(residentRefresh-time.Second))
	if mem.resident != 1 {
		t.Fatalf("十分钟内应复用缓存，读取 %d 次", mem.resident)
	}
	worker := d.messageWorker(nil)
	worker.residentText(context.Background(), now.Add(time.Minute))
	if mem.resident != 1 {
		t.Fatalf("消息副本应共享缓存，读取 %d 次", mem.resident)
	}
	tool, _ := NewToolbox(worker).Get("remember")
	if _, err := tool.Run(context.Background(), json.RawMessage(`{"content":"新偏好"}`)); err != nil {
		t.Fatal(err)
	}
	d.residentText(context.Background(), now.Add(time.Minute))
	if mem.resident != 2 {
		t.Fatalf("remember 后应重新读取，读取 %d 次", mem.resident)
	}
	d.residentText(context.Background(), now.Add(time.Minute+residentRefresh))
	if mem.resident != 3 {
		t.Fatalf("超过十分钟应重新读取，读取 %d 次", mem.resident)
	}
}

func TestWakeSkipsMemorySearch(t *testing.T) {
	mem := &residentMemory{}
	d := &Desk{Memory: mem}
	d.snapshot(context.Background(), Inbound{Text: "<task_news>x</task_news>", Wake: true})
	if mem.searches != 0 {
		t.Fatalf("唤醒事件不应检索记忆，检索 %d 次", mem.searches)
	}
	d.snapshot(context.Background(), Inbound{Text: "你好"})
	if mem.searches != 1 {
		t.Fatalf("用户消息应检索记忆，检索 %d 次", mem.searches)
	}
}
