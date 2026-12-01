package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestOpenTestPath(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath1 := filepath.Join(dir, "db1.db")
	dbPath2 := filepath.Join(dir, "db2.db")

	s1, err := OpenTestPath(dbPath1)
	if err != nil {
		t.Fatalf("OpenTestPath(dbPath1) failed: %v", err)
	}

	now := time.Now().UTC()
	if err := s1.UpsertProject(ctx, Project{
		ID:        "p1",
		Name:      "Project 1",
		Path:      filepath.Join(dir, "proj1"),
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		t.Fatalf("UpsertProject failed: %v", err)
	}
	if err := s1.CreateThread(ctx, Thread{
		ID:        "t1",
		ProjectID: "p1",
		Title:     "Thread 1",
		Provider:  "anthropic",
		Model:     "claude-3-5-sonnet",
		SessionID: "sess-1",
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		t.Fatalf("CreateThread failed: %v", err)
	}

	got, err := s1.GetThread(ctx, "t1")
	if err != nil {
		t.Fatalf("GetThread failed: %v", err)
	}
	if got.Title != "Thread 1" || got.ProjectID != "p1" {
		t.Fatalf("unexpected thread: %+v", got)
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("Close s1 failed: %v", err)
	}

	// 验证第二个路径不受第一个路径写入的数据影响。
	s2, err := OpenTestPath(dbPath2)
	if err != nil {
		t.Fatalf("OpenTestPath(dbPath2) failed: %v", err)
	}
	defer func() { _ = s2.Close() }()
	if _, err := s2.GetThread(ctx, "t1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound in isolated db2, got %v", err)
	}

	// 验证已存在的库重开后保留原数据，不会被空模板覆盖。
	s1Reopen, err := OpenTestPath(dbPath1)
	if err != nil {
		t.Fatalf("reopen OpenTestPath(dbPath1) failed: %v", err)
	}
	defer func() { _ = s1Reopen.Close() }()
	reopened, err := s1Reopen.GetThread(ctx, "t1")
	if err != nil {
		t.Fatalf("GetThread after reopen failed: %v", err)
	}
	if reopened.Title != "Thread 1" || reopened.SessionID != "sess-1" {
		t.Fatalf("reopened thread mismatch: %+v", reopened)
	}
}
