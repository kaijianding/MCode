package remote

import (
	"context"
	"fmt"

	"mcode/internal/remote/wire"
)

// BindNativeSession 把终端里已有的原生会话 ID 绑到一个还没发过消息的线程上，内存与存储同步，
// 下一轮即以该 ID 接续。线程已有会话或已有消息时拒绝，避免覆盖正在使用的会话。
func (b *MemoryBackend) BindNativeSession(ctx context.Context, threadID, sessionID string) error {
	if sessionID == "" {
		return &wire.RPCError{Code: wire.InvalidParams, Message: "session id is empty"}
	}
	b.mu.Lock()
	td, ok := b.threads[threadID]
	if !ok {
		b.mu.Unlock()
		return &wire.RPCError{Code: wire.ErrCodeResourceNotFound, Message: fmt.Sprintf("thread %s not found", threadID)}
	}
	if td.sessionID != "" || len(td.messages) > 0 {
		b.mu.Unlock()
		return &wire.RPCError{Code: wire.InvalidParams, Message: fmt.Sprintf("thread %s already started", threadID)}
	}
	s := b.store
	b.mu.Unlock()

	if s != nil {
		if err := s.UpdateThreadSession(ctx, threadID, sessionID); err != nil {
			return err
		}
	}
	b.mu.Lock()
	if td, ok := b.threads[threadID]; ok {
		td.sessionID = sessionID
	}
	b.mu.Unlock()
	b.RepublishThreadSummary(threadID)
	return nil
}
