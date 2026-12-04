package mcodeui

import (
	"context"
	"time"
)

// TerminalSession 是用户在终端里开启、可在 mcode 里接续的 Claude Code / Codex 会话。
type TerminalSession struct {
	Agent     string // "claude" 或 "codex"
	ID        string
	Title     string
	UpdatedAt time.Time
	Active    bool // 另一个进程正在写这个会话，接续时会分叉出新会话
}

// TerminalTurn 是终端原会话里的一条纯文本发言。
type TerminalTurn struct {
	Role string // "user" 或 "assistant"
	Text string
}

// terminalSessionClient 列出并接续项目下的终端会话。
type terminalSessionClient interface {
	// TerminalSessions 返回项目下尚未绑定到 mcode 会话的终端会话，最新在前。
	TerminalSessions(ctx context.Context, projectID string) ([]TerminalSession, error)
	// ResumeTerminalSession 为终端会话新建一个 mcode 会话并绑定原生会话 ID，返回新会话 ID。
	ResumeTerminalSession(ctx context.Context, projectID string, s TerminalSession) (threadID string, err error)
	// TerminalSessionPreview 返回终端原会话最近几条文字消息。
	TerminalSessionPreview(ctx context.Context, projectID, agent, sessionID string) ([]TerminalTurn, error)
}
