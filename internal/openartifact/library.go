package openartifact

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	libraryTimeout  = 5 * time.Second
	libraryMaxBytes = 32 << 20
)

// ArtifactSummary 是作品列表的一项（daemon 的 ArtifactView 的子集；缺字段时为空）。
type ArtifactSummary struct {
	ID, Title, Type, Thumbnail, Project, Root string
	UpdatedAt                                 time.Time
	// ViewURL 是作品的 Shell 页面地址（<daemon>/a/<id>）；旧版 daemon 不返回时为空。
	ViewURL string
	// OwnerHarness 是 owner.harness：创建或持有该作品的宿主标识（如 "mcode"）；无 owner 时为空。
	OwnerHarness string
	// OwnerSession 是 owner.session：创建或持有该作品的会话 id（mcode 握手时以线程 id 作为 session）；无 owner 时为空。
	OwnerSession string
	// Working 为 true 表示 owner 会话当前这一轮正在处理该作品（owner.working）；旧版 daemon 不返回该字段，视为 false。
	Working bool
}

// ListArtifacts 从 daemon 读取全部作品（GET <origin>/api/open-artifact.artifacts）。
func (b *Bridge) ListArtifacts(ctx context.Context) ([]ArtifactSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	origin, err := b.HomeURL(ctx)
	if err != nil {
		return nil, err
	}
	return fetchArtifacts(ctx, origin)
}

func fetchArtifacts(ctx context.Context, origin string) ([]ArtifactSummary, error) {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !isLoopbackHost(u.Hostname()) {
		return nil, fmt.Errorf("openartifact: daemon 地址不是本机回环地址: %q", origin)
	}
	ctx, cancel := context.WithTimeout(ctx, libraryTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(origin, "/")+"/api/open-artifact.artifacts", nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Timeout: libraryTimeout}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("openartifact: 读取作品列表失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("openartifact: 读取作品列表失败: HTTP %d", resp.StatusCode)
	}
	var res struct {
		Artifacts []struct {
			ID        string  `json:"id"`
			Title     string  `json:"title"`
			Type      string  `json:"type"`
			Thumbnail *string `json:"thumbnail"`
			Project   *string `json:"project"`
			Root      string  `json:"root"`
			ViewURL   string  `json:"view_url"`
			UpdatedAt string  `json:"updatedAt"`
			Owner     *struct {
				Harness *string `json:"harness"`
				Session *string `json:"session"`
				Working bool    `json:"working"`
			} `json:"owner"`
		} `json:"artifacts"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, libraryMaxBytes)).Decode(&res); err != nil {
		return nil, fmt.Errorf("openartifact: 解析作品列表失败: %w", err)
	}
	out := make([]ArtifactSummary, 0, len(res.Artifacts))
	for _, a := range res.Artifacts {
		if a.ID == "" {
			continue
		}
		s := ArtifactSummary{ID: a.ID, Title: a.Title, Type: a.Type, Root: a.Root, ViewURL: a.ViewURL}
		if a.Thumbnail != nil {
			s.Thumbnail = *a.Thumbnail
		}
		if a.Project != nil {
			s.Project = *a.Project
		}
		s.UpdatedAt, _ = time.Parse(time.RFC3339, a.UpdatedAt)
		if a.Owner != nil {
			if a.Owner.Harness != nil {
				s.OwnerHarness = *a.Owner.Harness
			}
			if a.Owner.Session != nil {
				s.OwnerSession = *a.Owner.Session
			}
			s.Working = a.Owner.Working
		}
		out = append(out, s)
	}
	return out, nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// FilterArtifactsForWorkspace 保留与 cwd 相关的作品：Project 或 Root 等于 cwd、在 cwd 内，或 cwd 在其内；
// 结果按 UpdatedAt 降序。cwd 为空时全部保留。
func FilterArtifactsForWorkspace(items []ArtifactSummary, cwd string) []ArtifactSummary {
	out := make([]ArtifactSummary, 0, len(items))
	cwd = strings.TrimSpace(cwd)
	for _, it := range items {
		if cwd == "" || pathsRelated(it.Project, cwd) || pathsRelated(it.Root, cwd) {
			out = append(out, it)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out
}

// pathsRelated 判断两个路径是否相同或互为祖先（按路径段比较，/a/b 不匹配 /a/bc）。
func pathsRelated(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return pathWithin(a, b) || pathWithin(b, a)
}

func pathWithin(child, parent string) bool {
	rel, err := filepath.Rel(filepath.Clean(parent), filepath.Clean(child))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
