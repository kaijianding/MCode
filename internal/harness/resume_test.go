package harness

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// platformPath rewrites a Unix-style absolute path into the path shape the
// running platform really uses. Windows users have drive-letter paths, so
// those tests feed such paths instead of Unix paths that filepath.IsAbs
// rejects there.
func platformPath(p string) string {
	if runtime.GOOS != "windows" {
		return p
	}
	return filepath.FromSlash("C:" + p)
}

func TestFormatResumeCommand(t *testing.T) {
	cases := []struct{ provider, binary, session, want string }{
		{"omp", "/usr/local/bin/omp", "/tmp/a.jsonl", "/usr/local/bin/omp --resume /tmp/a.jsonl"},
		{"pi", "pi", "/tmp/b.json", "pi --session /tmp/b.json"},
		{"omp", "/usr/local/bin/omp", "a b.jsonl", "/usr/local/bin/omp --resume 'a b.jsonl'"},
		{"claude", "claude", "sess-1", "claude --resume sess-1"},
		{"commandcode", "cc", "sess-2", "cc --resume sess-2"},
		{"codex", "/usr/local/bin/codex", "01a1d5e6-8759-7cf3-a032-6ee06dfae989", "/usr/local/bin/codex resume 01a1d5e6-8759-7cf3-a032-6ee06dfae989"},
		{"droid", "droid", "sess-d", "droid --resume sess-d"},
		{"devin", "devin", "sess-v", "devin --resume sess-v"},
		{"OMP", "omp", "/tmp/a.jsonl", "omp --resume /tmp/a.jsonl"},
		{"copilot", "copilot", "sess-c", ""},
		{"cursor", "cursor-agent", "chat-1", "cursor-agent --resume chat-1"},
		{"cline", "cline", "sess-cl", "cline --id sess-cl"},
		{"opencode", "opencode", "ses_1", "opencode --session ses_1"},
		{"grok", "grok", "sess-g", "grok --resume sess-g"},
		{"agy", "agy", "conv-1", "agy --conversation conv-1"},
		{"acme", "acme", "abc", ""},
		{"omp", "", "/tmp/a.jsonl", ""},
		{"omp", "/usr/local/bin/omp", "", ""},
	}
	for _, c := range cases {
		if got := FormatResumeCommand(c.provider, c.binary, c.session); got != c.want {
			t.Errorf("FormatResumeCommand(%q, %q, %q) = %q, want %q", c.provider, c.binary, c.session, got, c.want)
		}
	}
}

func TestRegisterResumeTemplateOverridesDefault(t *testing.T) {
	RegisterResumeTemplate("acme", "--resume sessionid")
	RegisterResumeTemplate("claude", "--resume sessionid --fork")
	t.Cleanup(func() {
		RegisterResumeTemplate("acme", "")
		RegisterResumeTemplate("claude", "")
	})
	if got := FormatResumeCommand("acme", "acme", "abc"); got != "acme --resume abc" {
		t.Fatalf("override = %q", got)
	}
	if got := FormatResumeCommand("claude", "claude", "sess-1"); got != "claude --resume sess-1 --fork" {
		t.Fatalf("claude override = %q", got)
	}
	RegisterResumeTemplate("claude", "")
	if got := FormatResumeCommand("claude", "claude", "sess-1"); got != "claude --resume sess-1" {
		t.Fatalf("cleared override = %q", got)
	}
}

func TestFormatResumeCommandIn(t *testing.T) {
	RegisterResumeTemplate("acme", "--resume sessionid")
	t.Cleanup(func() {
		RegisterResumeTemplate("acme", "")
	})
	cases := []struct {
		dir, provider, binary, session string
		powershell                     bool
		want                           string
	}{
		{platformPath("/tmp/proj"), "acme", "acme", "sess-1", false, "cd " + shellQuote(platformPath("/tmp/proj")) + " && acme --resume sess-1"},
		{platformPath("/Users/me/My Project"), "omp", "omp", "sess", false, "cd " + shellQuote(platformPath("/Users/me/My Project")) + " && omp --resume sess"},
		{platformPath("/Users/admin/dev/MCode"), "omp", platformPath("/Users/admin/.local/bin/omp"), platformPath("/Users/admin/.omp/agent/sessions/-dev-MCode/2026-11-14T19-40-31-657Z_01a1db93-6229-72c9-859f-f853c3d99352.jsonl"), false, "cd " + shellQuote(platformPath("/Users/admin/dev/MCode")) + " && " + shellQuote(platformPath("/Users/admin/.local/bin/omp")) + " --resume 01a1db93-6229-72c9-859f-f853c3d99352"},
		{platformPath("/tmp"), "omp", "omp", platformPath("/tmp/a.jsonl"), false, "cd " + shellQuote(platformPath("/tmp")) + " && omp --resume " + shellQuote(platformPath("/tmp/a.jsonl"))},
		{"", "omp", "omp", "sess", false, "omp --resume sess"},
		{platformPath("/tmp"), "copilot", "copilot", "sess", false, ""},
		{platformPath("/tmp/proj"), "acme", "acme", "sess-1", true, "cd " + powershellQuote(platformPath("/tmp/proj")) + "; acme --resume sess-1"},
		{platformPath("/Users/me/My Project"), "omp", "omp", "sess", true, "cd " + powershellQuote(platformPath("/Users/me/My Project")) + "; omp --resume sess"},
		{platformPath("/Users/me/O'Reilly"), "omp", "omp", "sess", true, "cd " + powershellQuote(platformPath("/Users/me/O'Reilly")) + "; omp --resume sess"},
		{platformPath("/tmp/proj"), "omp", platformPath("/a b/omp"), "sess", true, "cd " + powershellQuote(platformPath("/tmp/proj")) + "; & " + powershellQuote(platformPath("/a b/omp")) + " --resume sess"},
		{platformPath("/tmp/proj"), "omp", "omp", "a'b.jsonl", true, "cd " + powershellQuote(platformPath("/tmp/proj")) + "; omp --resume 'a''b.jsonl'"},
		{"", "omp", "omp", "sess", true, "omp --resume sess"},
		{"", "omp", platformPath("/a b/omp"), "sess", true, "& " + powershellQuote(platformPath("/a b/omp")) + " --resume sess"},
		{platformPath("/tmp"), "copilot", "copilot", "sess", true, ""},
	}
	for _, c := range cases {
		if got := FormatResumeCommandIn(c.dir, c.provider, c.binary, c.session, c.powershell); got != c.want {
			t.Errorf("FormatResumeCommandIn(%q, %q, %v) = %q, want %q", c.dir, c.provider, c.powershell, got, c.want)
		}
	}
}

func TestFormatResumeCommandQuotesBinary(t *testing.T) {
	cases := []struct{ provider, binary, session, want string }{
		{"claude", "/Users/me/Application Support/bin/claude", "sess-1", "'/Users/me/Application Support/bin/claude' --resume sess-1"},
		{"omp", "/Users/me/My Tools/omp", "a b.jsonl", "'/Users/me/My Tools/omp' --resume 'a b.jsonl'"},
		{"claude", "/usr/local/bin/claude", "sess-1", "/usr/local/bin/claude --resume sess-1"},
		{"claude", "claude", "sess-1", "claude --resume sess-1"},
	}
	for _, c := range cases {
		if got := FormatResumeCommand(c.provider, c.binary, c.session); got != c.want {
			t.Errorf("FormatResumeCommand(%q, %q, %q) = %q, want %q", c.provider, c.binary, c.session, got, c.want)
		}
	}
}

func TestFormatResumeCommandVibe(t *testing.T) {
	if got, want := FormatResumeCommand("vibe", platformPath("/Users/x/.local/bin/vibe-acp"), "abc"), shellQuote(platformPath("/Users/x/.local/bin/vibe"))+" --resume abc"; got != want {
		t.Errorf("FormatResumeCommand(vibe, /Users/x/.local/bin/vibe-acp, abc) = %q, want %q", got, want)
	}
	if got, want := FormatResumeCommand("vibe", platformPath("/Users/x/My Tools/vibe-acp"), "abc"), shellQuote(platformPath("/Users/x/My Tools/vibe"))+" --resume abc"; got != want {
		t.Errorf("FormatResumeCommand(vibe, /Users/x/My Tools/vibe-acp, abc) = %q, want %q", got, want)
	}
	got := FormatResumeCommand("vibe", "vibe-acp", "abc")
	if !strings.HasPrefix(got, "vibe ") || got != "vibe --resume abc" {
		t.Errorf("FormatResumeCommand(vibe, vibe-acp, abc) = %q, want vibe --resume abc", got)
	}
}
