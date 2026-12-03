package remote

import (
	"context"
	"strings"
	"sync"
	"testing"

	"mcode/internal/harness"
	"mcode/internal/remote/wire"
)

// TestRunHarnessGoalPlanMode 验证计划模式下发送 /goal 时前缀在拼接前剥离并在调 decorator 前移到最前，普通消息不带 /goal 前缀。
func TestRunHarnessGoalPlanMode(t *testing.T) {
	ctx := context.Background()
	hub := NewStreamHub(StreamHubOptions{})
	defer hub.Close()
	b := NewMemoryBackend(hub)
	defer b.Close()

	mock := &mockHarness{
		kind: "mock",
		runFunc: func(ctx context.Context, turn harness.Turn, emit func(harness.Event)) error {
			emit(harness.Event{Type: harness.EventText, Text: "reply"})
			emit(harness.Event{Type: harness.EventDone})
			return nil
		},
	}
	b.SetHarness(mock, t.TempDir(), harness.ModeAgent)
	b.SetGuidanceBuilder(func(string) string { return "" })
	b.AddProject(wire.ProjectSummary{ID: "p1", Name: "Proj1", Path: t.TempDir()})

	res, err := b.CreateThread(ctx, wire.ThreadCreateParams{ProjectID: "p1", ActionID: "a1"})
	if err != nil {
		t.Fatalf("CreateThread failed: %v", err)
	}
	threadID := res.ThreadID

	var (
		mu        sync.Mutex
		decorated []string
	)
	b.SetPromptDecorator(func(_ string, prompt string) string {
		mu.Lock()
		decorated = append(decorated, prompt)
		mu.Unlock()
		return prompt
	})

	if _, err := b.SetThreadComposerPrefs(ctx, threadID, ThreadComposerPrefs{InteractionMode: "plan"}); err != nil {
		t.Fatalf("SetThreadComposerPrefs plan failed: %v", err)
	}

	if _, err := b.SendMessage(ctx, wire.SendMessageParams{ThreadID: threadID, Text: "/goal 修复 X", ActionID: "act-goal"}); err != nil {
		t.Fatalf("SendMessage /goal failed: %v", err)
	}
	waitThreadIdle(t, b, ctx, threadID)

	if _, err := b.SendMessage(ctx, wire.SendMessageParams{ThreadID: threadID, Text: "普通消息", ActionID: "act-normal"}); err != nil {
		t.Fatalf("SendMessage normal failed: %v", err)
	}
	waitThreadIdle(t, b, ctx, threadID)

	mu.Lock()
	got := append([]string(nil), decorated...)
	mu.Unlock()
	if len(got) != 2 {
		t.Fatalf("expected 2 decorator calls, got %d", len(got))
	}

	goalPrompt := got[0]
	if !strings.HasPrefix(goalPrompt, "/goal ") {
		t.Errorf("plan mode /goal prompt passed to decorator must start with %q, got: %q", "/goal ", goalPrompt)
	}
	if !strings.Contains(goalPrompt, "当前为 Plan 模式") || !strings.Contains(goalPrompt, "修复 X") {
		t.Errorf("plan mode /goal prompt missing plan prefix or body, got: %q", goalPrompt)
	}
	if strings.Contains(strings.TrimPrefix(goalPrompt, "/goal "), "/goal") {
		t.Errorf("plan mode /goal prompt must not keep literal /goal in body, got: %q", goalPrompt)
	}

	normalPrompt := got[1]
	if strings.HasPrefix(normalPrompt, "/goal") {
		t.Errorf("normal prompt passed to decorator must not start with /goal, got: %q", normalPrompt)
	}
	if !strings.Contains(normalPrompt, "当前为 Plan 模式") || !strings.Contains(normalPrompt, "普通消息") {
		t.Errorf("normal plan mode prompt missing plan prefix or body, got: %q", normalPrompt)
	}
}
