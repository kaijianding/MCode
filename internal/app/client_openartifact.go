package app

import (
	"context"
	"sync"

	"mcode/internal/openartifact"
	"mcode/internal/openartifact/noderuntime"
	mcodeui "mcode/internal/ui"
)

// openArtifactProvider 提供 open-artifact 运行时管理与状态查询能力，由 App 实现。
type openArtifactProvider interface {
	OpenArtifactNodeStatus(ctx context.Context) noderuntime.Status
	DownloadOpenArtifactNode(ctx context.Context, progress func(done, total int64)) (noderuntime.Status, error)
	SetOpenArtifactEnabled(enabled bool) error
	SetOpenArtifactPrewarm(enabled bool) error
	OpenArtifactVersion() string
	OpenArtifactStarting() bool
	UpdateOpenArtifact(ctx context.Context) (version string, updated bool, err error)
	OpenArtifactState() (ready bool, err error)
	OpenArtifactList(ctx context.Context, cwd string) ([]openartifact.ArtifactSummary, error)
	OpenArtifactOpen(ctx context.Context, threadID, artifactID string) error
	SetOpenArtifactTheme(dark bool, accentHex string)
	OpenArtifactTypes() []openartifact.ArtifactType
	OpenArtifactEnabled() bool
}

var _ mcodeui.OpenArtifactClient = (*Client)(nil)

var (
	clientOpenArtifactMu sync.RWMutex
	clientOpenArtifacts  = make(map[*Client]openArtifactProvider)
)

// SetOpenArtifact 注入提供 open-artifact 能力的实例；传入 nil 可清除注入。
func (c *Client) SetOpenArtifact(provider openArtifactProvider) {
	if c == nil {
		return
	}
	clientOpenArtifactMu.Lock()
	if provider == nil {
		delete(clientOpenArtifacts, c)
	} else {
		clientOpenArtifacts[c] = provider
	}
	clientOpenArtifactMu.Unlock()
}

func (c *Client) openArtifactService() openArtifactProvider {
	if c == nil {
		return nil
	}
	clientOpenArtifactMu.RLock()
	provider := clientOpenArtifacts[c]
	clientOpenArtifactMu.RUnlock()
	return provider
}

// OpenArtifactNodeStatus 探测并返回可用于 open-artifact 的 Node.js 运行时状态。
func (c *Client) OpenArtifactNodeStatus(ctx context.Context) noderuntime.Status {
	provider := c.openArtifactService()
	if provider == nil {
		return noderuntime.Status{}
	}
	return provider.OpenArtifactNodeStatus(ctx)
}

// DownloadOpenArtifactNode 下载并校验托管的 Node.js 运行时。
func (c *Client) DownloadOpenArtifactNode(ctx context.Context, progress func(done, total int64)) (noderuntime.Status, error) {
	provider := c.openArtifactService()
	if provider == nil {
		return noderuntime.Status{}, openartifact.ErrNotReady
	}
	return provider.DownloadOpenArtifactNode(ctx, progress)
}

// SetOpenArtifactEnabled 保存 open-artifact 启用配置并启动或关闭桥接。
func (c *Client) SetOpenArtifactEnabled(enabled bool) error {
	provider := c.openArtifactService()
	if provider == nil {
		return openartifact.ErrNotReady
	}
	return provider.SetOpenArtifactEnabled(enabled)
}

// SetOpenArtifactPrewarm 保存「启动时预热」开关。
func (c *Client) SetOpenArtifactPrewarm(enabled bool) error {
	provider := c.openArtifactService()
	if provider == nil {
		return openartifact.ErrNotReady
	}
	return provider.SetOpenArtifactPrewarm(enabled)
}

// OpenArtifactVersion 返回当前有效的 @open-artifact/cli 版本。
func (c *Client) OpenArtifactVersion() string {
	provider := c.openArtifactService()
	if provider == nil {
		return openartifact.CLIVersion
	}
	return provider.OpenArtifactVersion()
}

// OpenArtifactStarting 返回桥接进程当前是否正在启动。
func (c *Client) OpenArtifactStarting() bool {
	provider := c.openArtifactService()
	if provider == nil {
		return false
	}
	return provider.OpenArtifactStarting()
}

// UpdateOpenArtifact 查询并更新 @open-artifact/cli 版本，返回最终版本与是否发生了更新。
func (c *Client) UpdateOpenArtifact(ctx context.Context) (string, bool, error) {
	provider := c.openArtifactService()
	if provider == nil {
		return "", false, openartifact.ErrNotReady
	}
	return provider.UpdateOpenArtifact(ctx)
}

// OpenArtifactState 返回 open-artifact 桥接当前是否就绪及最近一次错误。
func (c *Client) OpenArtifactState() (ready bool, err error) {
	provider := c.openArtifactService()
	if provider == nil {
		return false, openartifact.ErrNotReady
	}
	return provider.OpenArtifactState()
}

// OpenArtifactList 返回与 cwd 相关的作品列表；cwd 为空时返回全部。
func (c *Client) OpenArtifactList(ctx context.Context, cwd string) ([]openartifact.ArtifactSummary, error) {
	provider := c.openArtifactService()
	if provider == nil {
		return nil, openartifact.ErrNotReady
	}
	return provider.OpenArtifactList(ctx, cwd)
}

// OpenArtifactOpen 在会话所在窗口的右侧浏览器新标签页打开一个作品。
func (c *Client) OpenArtifactOpen(ctx context.Context, threadID, artifactID string) error {
	provider := c.openArtifactService()
	if provider == nil {
		return openartifact.ErrNotReady
	}
	return provider.OpenArtifactOpen(ctx, threadID, artifactID)
}

// SetOpenArtifactTheme 把界面明暗与强调色（#rrggbb 或空）同步给 open-artifact。
func (c *Client) SetOpenArtifactTheme(dark bool, accentHex string) {
	provider := c.openArtifactService()
	if provider == nil {
		return
	}
	provider.SetOpenArtifactTheme(dark, accentHex)
}

// OpenArtifactTypes 返回当前已安装的 open-artifact 交付物类型列表。
func (c *Client) OpenArtifactTypes() []openartifact.ArtifactType {
	provider := c.openArtifactService()
	if provider == nil {
		return nil
	}
	return provider.OpenArtifactTypes()
}

// OpenArtifactEnabled 返回 OpenArtifact 是否启用（读内存，可在渲染时调用）。
func (c *Client) OpenArtifactEnabled() bool {
	provider := c.openArtifactService()
	if provider == nil {
		return false
	}
	return provider.OpenArtifactEnabled()
}
