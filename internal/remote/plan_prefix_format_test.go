package remote

import (
	"context"
	"strings"
	"testing"

	"mcode/internal/harness"
	"mcode/internal/remote/wire"
)

// Plan 回合向所有供应商传递用户友好的计划格式模板，非 Plan 回合不注入该模板。
func TestPlanPrefixUserFacingFormat(t *testing.T) {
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
	b.AddProject(wire.ProjectSummary{ID: "p1", Name: "Proj1", Path: t.TempDir()})

	res, err := b.CreateThread(ctx, wire.ThreadCreateParams{ProjectID: "p1", ActionID: "a1"})
	if err != nil {
		t.Fatalf("CreateThread failed: %v", err)
	}
	threadID := res.ThreadID

	// 1. 默认非 plan 回合
	if _, err := b.SendMessage(ctx, wire.SendMessageParams{ThreadID: threadID, Text: "default turn", ActionID: "act-1"}); err != nil {
		t.Fatalf("SendMessage default turn failed: %v", err)
	}
	waitThreadIdle(t, b, ctx, threadID)

	// 2. plan 模式回合
	if _, err := b.SetThreadComposerPrefs(ctx, threadID, ThreadComposerPrefs{InteractionMode: "plan"}); err != nil {
		t.Fatalf("SetThreadComposerPrefs plan failed: %v", err)
	}
	if _, err := b.SendMessage(ctx, wire.SendMessageParams{ThreadID: threadID, Text: "plan turn", ActionID: "act-2"}); err != nil {
		t.Fatalf("SendMessage plan turn failed: %v", err)
	}
	waitThreadIdle(t, b, ctx, threadID)

	// 3. 单轮覆盖为 build
	build := "build"
	if _, err := b.SendMessage(ctx, wire.SendMessageParams{
		ThreadID: threadID,
		Text:     "build override turn",
		ActionID: "act-3",
		Options:  &wire.ComposerOptions{InteractionMode: &build},
	}); err != nil {
		t.Fatalf("SendMessage build turn failed: %v", err)
	}
	waitThreadIdle(t, b, ctx, threadID)

	// 4. 空 interactionMode 重置为非 plan
	if _, err := b.SetThreadComposerPrefs(ctx, threadID, ThreadComposerPrefs{}); err != nil {
		t.Fatalf("SetThreadComposerPrefs empty failed: %v", err)
	}
	if _, err := b.SendMessage(ctx, wire.SendMessageParams{ThreadID: threadID, Text: "empty mode turn", ActionID: "act-4"}); err != nil {
		t.Fatalf("SendMessage empty mode turn failed: %v", err)
	}
	waitThreadIdle(t, b, ctx, threadID)

	calls := mock.getTurnCalls()
	if len(calls) != 4 {
		t.Fatalf("expected 4 turn calls, got %d", len(calls))
	}

	for _, idx := range []int{0, 2, 3} {
		if strings.Contains(calls[idx].Prompt, "## 执行细节") {
			t.Errorf("non-plan turn %d must not include plan format guide, got prompt: %q", idx+1, calls[idx].Prompt)
		}
	}

	planPrompt := calls[1].Prompt
	for _, want := range []string{
		"仅分析并制定计划",
		"## 你会看到的变化",
		"## 取舍",
		"先用提问工具问用户",
		"## 执行细节",
	} {
		if !strings.Contains(planPrompt, want) {
			t.Errorf("plan turn prompt missing %q, got: %q", want, planPrompt)
		}
	}
}
