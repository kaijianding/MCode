// 本文件实现非 Git 目录下的撤销：用内置引擎保存的文件快照还原。
package remote

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"mcode/internal/fsutil"
	"mcode/internal/git"
	"mcode/internal/snapshot"
)

// errNoSnapshotRecords 表示非 Git 目录下，要撤销的轮次没有任何文件快照。
var errNoSnapshotRecords = errors.New("工作目录不在 Git 仓库中，这一轮也没有可还原的文件快照")

// snapshotRestore 是一个待还原的文件：data 为目标内容，remove 为真时表示删除文件。
type snapshotRestore struct {
	abs    string // 绝对路径
	rel    string // 相对 workDir，与 Preview 中的 Path 对应
	want   string // 预期当前内容的 sha256；空表示预期文件不存在
	data   []byte
	remove bool
}

// snapshotRevertPlan 按快照记录计算撤销 turnIDs 中所有轮次的预览与待还原列表。
func (b *MemoryBackend) snapshotRevertPlan(threadID, workDir string, turnIDs map[string]bool) (*git.RestorePreview, []snapshotRestore, error) {
	b.mu.Lock()
	dataDir := b.dataDir
	b.mu.Unlock()
	var snaps *snapshot.Store
	if dataDir != "" {
		snaps = snapshot.New(filepath.Join(dataDir, "snapshots"))
	}
	records, err := snaps.Records(threadID)
	if err != nil {
		return nil, nil, fmt.Errorf("read snapshots for thread %s: %w", threadID, err)
	}

	groups := make(map[string][]snapshot.Record)
	for _, r := range records {
		if turnIDs[r.TurnID] {
			groups[r.Path] = append(groups[r.Path], r)
		}
	}
	if len(groups) == 0 {
		return nil, nil, errNoSnapshotRecords
	}
	paths := make([]string, 0, len(groups))
	for p := range groups {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	root := filepath.Clean(workDir)
	preview := &git.RestorePreview{Files: []git.RestoreFile{}}
	var restores []snapshotRestore
	for _, p := range paths {
		recs := groups[p]
		first, last := recs[0], recs[len(recs)-1]
		abs := filepath.Clean(p)
		rel, relErr := filepath.Rel(root, abs)
		if relErr != nil {
			rel = abs
		}
		file := git.RestoreFile{Path: filepath.ToSlash(rel), InBase: !first.Created}

		// 信任边界：越界或符号链接路径只展示、不还原。
		kept := !snapshotPathSafe(root, abs)
		for _, r := range recs {
			if r.TooLarge {
				kept = true
			}
		}
		if !first.Created && first.Before == "" {
			kept = true
		}
		var before, after []byte
		if !kept && !first.Created {
			if before, err = snaps.Get(first.Before); err != nil {
				kept = true
			}
		}
		if !kept && last.After != "" {
			if after, err = snaps.Get(last.After); err != nil {
				kept = true
			}
		}
		if !kept && !snapshotDiskMatches(abs, last.After) {
			kept = true
		}
		if !kept {
			file.Additions, file.Deletions = snapshotLineStats(before, after)
			restores = append(restores, snapshotRestore{
				abs: abs, rel: file.Path, want: last.After, data: before, remove: first.Created,
			})
		}
		file.IsKept = kept
		preview.Files = append(preview.Files, file)
	}
	return preview, restores, nil
}

// applySnapshotRestores 执行还原；执行前再比对一次磁盘内容，被二次修改的文件跳过并在 preview 中标 IsKept。
func applySnapshotRestores(workDir string, preview *git.RestorePreview, restores []snapshotRestore) error {
	root := filepath.Clean(workDir)
	for _, r := range restores {
		if !snapshotPathSafe(root, r.abs) || !snapshotDiskMatches(r.abs, r.want) {
			for i := range preview.Files {
				if preview.Files[i].Path == r.rel {
					preview.Files[i].IsKept = true
				}
			}
			continue
		}
		if r.remove {
			if err := os.Remove(r.abs); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("remove %s: %w", r.rel, err)
			}
			continue
		}
		perm := os.FileMode(0o644)
		if info, err := os.Stat(r.abs); err == nil {
			perm = info.Mode().Perm()
		}
		if err := os.MkdirAll(filepath.Dir(r.abs), 0o755); err != nil {
			return fmt.Errorf("mkdir for %s: %w", r.rel, err)
		}
		if err := fsutil.WriteFileAtomic(r.abs, r.data, perm); err != nil {
			return fmt.Errorf("restore %s: %w", r.rel, err)
		}
	}
	return nil
}

// snapshotPathSafe 报告 abs 是否是 root 之下的非符号链接路径，且其已存在的父目录解析后仍在 root 之下。
func snapshotPathSafe(root, abs string) bool {
	if rel, err := filepath.Rel(root, abs); err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	if info, err := os.Lstat(abs); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return false
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	dir := filepath.Dir(abs)
	for {
		realDir, err := filepath.EvalSymlinks(dir)
		if err == nil {
			rel, rerr := filepath.Rel(realRoot, realDir)
			return rerr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
		}
		if !os.IsNotExist(err) || filepath.Dir(dir) == dir {
			return false
		}
		dir = filepath.Dir(dir)
	}
}

// snapshotDiskMatches 报告磁盘上 abs 的内容 sha256 是否等于 want；want 为空表示预期文件不存在。
func snapshotDiskMatches(abs, want string) bool {
	data, err := os.ReadFile(abs)
	if want == "" {
		return os.IsNotExist(err)
	}
	if err != nil {
		return false
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]) == want
}

// snapshotLineStats 估算 before 到 after 的新增/删除行数：去掉公共首尾行，剩余按整体增删计；二进制记 0。
// shortcut: 不做真正的行 diff，数字只用于预览；需要精确统计时再换成 diff 算法。
func snapshotLineStats(before, after []byte) (additions, deletions int) {
	if bytes.IndexByte(before, 0) >= 0 || bytes.IndexByte(after, 0) >= 0 {
		return 0, 0
	}
	split := func(b []byte) []string {
		if len(b) == 0 {
			return nil
		}
		return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	}
	a, c := split(before), split(after)
	for len(a) > 0 && len(c) > 0 && a[0] == c[0] {
		a, c = a[1:], c[1:]
	}
	for len(a) > 0 && len(c) > 0 && a[len(a)-1] == c[len(c)-1] {
		a, c = a[:len(a)-1], c[:len(c)-1]
	}
	return len(c), len(a)
}
