package frontdesk

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// 与 Her 的 bot_memory QUIET 相同的静默间隔。
const residentRefresh = 10 * time.Minute

const residentMaxBytes = 8 * 1024

// residentCache 缓存常驻记忆文本；Desk 按消息复制，所以以指针共享。
type residentCache struct {
	mu       sync.Mutex
	text     string
	loadedAt time.Time
	loaded   bool
}

func (c *residentCache) invalidate() {
	c.mu.Lock()
	c.loaded = false
	c.mu.Unlock()
}

func (d *Desk) residentCache() *residentCache {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.resident == nil {
		d.resident = &residentCache{}
	}
	return d.resident
}

// residentText 返回常驻记忆块；缓存为空、超过静默间隔或被写入失效时重新读取。
func (d *Desk) residentText(ctx context.Context, now time.Time) string {
	if d.Memory == nil {
		return ""
	}
	c := d.residentCache()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.loaded && c.text != "" && now.Sub(c.loadedAt) < residentRefresh {
		return c.text
	}
	hits, err := d.Memory.Resident(ctx, d.ProjectPath)
	if err != nil {
		return c.text // 读取失败时沿用旧文本，下次再试
	}
	var b strings.Builder
	for _, h := range hits {
		line := fmt.Sprintf("%s %s\n", h.ID, strings.TrimSpace(h.Content))
		if b.Len()+len(line) > residentMaxBytes {
			break
		}
		b.WriteString(line)
	}
	c.text, c.loadedAt, c.loaded = strings.TrimRight(b.String(), "\n"), now, true
	return c.text
}
