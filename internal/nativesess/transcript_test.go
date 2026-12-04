package nativesess

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecentClaude(t *testing.T) {
	home := t.TempDir()
	project := "/work/proj"
	now := time.Now()
	longMsg := strings.Repeat("字", 350)

	lines := strings.Join([]string{
		`{"type":"summary","summary":"skip me"}`,
		fmt.Sprintf(`{"type":"user","cwd":%q,"message":{"role":"user","content":[{"type":"text","text":"<system-reminder>ignored</system-reminder>"},{"type":"text","text":"first   question"}]}}`, project),
		`{"type":"user","cwd":"/work/proj","message":{"role":"user","content":[{"type":"tool_result","content":"tool out"}]}}`,
		`{"type":"assistant","isSidechain":true,"message":{"role":"assistant","content":[{"type":"text","text":"sidechain reply"}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash"}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"first answer"},{"type":"tool_use","id":"t2","name":"Read"},{"type":"text","text":"part two"}]}}`,
		fmt.Sprintf(`{"type":"user","cwd":%q,"message":{"role":"user","content":"second question"}}`, project),
		fmt.Sprintf(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":%q}]}}`, longMsg),
	}, "\n") + "\n"

	path := filepath.Join(home, ".claude", "projects", claudeDirName(project), "sess-1.jsonl")
	writeFile(t, path, lines, now)

	turns, err := Recent(home, project, AgentClaude, "sess-1", 3)
	if err != nil {
		t.Fatalf("Recent error = %v", err)
	}
	if len(turns) != 3 {
		t.Fatalf("len(turns) = %d, want 3 (%+v)", len(turns), turns)
	}
	want := []Turn{
		{Role: "assistant", Text: "first answer part two"},
		{Role: "user", Text: "second question"},
		{Role: "assistant", Text: strings.Repeat("字", maxPreviewRunes) + "…"},
	}
	for i := range want {
		if turns[i] != want[i] {
			t.Fatalf("turn[%d] = %+v, want %+v", i, turns[i], want[i])
		}
	}
}

func TestRecentCodex(t *testing.T) {
	home := t.TempDir()
	project := "/work/proj"
	now := time.Now()

	lines := strings.Join([]string{
		fmt.Sprintf(`{"type":"session_meta","payload":{"id":"cx-1","cwd":%q}}`, project),
		`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>skip</environment_context>"}]}}`,
		`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"hello codex"}]}}`,
		`{"type":"event_msg","payload":{"type":"agent_message","message":"hi   from\ncodex"}}`,
		`{"type":"event_msg","payload":{"type":"user_message","message":"next   step"}}`,
		`{"type":"event_msg","payload":{"type":"agent_message","message":"   "}}`,
		`{"type":"event_msg","payload":{"type":"agent_message","message":"final answer"}}`,
	}, "\n") + "\n"

	path := filepath.Join(home, ".codex", "sessions", "2026", "12", "03", "rollout-2026-12-03T10-00-00-cx-1.jsonl")
	writeFile(t, path, lines, now)

	turns, err := Recent(home, project, AgentCodex, "cx-1", 3)
	if err != nil {
		t.Fatalf("Recent error = %v", err)
	}
	want := []Turn{
		{Role: "assistant", Text: "hi from codex"},
		{Role: "user", Text: "next step"},
		{Role: "assistant", Text: "final answer"},
	}
	if len(turns) != len(want) {
		t.Fatalf("len(turns) = %d, want %d (%+v)", len(turns), len(want), turns)
	}
	for i := range want {
		if turns[i] != want[i] {
			t.Fatalf("turn[%d] = %+v, want %+v", i, turns[i], want[i])
		}
	}
}

func TestRecentRejectsInvalidID(t *testing.T) {
	home := t.TempDir()
	for _, badID := range []string{"../secret", "a/b", `a\b`, "..", ""} {
		if _, err := Recent(home, "/work/proj", AgentClaude, badID, 5); err == nil {
			t.Fatalf("Recent(%q) expected error, got nil", badID)
		}
	}
}
