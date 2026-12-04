package app

import (
	"context"
	"errors"
	"fmt"
	"os"

	"mcode/internal/nativesess"
	"mcode/internal/remote/wire"
	mcodeui "mcode/internal/ui"
)

var _ interface {
	TerminalSessions(ctx context.Context, projectID string) ([]mcodeui.TerminalSession, error)
	ResumeTerminalSession(ctx context.Context, projectID string, s mcodeui.TerminalSession) (string, error)
	TerminalSessionPreview(ctx context.Context, projectID, agent, sessionID string) ([]mcodeui.TerminalTurn, error)
} = (*Client)(nil)

// terminalSessions 列出项目路径下的终端会话，丢掉已绑定到 mcode 会话的。
func (c *Client) terminalSessions(ctx context.Context, projectID string) ([]nativesess.Session, error) {
	if c == nil || c.backend == nil {
		return nil, errors.New("backend is not initialized")
	}
	path, err := c.backend.ProjectRoot(ctx, projectID)
	if err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	all, err := nativesess.List(home, path)
	if err != nil {
		return nil, err
	}
	bound := map[string]bool{}
	if s := c.backend.Store(); s != nil {
		if _, bound, err = s.ThreadAndSessionIDs(ctx); err != nil {
			return nil, err
		}
	}
	out := all[:0]
	for _, s := range all {
		if !bound[s.ID] {
			out = append(out, s)
		}
	}
	return out, nil
}

// TerminalSessions 返回项目下可接续的终端会话。
func (c *Client) TerminalSessions(ctx context.Context, projectID string) ([]mcodeui.TerminalSession, error) {
	list, err := c.terminalSessions(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]mcodeui.TerminalSession, 0, len(list))
	for _, s := range list {
		out = append(out, mcodeui.TerminalSession{Agent: s.Agent, ID: s.ID, Title: s.Title, UpdatedAt: s.UpdatedAt, Active: s.Active})
	}
	return out, nil
}

// ResumeTerminalSession 新建 provider 与 s.Agent 同名的会话，绑定原生会话 ID 并以其首条消息作标题。
// 先在项目的会话列表里核对 ID，避免凭界面传来的任意 ID 绑定别的项目的会话。
// 空会话的来源卡片只认来源 mcode 会话，装不下终端会话的首条消息，所以不额外存数据。
func (c *Client) ResumeTerminalSession(ctx context.Context, projectID string, s mcodeui.TerminalSession) (string, error) {
	list, err := c.terminalSessions(ctx, projectID)
	if err != nil {
		return "", err
	}
	var found *nativesess.Session
	for i := range list {
		if list[i].Agent == s.Agent && list[i].ID == s.ID {
			found = &list[i]
			break
		}
	}
	if found == nil {
		return "", fmt.Errorf("terminal session %s not found", s.ID)
	}
	threadID, err := c.CreateThread(ctx, projectID, found.Agent)
	if err != nil {
		return "", err
	}
	if err := c.backend.BindNativeSession(ctx, threadID, found.ID); err != nil {
		return "", err
	}
	title := found.Title
	if _, err := c.backend.UpdateThread(ctx, wire.ThreadUpdateParams{ThreadID: threadID, Title: &title}); err != nil {
		return "", err
	}
	return threadID, nil
}

const terminalSessionPreviewLimit = 6

// TerminalSessionPreview 返回终端原会话最近几条文字消息（只读）。
func (c *Client) TerminalSessionPreview(ctx context.Context, projectID, agent, sessionID string) ([]mcodeui.TerminalTurn, error) {
	if c == nil || c.backend == nil {
		return nil, errors.New("backend is not initialized")
	}
	path, err := c.backend.ProjectRoot(ctx, projectID)
	if err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	turns, err := nativesess.Recent(home, path, agent, sessionID, terminalSessionPreviewLimit)
	if err != nil {
		return nil, err
	}
	out := make([]mcodeui.TerminalTurn, 0, len(turns))
	for _, t := range turns {
		out = append(out, mcodeui.TerminalTurn{Role: t.Role, Text: t.Text})
	}
	return out, nil
}
