package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mcode/internal/harness"
	"mcode/internal/remote"
	"mcode/internal/store"
	mcodeui "mcode/internal/ui"
)

type fakeProviderHarness struct{ kind harness.Kind }

func (f fakeProviderHarness) Kind() harness.Kind { return f.kind }
func (fakeProviderHarness) Run(context.Context, harness.Turn, func(harness.Event)) error {
	return nil
}

// terminalSessionEnv 搭一个带 store、已注册 claude harness 的后端，和一个含两个 Claude 终端会话的 HOME。
func terminalSessionEnv(t *testing.T) (*Client, *store.Store, string, string) {
	t.Helper()
	ctx := context.Background()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	db, err := store.OpenTestPath(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	hub := remote.NewStreamHub(remote.StreamHubOptions{})
	t.Cleanup(hub.Close)
	backend := remote.NewMemoryBackend(hub)
	t.Cleanup(backend.Close)
	if err := backend.AttachStore(ctx, db); err != nil {
		t.Fatal(err)
	}
	backend.RegisterHarness(fakeProviderHarness{kind: "claude"})

	proj, err := backend.AddProjectPath(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".claude", "projects", strings.Map(func(r rune) rune {
		if r < 128 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return r
		}
		return '-'
	}, proj.Path))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"term-a", "term-b"} {
		body := fmt.Sprintf(`{"type":"user","cwd":%q,"message":{"role":"user","content":"first   message %s"}}`+"\n", proj.Path, id)
		p := filepath.Join(dir, id+".jsonl")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		mt := time.Now().Add(-time.Duration(i) * time.Hour)
		_ = os.Chtimes(p, mt, mt)
	}
	return &Client{backend: backend}, db, proj.ID, proj.Path
}

func TestResumeTerminalSession(t *testing.T) {
	ctx := context.Background()
	c, db, projectID, _ := terminalSessionEnv(t)

	list, err := c.TerminalSessions(ctx, projectID)
	if err != nil || len(list) != 2 || list[0].ID != "term-a" {
		t.Fatalf("TerminalSessions = %+v, %v", list, err)
	}
	if list[0].Title != "first message term-a" || list[0].Agent != "claude" {
		t.Fatalf("session = %+v", list[0])
	}

	threadID, err := c.ResumeTerminalSession(ctx, projectID, list[0])
	if err != nil {
		t.Fatalf("ResumeTerminalSession: %v", err)
	}
	th, err := db.GetThread(ctx, threadID)
	if err != nil {
		t.Fatal(err)
	}
	if th.Provider != "claude" || th.SessionID != "term-a" || th.Title != "first message term-a" {
		t.Fatalf("stored thread = provider %q session %q title %q", th.Provider, th.SessionID, th.Title)
	}
	sum, err := c.backend.GetThread(ctx, threadID)
	if err != nil || sum.Title != "first message term-a" || sum.Provider != "claude" {
		t.Fatalf("backend thread = %+v, %v", sum, err)
	}
	if sum.AgentSessionID != "term-a" {
		t.Fatalf("in-memory session id = %q", sum.AgentSessionID)
	}

	// 已绑定或不在项目列表里的 ID（例如别的项目的会话）不能被绑定。
	if _, err := c.ResumeTerminalSession(ctx, projectID, list[0]); err == nil {
		t.Fatal("already bound session must not be resumed twice")
	}
	unknown := mcodeui.TerminalSession{Agent: "claude", ID: "nope"}
	if _, err := c.ResumeTerminalSession(ctx, projectID, unknown); err == nil {
		t.Fatal("unknown session must be rejected")
	}
}

func TestTerminalSessionsSkipsBound(t *testing.T) {
	ctx := context.Background()
	c, _, projectID, _ := terminalSessionEnv(t)

	list, _ := c.TerminalSessions(ctx, projectID)
	if len(list) != 2 {
		t.Fatalf("want 2 sessions, got %+v", list)
	}
	if _, err := c.ResumeTerminalSession(ctx, projectID, list[0]); err != nil {
		t.Fatal(err)
	}
	list, err := c.TerminalSessions(ctx, projectID)
	if err != nil || len(list) != 1 || list[0].ID != "term-b" {
		t.Fatalf("bound session must be dropped: %+v, %v", list, err)
	}
}

func TestTerminalSessionPreview(t *testing.T) {
	ctx := context.Background()
	c, _, projectID, projPath := terminalSessionEnv(t)

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".claude", "projects", strings.Map(func(r rune) rune {
		if r < 128 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return r
		}
		return '-'
	}, projPath))
	body := fmt.Sprintf(
		`{"type":"user","cwd":%q,"message":{"role":"user","content":"first   message term-a"}}`+"\n"+
			`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"assistant reply"}]}}`+"\n",
		projPath,
	)
	if err := os.WriteFile(filepath.Join(dir, "term-a.jsonl"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	turns, err := c.TerminalSessionPreview(ctx, projectID, "claude", "term-a")
	if err != nil {
		t.Fatalf("TerminalSessionPreview: %v", err)
	}
	want := []mcodeui.TerminalTurn{
		{Role: "user", Text: "first message term-a"},
		{Role: "assistant", Text: "assistant reply"},
	}
	if len(turns) != len(want) {
		t.Fatalf("turns = %+v, want %+v", turns, want)
	}
	for i := range want {
		if turns[i] != want[i] {
			t.Fatalf("turn[%d] = %+v, want %+v", i, turns[i], want[i])
		}
	}
}
