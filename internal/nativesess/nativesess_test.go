package nativesess

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, path, content string, mtime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

func claudeLines(cwd, prompt string) string {
	return fmt.Sprintf(`{"type":"summary","summary":"x"}
not json at all
{"type":"user","cwd":%q,"isMeta":true,"message":{"role":"user","content":"meta"}}
{"type":"user","cwd":%q,"message":{"role":"user","content":[{"type":"tool_result","content":"r"}]}}
{"type":"user","cwd":%q,"message":{"role":"user","content":%q}}
`, cwd, cwd, cwd, prompt)
}

func codexLines(id, cwd, prompt string) string {
	return fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q,"cwd":%q}}
bad line
{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>x</environment_context>"}]}}
{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":%q}]}}
`, id, cwd, prompt)
}

func TestList(t *testing.T) {
	home := t.TempDir()
	project := "/work/proj"
	now := time.Now()
	long := strings.Repeat("长", 120)

	claudeDir := filepath.Join(home, ".claude", "projects", "-work-proj")
	writeFile(t, filepath.Join(claudeDir, "c-old.jsonl"), claudeLines(project, "  fix\n\tthe   bug  "), now.Add(-3*time.Hour))
	writeFile(t, filepath.Join(claudeDir, "c-long.jsonl"), claudeLines(project, long), now.Add(-1*time.Hour))
	writeFile(t, filepath.Join(claudeDir, "c-empty.jsonl"), `{"type":"summary"}`+"\n", now)
	// 目录名编码有损："/work.proj" 与 "/work/proj" 同名，但 cwd 不同，不能出现。
	writeFile(t, filepath.Join(claudeDir, "c-collide.jsonl"), claudeLines("/work.proj", "secret"), now)
	writeFile(t, filepath.Join(home, ".claude", "projects", "-work-other", "c-other.jsonl"), claudeLines("/work/other", "other claude"), now)

	codexDir := filepath.Join(home, ".codex", "sessions", "2026", "12", "03")
	writeFile(t, filepath.Join(codexDir, "rollout-2026-12-03T10-00-00-x1.jsonl"), codexLines("x1", project, "codex task"), now.Add(-2*time.Hour))
	writeFile(t, filepath.Join(codexDir, "rollout-2026-12-03T11-00-00-x2.jsonl"), codexLines("x2", "/work/other", "other codex"), now)
	writeFile(t, filepath.Join(codexDir, "notes.jsonl"), codexLines("x3", project, "not a rollout"), now)

	got, err := List(home, project)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range got {
		ids = append(ids, s.Agent+":"+s.ID)
	}
	want := []string{"claude:c-long", "codex:x1", "claude:c-old"}
	if strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Fatalf("sessions = %v, want %v", ids, want)
	}
	if got[0].Title != strings.Repeat("长", maxTitle) {
		t.Fatalf("long title not cut to %d runes: %q", maxTitle, got[0].Title)
	}
	if got[1].Title != "codex task" || got[2].Title != "fix the bug" {
		t.Fatalf("titles = %q, %q", got[1].Title, got[2].Title)
	}
	if d := got[2].UpdatedAt.Sub(now.Add(-3 * time.Hour)); d > time.Second || d < -time.Second {
		t.Fatalf("UpdatedAt = %v, want file mtime", got[2].UpdatedAt)
	}
}

func TestListLimit(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".claude", "projects", "-p")
	for i := 0; i < maxSessions+5; i++ {
		writeFile(t, filepath.Join(dir, fmt.Sprintf("s%d.jsonl", i)), claudeLines("/p", "hi"), time.Now().Add(-time.Duration(i)*time.Minute))
	}
	got, err := List(home, "/p")
	if err != nil || len(got) != maxSessions {
		t.Fatalf("len = %d, err = %v", len(got), err)
	}
	if got[0].ID != "s0" {
		t.Fatalf("newest first expected, got %s", got[0].ID)
	}
}

func TestListSkipsMcodeSessions(t *testing.T) {
	home := t.TempDir()
	project := "/work/proj"
	now := time.Now()

	claudeDir := filepath.Join(home, ".claude", "projects", "-work-proj")
	writeFile(t, filepath.Join(claudeDir, "c-normal.jsonl"), claudeLines(project, "normal prompt"), now.Add(-1*time.Hour))
	writeFile(t, filepath.Join(claudeDir, "c-mcode.jsonl"), claudeLines(project, `<mcode_harness_policy version="x"/>`+"\n\nhello"), now)
	// 标记落在 joinPrompt 会跳过的文本块内时，同样要排除整条会话。
	writeFile(t, filepath.Join(claudeDir, "c-mcode-block.jsonl"), fmt.Sprintf(
		`{"type":"user","cwd":%q,"message":{"role":"user","content":[{"type":"text","text":"<system-reminder><workspace_snapshot></workspace_snapshot></system-reminder>"},{"type":"text","text":"real prompt"}]}}`+"\n",
		project,
	), now.Add(-10*time.Minute))

	codexDir := filepath.Join(home, ".codex", "sessions", "2026", "12", "03")
	writeFile(t, filepath.Join(codexDir, "rollout-2026-12-03T10-00-00-x-mcode.jsonl"), codexLines("x-mcode", project, "prefix\n[mcode skill catalog]\nhello"), now.Add(-20*time.Minute))
	writeFile(t, filepath.Join(codexDir, "rollout-2026-12-03T11-00-00-x-skip.jsonl"), fmt.Sprintf(
		`{"type":"session_meta","payload":{"id":"x-skip","cwd":%q}}`+"\n"+
			`{"type":"event_msg","payload":{"type":"user_message","message":"<mcode_harness_policy version=\"x\"/>"}}`+"\n"+
			`{"type":"event_msg","payload":{"type":"user_message","message":"follow up"}}`+"\n",
		project,
	), now.Add(-30*time.Minute))

	got, err := List(home, project)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Agent != AgentClaude || got[0].ID != "c-normal" {
		t.Fatalf("sessions = %+v, want only claude:c-normal", got)
	}
}

func TestClaudeActive(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sleep")
	}
	home := t.TempDir()
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	reaped := false
	defer func() {
		if !reaped {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	reg := func(file string, pid int, session string) {
		writeFile(t, filepath.Join(home, ".claude", "sessions", file), fmt.Sprintf(`{"pid":%d,"sessionId":%q}`, pid, session), time.Now())
	}
	reg("live.json", cmd.Process.Pid, "s-live")
	reg("self.json", os.Getpid(), "s-self") // 自己的进程不算别人在写
	writeFile(t, filepath.Join(home, ".claude", "sessions", "bad.json"), "{", time.Now())

	if !ClaudeActive(home, "s-live") {
		t.Fatal("live process should make the session active")
	}
	if ClaudeActive(home, "s-self") || ClaudeActive(home, "s-none") || ClaudeActive(home, "") {
		t.Fatal("own process, unknown or empty session must not be active")
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	reaped = true
	if ClaudeActive(home, "s-live") {
		t.Fatal("dead process must not make the session active")
	}
}
