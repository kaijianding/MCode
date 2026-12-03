package app

import (
	"context"
	"errors"

	"mcode/internal/locale"
)

// WorkspaceGeneration 返回会话工作区代次，供文件树监听刷新使用。
func (c *Client) WorkspaceGeneration(ctx context.Context, threadID string) (uint64, error) {
	if c.backend == nil {
		return 0, errors.New(locale.T("appBackendUnavailable"))
	}
	return c.backend.WorkspaceGeneration(ctx, threadID)
}
