package openartifact

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

// hostTheme 对应协议的 HostTheme：宿主的配色，Shell 与页面跟随。
type hostTheme struct {
	Scheme string `json:"scheme"`
	Accent string `json:"accent,omitempty"`
}

var accentPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// requireFeature 在使用新能力前按 hello 返回的功能名检查。
func (b *Bridge) requireFeature(name string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.features[name] {
		return fmt.Errorf("openartifact: 当前 open-artifact 不支持 %s，请更新", name)
	}
	return nil
}

func (b *Bridge) callTimeout() time.Duration {
	if b.replyTimeout > 0 {
		return b.replyTimeout
	}
	return defaultReplyTimeout
}

func (b *Bridge) addView(view string) {
	b.mu.Lock()
	b.views[view] = true
	b.mu.Unlock()
}

func (b *Bridge) removeView(view string) {
	b.mu.Lock()
	delete(b.views, view)
	b.mu.Unlock()
}

// handleShellEvent 处理顶层视图里 Shell 发来的事件；调用方已回复 ok。
func (b *Bridge) handleShellEvent(view string, raw json.RawMessage) {
	var ev struct {
		Kind string `json:"openArtifact"`
		URL  string `json:"url"`
	}
	if err := json.Unmarshal(raw, &ev); err != nil || view == "" {
		return
	}
	switch ev.Kind {
	case "shell_hello":
		b.addView(view)
		// 另起 goroutine：host_hello 要等 daemon 应答，不占读循环与本次请求。
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), b.callTimeout())
			defer cancel()
			if err := b.sendHostHello(ctx, view); err != nil && !errors.Is(err, ErrNotReady) {
				b.logf("openartifact: 发送 host_hello 失败 (%s): %v", view, err)
			}
		}()
	case "close":
		b.removeView(view)
	case "open_external":
		u, err := url.Parse(ev.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return
		}
		go b.openExternalWithTimeout(ev.URL)
	}
}

func (b *Bridge) openExternalWithTimeout(target string) {
	if b.opts.Host == nil {
		return
	}
	done := make(chan bool, 1)
	go func() { done <- b.opts.Host.OpenExternal(target) }()
	timer := time.NewTimer(b.callTimeout())
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		b.logf("openartifact: OpenExternal 超时")
	}
}

// sendHostHello 向一个视图发 host_hello；主题在锁内读取，后发的一定带最新主题。
func (b *Bridge) sendHostHello(ctx context.Context, view string) error {
	if err := b.requireFeature("shell.command"); err != nil {
		return err
	}
	b.helloMu.Lock()
	defer b.helloMu.Unlock()
	b.mu.Lock()
	theme := b.theme
	b.mu.Unlock()

	command := map[string]any{
		"openArtifact": "host_hello",
		"caps":         map[string]bool{"switcher": true, "toolbar": true},
	}
	if theme != nil {
		command["theme"] = theme
	}
	_, err := b.call(ctx, true, "shell.command", map[string]any{"view": view, "command": command})
	var rpcErr *RPCError
	if errors.As(err, &rpcErr) && rpcErr.DataCode == "not_found" {
		b.removeView(view)
	}
	return err
}

// SetTheme 保存宿主主题并向每个活动视图重发 host_hello。scheme 为 "light" 或 "dark"，accent 为 #rrggbb 或空。
// 主题没有变化时不重发。
func (b *Bridge) SetTheme(ctx context.Context, scheme, accent string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if scheme != "light" && scheme != "dark" {
		return fmt.Errorf("openartifact: 无效的主题 scheme %q", scheme)
	}
	if accent != "" && !accentPattern.MatchString(accent) {
		return fmt.Errorf("openartifact: 无效的主题 accent %q，需要 #rrggbb", accent)
	}
	next := hostTheme{Scheme: scheme, Accent: strings.ToLower(accent)}

	b.mu.Lock()
	if b.theme != nil && *b.theme == next {
		b.mu.Unlock()
		return nil
	}
	b.theme = &next
	views := make([]string, 0, len(b.views))
	for v := range b.views {
		views = append(views, v)
	}
	b.mu.Unlock()

	sort.Strings(views)
	var errs []error
	for _, v := range views {
		if err := b.sendHostHello(ctx, v); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// ViewOpen 向 daemon 要一个作品的顶层视图地址（带 oa_view 票据的 embed_url；没有时回退 view_url）。
func (b *Bridge) ViewOpen(ctx context.Context, artifactID string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	artifactID = strings.TrimSpace(artifactID)
	if artifactID == "" || strings.ContainsAny(artifactID, "/?#") {
		return "", errors.New("openartifact: 无效的作品 ID")
	}
	if err := b.requireFeature("view.open"); err != nil {
		return "", err
	}
	raw, err := b.call(ctx, true, "view.open", map[string]any{"url": "open-artifact://artifact/" + artifactID})
	if err != nil {
		return "", err
	}
	var res struct {
		EmbedURL string `json:"embed_url"`
		ViewURL  string `json:"view_url"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", fmt.Errorf("openartifact: 解析 view.open 响应失败: %w", err)
	}
	if res.EmbedURL != "" {
		return res.EmbedURL, nil
	}
	if res.ViewURL != "" {
		return res.ViewURL, nil
	}
	return "", errors.New("openartifact: view.open 未返回地址")
}
