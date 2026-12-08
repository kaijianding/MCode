package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func seedStoreBenchDB(b *testing.B, msgCount int) *Store {
	b.Helper()
	ctx := context.Background()
	s, err := Open(filepath.Join(b.TempDir(), "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = s.Close() })

	now := time.Now().UTC()
	if err := s.UpsertProject(ctx, Project{ID: "p1", Name: "P1", Path: "/p1", CreatedAt: now, UpdatedAt: now}); err != nil {
		b.Fatal(err)
	}
	if err := s.CreateThread(ctx, Thread{ID: "t1", ProjectID: "p1", Title: "Bench", Provider: "claude", CreatedAt: now, UpdatedAt: now}); err != nil {
		b.Fatal(err)
	}
	if err := s.CreateTurn(ctx, Turn{
		ID:          "turn-1",
		ThreadID:    "t1",
		TurnIndex:   1,
		Status:      "completed",
		StartedAt:   now,
		CompletedAt: &now,
		UserPrompt:  "bench",
	}); err != nil {
		b.Fatal(err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		b.Fatal(err)
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO messages (id, thread_id, seq, role, kind, text, turn_index, turn_id, created_at, tool_completed_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		_ = tx.Rollback()
		b.Fatal(err)
	}
	for i := 0; i < msgCount; i++ {
		role := "assistant"
		kind := "text"
		toolCompleted := ""
		text := fmt.Sprintf("第 %d 条消息：实现快速检索与颜色混合渲染优化方案 %d", i, i)
		if i%5 == 0 {
			role = "tool"
			kind = "tool"
			toolCompleted = formatTime(now.Add(time.Duration(i) * time.Millisecond))
			text = fmt.Sprintf("bash output %d", i)
		}
		if _, err := stmt.ExecContext(ctx,
			fmt.Sprintf("m-%d", i),
			"t1",
			i+1,
			role,
			kind,
			text,
			1,
			"turn-1",
			formatTime(now.Add(time.Duration(i)*time.Millisecond)),
			toolCompleted,
		); err != nil {
			_ = stmt.Close()
			_ = tx.Rollback()
			b.Fatal(err)
		}
	}
	_ = stmt.Close()
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	return s
}

func BenchmarkStoreWriteMessages(b *testing.B) {
	ctx := context.Background()
	s, err := Open(filepath.Join(b.TempDir(), "write.db"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = s.Close() })

	now := time.Now().UTC()
	if err := s.UpsertProject(ctx, Project{ID: "p1", Name: "P1", Path: "/p1", CreatedAt: now, UpdatedAt: now}); err != nil {
		b.Fatal(err)
	}
	if err := s.CreateThread(ctx, Thread{ID: "t1", ProjectID: "p1", Title: "Bench", Provider: "claude", CreatedAt: now, UpdatedAt: now}); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.AppendMessage(ctx, Message{
			ID:        fmt.Sprintf("msg-%d", i),
			ThreadID:  "t1",
			Role:      "assistant",
			Kind:      "text",
			Text:      "benchmark message payload",
			TurnIndex: 1,
			CreatedAt: now,
		}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkStoreListAllActivityIntervals(b *testing.B) {
	ctx := context.Background()
	s := seedStoreBenchDB(b, 5000)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.ListAllActivityIntervals(ctx, nil); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkStoreSearchMessages(b *testing.B) {
	ctx := context.Background()
	s := seedStoreBenchDB(b, 5000)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.SearchMessages(ctx, "颜色混合", 30); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkStoreSearchMessagesSelective(b *testing.B) {
	ctx := context.Background()
	s := seedStoreBenchDB(b, 5000)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.SearchMessages(ctx, "渲染优化方案 4201", 30); err != nil {
			b.Fatal(err)
		}
	}
}
