package mcodeui

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
)

// snapshotHistoryClient 让每个会话的 History 返回各自的消息，并可按会话设闸门阻塞。
type snapshotHistoryClient struct {
	*FakeClient
	hmu   sync.Mutex
	msgs  map[string][]Message
	gates map[string]chan struct{}
}

func newSnapshotHistoryClient() *snapshotHistoryClient {
	return &snapshotHistoryClient{FakeClient: NewFakeClient(), msgs: map[string][]Message{}, gates: map[string]chan struct{}{}}
}

func (c *snapshotHistoryClient) set(tid string, msgs []Message, gate chan struct{}) {
	c.hmu.Lock()
	c.msgs[tid] = msgs
	c.gates[tid] = gate
	c.hmu.Unlock()
}

func (c *snapshotHistoryClient) History(ctx context.Context, tid string) ([]Message, error) {
	c.hmu.Lock()
	msgs, gate := append([]Message(nil), c.msgs[tid]...), c.gates[tid]
	c.hmu.Unlock()
	if gate != nil {
		<-gate
	}
	return msgs, nil
}

func snapshotMsg(id, text string) Message {
	return Message{ID: id, Role: "assistant", Kind: "text", Text: text, TurnIndex: 1}
}

func (s *chatState) hasThreadSnapshot(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.threadSnapshots.entries {
		if e.id == id {
			return true
		}
	}
	return false
}

func TestSelectThreadSnapshotRestore(t *testing.T) {
	t.Cleanup(waitUIStateWrites)
	synctest.Test(t, func(t *testing.T) {
		client := newSnapshotHistoryClient()
		client.FakeClient.approvals = map[string][]Approval{"t1": {{ThreadID: "t1", RequestID: "r1"}}}
		client.set("t1", []Message{snapshotMsg("a1", "旧内容")}, nil)
		client.set("t2", []Message{snapshotMsg("b1", "B")}, nil)
		s := newChatState(client)
		defer s.close()

		s.selectThread("t1")
		synctest.Wait()
		if s.timelineLoadingThread != "" || len(s.messages) != 1 || len(s.approvals) != 1 {
			t.Fatalf("t1 未加载完: loading=%q msgs=%d approvals=%d", s.timelineLoadingThread, len(s.messages), len(s.approvals))
		}

		// 切到 t2 且其 History 被挡住：t1 的内容应进缓存。
		gateB := make(chan struct{})
		client.set("t2", []Message{snapshotMsg("b1", "B")}, gateB)
		s.selectThread("t2")
		synctest.Wait()
		if !s.hasThreadSnapshot("t1") {
			t.Fatal("切走 t1 后没有留下快照")
		}
		if s.timelineLoadingThread != "t2" || len(s.messages) != 0 {
			t.Fatalf("未命中快照的会话应显示骨架: loading=%q msgs=%d", s.timelineLoadingThread, len(s.messages))
		}

		// 切回 t1：t1 的 History 被挡住，旧内容必须立即可见、没有骨架。
		gateA := make(chan struct{})
		client.FakeClient.mu.Lock()
		client.FakeClient.approvals["t1"] = nil
		client.FakeClient.mu.Unlock()
		client.set("t1", []Message{snapshotMsg("a1", "新内容")}, gateA)
		s.selectThread("t1")
		synctest.Wait()
		s.mu.Lock()
		loading, msgs, approvals := s.timelineLoadingThread, append([]Message(nil), s.messages...), len(s.approvals)
		reveal := s.revealProgress["a1"]
		s.mu.Unlock()
		if loading == "t1" {
			t.Fatal("命中快照时不应显示骨架")
		}
		if len(msgs) != 1 || msgs[0].Text != "旧内容" || approvals != 1 {
			t.Fatalf("快照未立即恢复: msgs=%+v approvals=%d", msgs, approvals)
		}
		if reveal == nil || reveal.streaming || reveal.shown != len("旧内容") {
			t.Fatalf("恢复的正文应按基线完整显示: %+v", reveal)
		}
		if s.hasThreadSnapshot("t1") {
			t.Fatal("进入会话后不应继续保留它的快照")
		}

		// 后台刷新返回后用新数据覆盖；被取代的 t2 请求放行后不得改动状态。
		close(gateA)
		close(gateB)
		synctest.Wait()
		s.mu.Lock()
		defer s.mu.Unlock()
		if len(s.messages) != 1 || s.messages[0].Text != "新内容" || len(s.approvals) != 0 {
			t.Fatalf("刷新结果没有覆盖快照: msgs=%+v approvals=%d", s.messages, len(s.approvals))
		}
	})
}

func TestSelectThreadSnapshotEvictOnDelete(t *testing.T) {
	t.Cleanup(waitUIStateWrites)
	synctest.Test(t, func(t *testing.T) {
		client := newSnapshotHistoryClient()
		client.set("t1", []Message{snapshotMsg("a1", "旧内容")}, nil)
		client.set("t2", []Message{snapshotMsg("b1", "B")}, nil)
		s := newChatState(client)
		defer s.close()

		s.selectThread("t1")
		synctest.Wait()
		s.selectThread("t2")
		synctest.Wait()
		if !s.hasThreadSnapshot("t1") {
			t.Fatal("切走 t1 后没有留下快照")
		}

		s.forgetDeletedThread("t1")
		if s.hasThreadSnapshot("t1") {
			t.Fatal("删除会话后快照仍在缓存里")
		}

		// 同一 ID 再次进入时必须走正常加载（骨架），不能用旧快照。
		gate := make(chan struct{})
		client.set("t1", []Message{snapshotMsg("a2", "重建")}, gate)
		s.selectThread("t1")
		synctest.Wait()
		s.mu.Lock()
		loading, n := s.timelineLoadingThread, len(s.messages)
		s.mu.Unlock()
		if loading != "t1" || n != 0 {
			t.Fatalf("删除后进入应显示骨架: loading=%q msgs=%d", loading, n)
		}
		close(gate)
		synctest.Wait()
	})
}

func TestThreadSnapshotCacheLRUCap(t *testing.T) {
	var c threadSnapshotCache
	snap := func(i int) threadSnapshot {
		return threadSnapshot{messages: []Message{snapshotMsg(fmt.Sprint("m", i), "x")}}
	}
	for i := 0; i < threadSnapshotCap; i++ {
		c.put(fmt.Sprint("t", i), snap(i))
	}
	// 重新放入 t0 让它变成最新，之后溢出的应是 t1。
	c.put("t0", snap(0))
	c.put("tNew", snap(99))
	if len(c.entries) != threadSnapshotCap {
		t.Fatalf("缓存条数 = %d, want %d", len(c.entries), threadSnapshotCap)
	}
	if _, ok := c.take("t1"); ok {
		t.Fatal("最久未用的 t1 应被淘汰")
	}
	for _, id := range []string{"t0", "t2", "tNew"} {
		if _, ok := c.take(id); !ok {
			t.Fatalf("%s 不应被淘汰", id)
		}
		if _, ok := c.take(id); ok {
			t.Fatalf("take 必须移除条目: %s", id)
		}
	}
}
