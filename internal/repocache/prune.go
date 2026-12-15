package repocache

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"mcode/internal/filelock"
)

const (
	defaultPruneMaxAge   = 30 * 24 * time.Hour
	defaultPruneMaxBytes = int64(2 << 30)
	defaultPruneMinIdle  = time.Hour
)

// PruneConfig 配置缓存自动清理阈值；零值字段使用默认阈值，负值禁用对应约束。
type PruneConfig struct {
	// Now 为参考时钟，零值取当前时间。
	Now time.Time
	// MaxAge 为镜像最大空闲时长，超时自动清理；零值取 30 天，负值禁用按时间清理。
	MaxAge time.Duration
	// MaxBytes 为缓存总容量上限，超出后按最久未使用淘汰；零值取 2 GiB，负值禁用按容量清理。
	MaxBytes int64
	// MinIdle 为近期使用保护期，保护期内镜像不被清理；零值取 1 小时，负值禁用保护期。
	MinIdle time.Duration
}

func (c PruneConfig) withDefaults() PruneConfig {
	if c.Now.IsZero() {
		c.Now = time.Now()
	}
	if c.MaxAge == 0 {
		c.MaxAge = defaultPruneMaxAge
	}
	if c.MaxBytes == 0 {
		c.MaxBytes = defaultPruneMaxBytes
	}
	if c.MinIdle == 0 {
		c.MinIdle = defaultPruneMinIdle
		if c.MaxAge > 0 && c.MaxAge < c.MinIdle {
			c.MinIdle = c.MaxAge
		}
	}
	return c
}

// PruneReport 记录一次缓存清理的结果。
type PruneReport struct {
	MirrorsRemoved int
	OrphansRemoved int
	FreedBytes     int64
}

type orphanEntry struct {
	dir      string
	lockPath string
}

type mirrorEntry struct {
	dir      string
	lockPath string
	lastUsed time.Time
	bytes    int64
}

// Prune 清理孤儿临时目录，并按 MaxAge 与 MaxBytes（LRU）淘汰空闲镜像。
func (c *Cache) Prune(ctx context.Context, cfg PruneConfig) (PruneReport, error) {
	var report PruneReport
	if c == nil || strings.TrimSpace(c.Root) == "" {
		return report, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}
	cfg = cfg.withDefaults()

	rootInfo, err := os.Lstat(c.Root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return report, nil
		}
		return report, err
	}
	if rootInfo.Mode()&fs.ModeSymlink != 0 || !rootInfo.IsDir() {
		return report, nil
	}

	var orphans []orphanEntry
	var mirrors []mirrorEntry
	var firstErr error

	walkErr := filepath.WalkDir(c.Root, func(path string, d fs.DirEntry, err error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if firstErr == nil {
				firstErr = err
			}
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if path == c.Root {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 || !d.IsDir() {
			return nil
		}
		if lockPath, ok := orphanMirrorLockPath(path); ok {
			orphans = append(orphans, orphanEntry{dir: path, lockPath: lockPath})
			return filepath.SkipDir
		}
		if strings.HasSuffix(d.Name(), ".git") && mirrorExists(path) {
			sz, szErr := dirSize(ctx, path)
			if szErr != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return ctxErr
				}
				if firstErr == nil {
					firstErr = szErr
				}
				return filepath.SkipDir
			}
			mirrors = append(mirrors, mirrorEntry{
				dir:      path,
				lockPath: path + ".lock",
				lastUsed: mirrorLastUsed(path),
				bytes:    sz,
			})
			return filepath.SkipDir
		}
		return nil
	})
	if walkErr != nil {
		return report, walkErr
	}

	for _, o := range orphans {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		freed, removed, err := removeOrphan(ctx, o)
		if err != nil {
			if ctx.Err() != nil {
				return report, ctx.Err()
			}
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if removed {
			report.OrphansRemoved++
			report.FreedBytes += freed
		}
	}

	sort.Slice(mirrors, func(i, j int) bool {
		if !mirrors[i].lastUsed.Equal(mirrors[j].lastUsed) {
			return mirrors[i].lastUsed.Before(mirrors[j].lastUsed)
		}
		return mirrors[i].dir < mirrors[j].dir
	})

	var totalBytes int64
	for _, m := range mirrors {
		totalBytes += m.bytes
	}

	remaining := mirrors
	if cfg.MaxAge > 0 {
		remaining = make([]mirrorEntry, 0, len(mirrors))
		for _, m := range mirrors {
			if err := ctx.Err(); err != nil {
				return report, err
			}
			if cfg.Now.Sub(m.lastUsed) > cfg.MaxAge && !withinMinIdle(cfg.Now, m.lastUsed, cfg.MinIdle) {
				removed, err := removeMirror(ctx, m, cfg, func(fresh time.Time) bool {
					return cfg.Now.Sub(fresh) > cfg.MaxAge
				})
				if err != nil {
					if ctx.Err() != nil {
						return report, ctx.Err()
					}
					if firstErr == nil {
						firstErr = err
					}
					remaining = append(remaining, m)
					continue
				}
				if removed {
					report.MirrorsRemoved++
					report.FreedBytes += m.bytes
					totalBytes -= m.bytes
					continue
				}
			}
			remaining = append(remaining, m)
		}
	}

	if cfg.MaxBytes > 0 && totalBytes > cfg.MaxBytes {
		for _, m := range remaining {
			if totalBytes <= cfg.MaxBytes {
				break
			}
			if err := ctx.Err(); err != nil {
				return report, err
			}
			if withinMinIdle(cfg.Now, m.lastUsed, cfg.MinIdle) {
				continue
			}
			removed, err := removeMirror(ctx, m, cfg, nil)
			if err != nil {
				if ctx.Err() != nil {
					return report, ctx.Err()
				}
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			if removed {
				report.MirrorsRemoved++
				report.FreedBytes += m.bytes
				totalBytes -= m.bytes
			}
		}
	}

	return report, firstErr
}

func removeOrphan(ctx context.Context, o orphanEntry) (int64, bool, error) {
	lock, err := filelock.TryAcquire(o.lockPath)
	if err != nil {
		if errors.Is(err, filelock.ErrBusy) {
			return 0, false, nil
		}
		return 0, false, err
	}
	defer func() { _ = lock.Close() }()

	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	info, err := os.Lstat(o.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, false, nil
		}
		return 0, false, err
	}
	if info.Mode()&fs.ModeSymlink != 0 || !info.IsDir() {
		return 0, false, nil
	}

	sz, err := dirSize(ctx, o.dir)
	if err != nil {
		return 0, false, err
	}
	if err := os.RemoveAll(o.dir); err != nil {
		return 0, false, err
	}
	return sz, true, nil
}

func removeMirror(ctx context.Context, m mirrorEntry, cfg PruneConfig, allow func(time.Time) bool) (bool, error) {
	lock, err := filelock.TryAcquire(m.lockPath)
	if err != nil {
		if errors.Is(err, filelock.ErrBusy) {
			return false, nil
		}
		return false, err
	}
	defer func() { _ = lock.Close() }()

	if err := ctx.Err(); err != nil {
		return false, err
	}
	info, err := os.Lstat(m.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if info.Mode()&fs.ModeSymlink != 0 || !info.IsDir() || !mirrorExists(m.dir) {
		return false, nil
	}

	fresh := mirrorLastUsed(m.dir)
	if withinMinIdle(cfg.Now, fresh, cfg.MinIdle) {
		return false, nil
	}
	if allow != nil && !allow(fresh) {
		return false, nil
	}

	// 先原子改名再删除，避免清理途中崩溃留下损坏镜像。
	staleDir := fmt.Sprintf("%s.old-%d", m.dir, os.Getpid())
	_ = os.RemoveAll(staleDir)
	if err := os.Rename(m.dir, staleDir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if err := os.RemoveAll(staleDir); err != nil {
		return false, err
	}
	return true, nil
}

func withinMinIdle(now, lastUsed time.Time, minIdle time.Duration) bool {
	return minIdle > 0 && now.Sub(lastUsed) < minIdle
}

func orphanMirrorLockPath(dir string) (string, bool) {
	name := filepath.Base(dir)
	for _, marker := range []string{".git.tmp-", ".git.old-"} {
		idx := strings.LastIndex(name, marker)
		if idx <= 0 {
			continue
		}
		if !isASCIIDigits(name[idx+len(marker):]) {
			continue
		}
		return filepath.Join(filepath.Dir(dir), name[:idx]+".git.lock"), true
	}
	return "", false
}

func isASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func mirrorLastUsed(mirrorDir string) time.Time {
	var newest time.Time
	for _, name := range []string{usedStampName, stampName} {
		if info, err := os.Stat(filepath.Join(mirrorDir, name)); err == nil {
			if newest.IsZero() || info.ModTime().After(newest) {
				newest = info.ModTime()
			}
		}
	}
	if !newest.IsZero() {
		return newest
	}
	for _, p := range []string{filepath.Join(mirrorDir, "HEAD"), mirrorDir} {
		if info, err := os.Stat(p); err == nil {
			if newest.IsZero() || info.ModTime().After(newest) {
				newest = info.ModTime()
			}
		}
	}
	return newest
}

func dirSize(ctx context.Context, root string) (int64, error) {
	var total int64
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if walkErr != nil {
			if errors.Is(walkErr, os.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if d.Type()&fs.ModeSymlink != 0 || d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		total += info.Size()
		return nil
	})
	return total, err
}
