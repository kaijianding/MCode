package store

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// searchMessagesOracle 用未走 FTS5 的纯 SQLite LIKE 扫描作为 Oracle，对照验证 SearchMessages 结果等价性。
func searchMessagesOracle(t *testing.T, s *Store, query string, limit int) []string {
	t.Helper()
	q := strings.TrimSpace(query)
	if q == "" {
		return nil
	}
	if limit <= 0 {
		limit = messageSearchDefaultLimit
	}
	if limit > messageSearchMaxLimit {
		limit = messageSearchMaxLimit
	}
	const sqlOracle = `
	SELECT m.id
	FROM messages m
	JOIN threads t ON t.id = m.thread_id
	WHERE t.archived = 0
	  AND m.role IN ('user', 'assistant')
	  AND m.kind NOT IN ('reasoning', 'thinking', 'tool', 'error', 'notice', 'info')
	  AND m.text LIKE ? ESCAPE '\'
	ORDER BY m.created_at DESC, m.id DESC
	LIMIT ?
	`
	rows, err := s.db.QueryContext(context.Background(), sqlOracle, "%"+likeEscape(q)+"%", limit)
	if err != nil {
		t.Fatalf("oracle query failed: %v", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("oracle scan failed: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("oracle rows err: %v", err)
	}
	return ids
}

// TestStoreSearchMessagesFTSOracleProp 验证 F03/P2-1 trigram FTS5 与全表 LIKE 的 Oracle 等价性：
// 1. 无论 <3 还是 >=3 runes、含 ASCII 大小写、通配符 (%/_/\ )、双引号 (")、中文或多行正文；
// 2. 在新增、UpdateMessage 改写与删除消息以及归档会话后，SearchMessages 命中 ID 序列与纯 LIKE Oracle 完全一致。
func TestStoreSearchMessagesFTSOracleProp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := OpenForTest(t)

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := s.UpsertProject(ctx, Project{ID: "p1", Name: "P1", Path: "/p1", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateThread(ctx, Thread{ID: "t-active", ProjectID: "p1", Title: "Active", Provider: "openai", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateThread(ctx, Thread{ID: "t-arch", ProjectID: "p1", Title: "Arch", Provider: "openai", Archived: true, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}

	rapid.Check(t, func(rt *rapid.T) {
		if _, err := s.db.ExecContext(ctx, "DELETE FROM messages"); err != nil {
			rt.Fatalf("reset messages: %v", err)
		}

		nMsgs := rapid.IntRange(1, 10).Draw(rt, "nMsgs")
		for idx := 1; idx <= nMsgs; idx++ {
			tid := rapid.SampledFrom([]string{"t-active", "t-arch"}).Draw(rt, fmt.Sprintf("tid%d", idx))
			role := rapid.SampledFrom([]string{"user", "assistant", "tool"}).Draw(rt, fmt.Sprintf("role%d", idx))
			kind := rapid.SampledFrom([]string{"text", "", "thinking", "tool"}).Draw(rt, fmt.Sprintf("kind%d", idx))
			txt := rapid.SampledFrom([]string{
				"hello World 50%_path",
				`quote "abc" and C:\tmp\dir`,
				"颜色混合与 Prompt Engineering 优化",
				"xy",
				"AlphaBetaGamma",
			}).Draw(rt, fmt.Sprintf("txt%d", idx))
			id := fmt.Sprintf("msg-%02d", idx)
			msg, err := s.AppendMessage(ctx, Message{
				ID:        id,
				ThreadID:  tid,
				Role:      role,
				Kind:      kind,
				Text:      txt,
				TurnIndex: 1,
				CreatedAt: now.Add(time.Duration(idx) * time.Millisecond),
			})
			if err != nil {
				rt.Fatalf("AppendMessage: %v", err)
			}

			// 模拟流式完成后的 UpdateMessage（触发 FTS5 after-update 触发器）
			if rapid.Bool().Draw(rt, fmt.Sprintf("update%d", idx)) {
				msg.Text = txt + ` "updated"`
				if err := s.UpdateMessage(ctx, msg); err != nil {
					rt.Fatalf("UpdateMessage: %v", err)
				}
			}
		}

		query := rapid.SampledFrom([]string{
			"world",
			"50%",
			"_path",
			`"abc"`,
			`C:\tmp`,
			"颜色混合",
			"xy",
			"alphabet",
			"updated",
			"   ",
		}).Draw(rt, "query")
		limit := rapid.SampledFrom([]int{0, 2, 10}).Draw(rt, "limit")

		hits, err := s.SearchMessages(ctx, query, limit)
		if err != nil {
			rt.Fatalf("SearchMessages(%q): %v", query, err)
		}
		wantIDs := searchMessagesOracle(t, s, query, limit)
		if len(hits) != len(wantIDs) {
			rt.Fatalf("query=%q limit=%d len mismatch: got %d want %d", query, limit, len(hits), len(wantIDs))
		}
		for i := range hits {
			if hits[i].MessageID != wantIDs[i] {
				rt.Fatalf("query=%q hit[%d]=%q, oracle=%q", query, i, hits[i].MessageID, wantIDs[i])
			}
		}
	})
}
