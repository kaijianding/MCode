package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestThreadSearchAndPage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := newMessageSearchTestStore(t, "threads.db")
	if err := s.UpsertProject(ctx, Project{ID: "p2", Name: "P2", Path: "/p2"}); err != nil {
		t.Fatal(err)
	}
	for _, thread := range []Thread{{ID: "a", ProjectID: "p1", Title: "A"}, {ID: "b", ProjectID: "p2"}, {ID: "c", ProjectID: "p1"}} {
		thread.Provider = "test"
		if err := s.CreateThread(ctx, thread); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetThreadArchived(ctx, "c", true); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for i := 0; i < 4; i++ {
		appendSearchMessage(t, s, fmt.Sprintf("a%d", i), "a", "user", "text", "match 50% a_b", now.Add(time.Duration(i)*time.Second))
	}
	appendSearchMessage(t, s, "thinking", "a", "assistant", "thinking", "hidden", now)
	appendSearchMessage(t, s, "tool", "a", "tool", "tool", "hidden", now)
	appendSearchMessage(t, s, "other", "b", "user", "text", "match 50x axb", now)
	appendSearchMessage(t, s, "archived", "c", "user", "text", "match", now)
	for _, q := range []string{"match", "50%", "a_b"} {
		hits, err := s.SearchThreadMessages(ctx, []string{"/p1"}, q, 0)
		if err != nil || len(hits) != 1 {
			t.Fatalf("%q: %+v %v", q, hits, err)
		}
		if hits[0].ThreadID != "a" || hits[0].Title != "A" || hits[0].MessageCount != 4 || len(hits[0].Matches) != 3 || hits[0].Matches[0].Seq != 4 || hits[0].LastActivity.IsZero() {
			t.Fatalf("unexpected hit: %+v", hits[0])
		}
	}
	for _, path := range []string{"/p1", "/p2", "/missing"} {
		hits, err := s.SearchThreadMessages(ctx, []string{path}, "hidden", 0)
		if err != nil || len(hits) != 0 {
			t.Fatalf("hidden: %+v %v", hits, err)
		}
	}
	hits, err := s.SearchThreadMessages(ctx, []string{"/p2"}, "50%", 0)
	if err != nil || len(hits) != 0 {
		t.Fatalf("wildcard: %+v %v", hits, err)
	}
	title, total, msgs, err := s.ThreadMessagesPage(ctx, []string{"/p1"}, "a", 1, 2)
	if err != nil || title != "A" || total != 4 || len(msgs) != 2 || msgs[0].Seq != 2 || msgs[1].Seq != 3 {
		t.Fatalf("page: %q %d %+v %v", title, total, msgs, err)
	}
	_, _, _, err = s.ThreadMessagesPage(ctx, []string{"/p2"}, "a", 0, 0)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected not found: %v", err)
	}
}

// 测试命中编号与多路径检索：Offset 是正文消息（过滤后）的 0 基下标，可直接用于翻页；
// 两条路径的线程应一次命中；空切片时检索返回 nil、翻页返回 ErrNotFound。
func TestThreadSearchOffsetMultiPath(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := newMessageSearchTestStore(t, "thread_search_offset.db")
	if err := s.UpsertProject(ctx, Project{ID: "p2", Name: "P2", Path: "/p2"}); err != nil {
		t.Fatal(err)
	}
	for _, thread := range []Thread{{ID: "off", ProjectID: "p1", Title: "Off", Provider: "test"}, {ID: "wt", ProjectID: "p2", Title: "Wt", Provider: "test"}} {
		if err := s.CreateThread(ctx, thread); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	// 前两条 tool 消息被 threadBodyFilter 过滤，命中的正文在正文序列里的下标是 0。
	appendSearchMessage(t, s, "t1", "off", "tool", "tool", "needle tool", now)
	appendSearchMessage(t, s, "t2", "off", "tool", "tool", "needle tool 2", now.Add(time.Second))
	appendSearchMessage(t, s, "t3", "off", "assistant", "text", "needle answer", now.Add(2*time.Second))
	appendSearchMessage(t, s, "w1", "wt", "user", "text", "needle in worktree", now.Add(3*time.Second))

	hits, err := s.SearchThreadMessages(ctx, []string{"/p1", "/p2"}, "needle", 0)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(hits) != 2 {
		t.Fatalf("两条路径的线程应一次命中，得到 %+v", hits)
	}
	byThread := map[string]ThreadSearchHit{}
	for _, h := range hits {
		byThread[h.ThreadID] = h
	}
	off, ok := byThread["off"]
	if !ok || len(off.Matches) != 1 || off.Matches[0].Offset != 0 || off.Matches[0].Seq != 3 {
		t.Fatalf("unexpected off matches: %+v", off)
	}
	title, total, msgs, err := s.ThreadMessagesPage(ctx, []string{"/p1"}, "off", off.Matches[0].Offset, 1)
	if err != nil || title != "Off" || total != 1 || len(msgs) != 1 || msgs[0].Text != "needle answer" {
		t.Fatalf("page by offset: %q %d %+v %v", title, total, msgs, err)
	}

	empty, err := s.SearchThreadMessages(ctx, nil, "needle", 0)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty paths should return nil: %+v %v", empty, err)
	}
	if _, _, _, err := s.ThreadMessagesPage(ctx, nil, "off", 0, 10); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty paths should be not found: %v", err)
	}
}

func TestThreadSearchMultiTerm(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, projectID := newMessageSearchTestStore(t, "thread_search_multi_term.db")
	for _, thread := range []Thread{
		{ID: "a", ProjectID: projectID, Title: "A", Provider: "test"},
		{ID: "b", ProjectID: projectID, Title: "B", Provider: "test"},
		{ID: "c", ProjectID: projectID, Title: "C", Provider: "test"},
		{ID: "d", ProjectID: projectID, Title: "D", Provider: "test"},
	} {
		if err := s.CreateThread(ctx, thread); err != nil {
			t.Fatal(err)
		}
	}

	now := time.Now().UTC()
	// 前置超过 80 个 rune 的填充，确保只有选中本消息命中的词时摘录才会包含该词。
	appendSearchMessage(t, s, "a1", "a", "user", "text", strings.Repeat("甲", 100)+" 记忆 "+strings.Repeat("乙", 100), now)
	appendSearchMessage(t, s, "a2", "a", "assistant", "text", strings.Repeat("丙", 100)+" 后端 "+strings.Repeat("丁", 100), now.Add(time.Second))
	appendSearchMessage(t, s, "b1", "b", "user", "text", "只含 记忆", now.Add(2*time.Second))
	appendSearchMessage(t, s, "c1", "c", "user", "text", "字面量 50% 和 a_b 以及 MixedCase", now.Add(3*time.Second))
	appendSearchMessage(t, s, "c2", "c", "assistant", "text", "t1 t2 t3 t4 t5 t6 t7 t8", now.Add(4*time.Second))
	appendSearchMessage(t, s, "d1", "d", "user", "text", "通配符 50x 和 axb", now.Add(5*time.Second))

	hits, err := s.SearchThreadMessages(ctx, []string{"/p1"}, "记忆 后端", 0)
	if err != nil {
		t.Fatalf("multi-term search: %v", err)
	}
	if len(hits) != 1 || hits[0].ThreadID != "a" {
		t.Fatalf("expected only thread a, got %+v", hits)
	}
	if len(hits[0].Matches) != 2 {
		t.Fatalf("expected 2 matches in thread a, got %+v", hits[0].Matches)
	}
	if hits[0].Matches[0].Seq != 2 || !strings.Contains(hits[0].Matches[0].Snippet, "后端") {
		t.Fatalf("expected seq 2 snippet to contain 后端, got %+v", hits[0].Matches[0])
	}
	if hits[0].Matches[1].Seq != 1 || !strings.Contains(hits[0].Matches[1].Snippet, "记忆") {
		t.Fatalf("expected seq 1 snippet to contain 记忆, got %+v", hits[0].Matches[1])
	}

	singleHits, err := s.SearchThreadMessages(ctx, []string{"/p1"}, "记忆", 0)
	if err != nil {
		t.Fatalf("single-term search: %v", err)
	}
	if len(singleHits) != 2 || singleHits[0].ThreadID != "b" || singleHits[1].ThreadID != "a" {
		t.Fatalf("expected threads b and a, got %+v", singleHits)
	}

	literalHits, err := s.SearchThreadMessages(ctx, []string{"/p1"}, "50% a_b", 0)
	if err != nil {
		t.Fatalf("literal wildcard search: %v", err)
	}
	if len(literalHits) != 1 || literalHits[0].ThreadID != "c" {
		t.Fatalf("expected only thread c for literal wildcards, got %+v", literalHits)
	}
	if !strings.Contains(literalHits[0].Matches[0].Snippet, "50%") {
		t.Fatalf("expected snippet to contain 50%%, got %q", literalHits[0].Matches[0].Snippet)
	}

	caseHits, err := s.SearchThreadMessages(ctx, []string{"/p1"}, "mixedcase MIXEDCASE 50%", 0)
	if err != nil {
		t.Fatalf("case-insensitive search: %v", err)
	}
	if len(caseHits) != 1 || caseHits[0].ThreadID != "c" || !strings.Contains(caseHits[0].Matches[0].Snippet, "MixedCase") {
		t.Fatalf("expected thread c MixedCase snippet, got %+v", caseHits)
	}

	cappedHits, err := s.SearchThreadMessages(ctx, []string{"/p1"}, "t1 t2 t3 t4 t5 t6 t7 t8 t9", 0)
	if err != nil {
		t.Fatalf("capped terms search: %v", err)
	}
	if len(cappedHits) != 1 || cappedHits[0].ThreadID != "c" {
		t.Fatalf("expected thread c with 8-term cap, got %+v", cappedHits)
	}
}
