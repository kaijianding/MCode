package app

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"mcode/internal/agent/llm"
	"mcode/internal/config"
	"mcode/internal/frontdesk"
	"mcode/internal/kanban"
	"mcode/internal/remote"
	"mcode/internal/remote/wire"
	"mcode/internal/store"
)

// wakeRecorder 记录总管收到的用户消息，并总是回复静默。
type wakeRecorder struct {
	mu    sync.Mutex
	texts []string
}

func (w *wakeRecorder) Stream(_ context.Context, req llm.Request, cb func(llm.Delta)) (*llm.Response, error) {
	var parts []string
	for _, p := range req.Messages[0].Content {
		if p.Type == "text" {
			parts = append(parts, p.Text)
		}
	}
	w.mu.Lock()
	w.texts = append(w.texts, strings.Join(parts, "\n"))
	w.mu.Unlock()
	cb(llm.Delta{Type: "text", Text: "[[静默]]"})
	return &llm.Response{Message: llm.Message{Role: "assistant"}}, nil
}

func (w *wakeRecorder) AppendAssistant(context.Context, string, string, string) error { return nil }

func (w *wakeRecorder) Recent(context.Context, string, int) ([]llm.Message, error) { return nil, nil }

func (w *wakeRecorder) news() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.Count(strings.Join(w.texts, "\n"), "<task_news ")
}

func TestFrontdeskResultWakeBudget(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.Orchestration.Steward.Enabled = true
	cfg.Orchestration.Steward.QuietStart = ""
	cfg.Orchestration.Steward.QuietEnd = ""
	if err := config.Save(dir, cfg); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenTestPath(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hub := remote.NewStreamHub(remote.StreamHubOptions{})
	defer hub.Close()
	backend := remote.NewMemoryBackend(hub)
	defer backend.Close()
	if err := backend.AttachStore(ctx, db); err != nil {
		t.Fatal(err)
	}
	backend.AddProject(wire.ProjectSummary{ID: "home", Name: "总管", Path: filepath.Join(dir, "home")})
	if _, err := backend.EnsureStewardFeedThread(ctx, "home"); err != nil {
		t.Fatal(err)
	}
	rec := &wakeRecorder{}
	desk := &frontdesk.Desk{Client: rec, Feed: rec, WakeDelay: 10 * time.Millisecond}
	a := &App{store: db, backend: backend, ownerNotify: func(_, _, _ string) error { return nil }}
	handle := frontdeskResultHandler(a, dir, desk)
	owner := store.Task{ID: "owner", Title: "任务", Meta: kanban.EncodeTaskMeta(kanban.TaskMeta{Origin: "owner"})}
	for i := 0; i < 4; i++ {
		handle(ctx, owner, kanban.ExecutorResult{Status: kanban.ResultDone, Summary: "完成"})
	}
	deadline := time.Now().Add(5 * time.Second)
	for rec.news() < 3 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(150 * time.Millisecond) // 留出时间让多出的第 4 次唤醒暴露
	if got := rec.news(); got != 3 {
		t.Fatalf("同一任务应只唤醒 3 次，实际 %d", got)
	}
	if !strings.Contains(rec.texts[0], `kind="turn_done" task="owner"`) {
		t.Fatalf("事件内容错误：%q", rec.texts[0])
	}
}
