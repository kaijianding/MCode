package mcodeui

// threadSnapshotCap 是最多保留快照的会话数。
const threadSnapshotCap = 8

// threadSnapshot 是切走时已成功加载的会话内容，切回时先显示它，后台刷新再覆盖。
type threadSnapshot struct {
	messages  []Message
	approvals []Approval
	usage     ThreadUsage
}

type threadSnapshotEntry struct {
	id   string
	snap threadSnapshot
}

// threadSnapshotCache 是按最近使用排序的小型 LRU（队尾最新）。零值可用，所有方法需持有 chatState.mu。
type threadSnapshotCache struct {
	entries []threadSnapshotEntry
}

// put 记下会话快照，已有同名条目时替换；超过上限时丢弃最久未用的。
func (c *threadSnapshotCache) put(id string, snap threadSnapshot) {
	c.evict(id)
	c.entries = append(c.entries, threadSnapshotEntry{id: id, snap: snap})
	if len(c.entries) > threadSnapshotCap {
		c.entries[0] = threadSnapshotEntry{}
		c.entries = c.entries[1:]
	}
}

// take 取出并移除会话快照：移除后缓存不再持有这些切片，watch 更新改写 s.messages 时不会串到缓存。
func (c *threadSnapshotCache) take(id string) (threadSnapshot, bool) {
	for i, e := range c.entries {
		if e.id == id {
			copy(c.entries[i:], c.entries[i+1:])
			c.entries[len(c.entries)-1] = threadSnapshotEntry{} // 不让底层数组继续持有消息
			c.entries = c.entries[:len(c.entries)-1]
			return e.snap, true
		}
	}
	return threadSnapshot{}, false
}

// evict 丢弃会话快照（会话被删除、归档或历史被改写时调用）。
func (c *threadSnapshotCache) evict(id string) {
	c.take(id)
}

// evictThreadSnapshot 是不持锁调用方使用的丢弃入口。
func (s *chatState) evictThreadSnapshot(id string) {
	s.mu.Lock()
	s.threadSnapshots.evict(id)
	s.mu.Unlock()
}
