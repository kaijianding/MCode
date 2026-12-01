package remote

import (
	"bytes"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"mcode/internal/git"
	"mcode/internal/remote/wire"
	"mcode/internal/snapshot"
)

// snapshotTurnReview 在非 Git 目录用内置引擎的写前写后快照合成单轮审阅；该轮没有可用快照时返回 false。
// 同一路径取该轮第一条记录的写前内容与最后一条的写后内容，BaseRevision/HeadRevision 留空。
func (b *MemoryBackend) snapshotTurnReview(p wire.ThreadsReviewGetParams, workDir string) (wire.ThreadsReviewGetResult, bool) {
	result := wire.ThreadsReviewGetResult{Scope: p.Scope, TurnID: p.TurnID, Files: []wire.ReviewFileMeta{}}
	if p.Scope != wire.ReviewScopeTurn || p.TurnID == "" || workDir == "" {
		return result, false
	}
	b.mu.Lock()
	dir := b.dataDir
	b.mu.Unlock()
	if dir == "" {
		return result, false
	}
	store := snapshot.New(filepath.Join(dir, "snapshots"))
	records, err := store.Records(p.ThreadID)
	if err != nil {
		return result, false
	}
	var order []string
	first, last := map[string]snapshot.Record{}, map[string]snapshot.Record{}
	for _, r := range records {
		if r.TurnID != p.TurnID {
			continue
		}
		if _, ok := first[r.Path]; !ok {
			order = append(order, r.Path)
			first[r.Path] = r
		}
		last[r.Path] = r
	}
	for _, abs := range order {
		rel, ok := relativizeToWorkDir(workDir, abs)
		if !ok {
			continue
		}
		rel = filepath.ToSlash(rel)
		before, after := first[abs], last[abs]
		meta := wire.ReviewFileMeta{Path: rel, Language: reviewLanguage(rel), OldHash: before.Before, NewHash: after.After, TooLarge: before.TooLarge || after.TooLarge}
		deleted := after.After == "" && !after.TooLarge
		switch {
		case before.Created && deleted:
			continue // 该轮内新建又删除，净改动为空
		case before.Created:
			meta.Status = "A"
		case deleted:
			meta.Status = "D"
		case meta.OldHash == meta.NewHash && !meta.TooLarge:
			continue
		default:
			meta.Status = "M"
		}
		oldText, newText := snapshotReviewTexts(store, &meta)
		result.Files = append(result.Files, meta)
		if p.Path != "" && p.Path == rel {
			result.File = &wire.ReviewFileContent{Path: rel, OldText: oldText, NewText: newText, OldHash: meta.OldHash, NewHash: meta.NewHash, Binary: meta.Binary, TooLarge: meta.TooLarge, Missing: meta.Missing}
		}
	}
	return result, len(result.Files) > 0
}

// snapshotReviewTexts 读取两侧快照，补全 meta 的大小、二进制、缺失标记与增删行数；
// 任一侧不可用时返回空文本，与 git.Runner.ReviewTexts 一致。
func snapshotReviewTexts(store *snapshot.Store, meta *wire.ReviewFileMeta) (oldText, newText string) {
	sides := []struct {
		hash string
		size *int64
		text *string
	}{{meta.OldHash, &meta.OldSize, &oldText}, {meta.NewHash, &meta.NewSize, &newText}}
	for _, side := range sides {
		if side.hash == "" || meta.TooLarge {
			continue
		}
		data, err := store.Get(side.hash)
		if err != nil {
			meta.Missing = true
			continue
		}
		*side.size = int64(len(data))
		switch {
		case len(data) > git.ReviewMaxTextBytes:
			meta.TooLarge = true
		case bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data):
			meta.Binary = true
		default:
			*side.text = string(data)
		}
	}
	if meta.Binary || meta.TooLarge || meta.Missing {
		return "", ""
	}
	meta.Additions, meta.Deletions = reviewLineStat(oldText, newText)
	return oldText, newText
}

// reviewLineStat 用去掉公共前缀与后缀行的近似算法统计增删行数，与 UI 的 lineDiffStat 同口径。
// shortcut: 中间不重合的行按纯新增/纯删除计；要与 git numstat 完全一致需换 LCS。
func reviewLineStat(oldText, newText string) (adds, dels int) {
	split := func(s string) []string {
		s = strings.ReplaceAll(s, "\r\n", "\n")
		if s == "" {
			return nil
		}
		return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	}
	o, n := split(oldText), split(newText)
	prefix := 0
	for prefix < len(o) && prefix < len(n) && o[prefix] == n[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(o)-prefix && suffix < len(n)-prefix && o[len(o)-1-suffix] == n[len(n)-1-suffix] {
		suffix++
	}
	return len(n) - prefix - suffix, len(o) - prefix - suffix
}
