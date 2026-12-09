package mcodeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"mcode/internal/git"
)

// 真机上祖先 OnKey 返回 true 会让后端丢掉该键的文字（mygo ui/input.go 的 Handled），
// Tester.Type 只发 TextInput 绕过了这条路径，所以用按键的副作用断言祖先没有吞键。
func TestGitCommitComposerAcceptsTyping(t *testing.T) {
	const text = "fix jk v ok"
	s, ps, base := gitPaneTestState(t)
	root := t.TempDir()
	base.state = GitState{WorkDir: root, Branch: "main"}
	base.entries = []git.StatusEntry{{Path: "a.go", Worktree: 'M'}, {Path: "b.go", Worktree: 'M'}}
	s.client = &gitChangesFakeClient{gitPaneFakeClient: base}
	base.SetReviewSnapshot("git-test", "uncommitted", "", "", ReviewSnapshot{
		Scope: "uncommitted", HeadRevision: "head",
		Files: []ReviewFile{{Path: "a.go", Status: "M", Additions: 1}, {Path: "b.go", Status: "M", Additions: 1}},
	})
	ps.mu.Lock()
	ps.state, ps.entries = base.state, base.entries
	ps.mu.Unlock()
	st := gitChangesStateFor(ps)
	st.mu.Lock()
	st.root = root
	st.mu.Unlock()
	dp := getDiffPanelState(s)
	dp.scope = "all"

	tt := ui.NewTester(func() { renderReviewPanel(s, dp) }, 900, 700)
	waitFor(t, tt, func() bool { return hasText(tt, "提交") && hasText(tt, "b.go") })
	selected := func() string {
		diffPanelMu.Lock()
		defer diffPanelMu.Unlock()
		return dp.selectedPath
	}
	reads := func() int {
		diffPanelMu.Lock()
		defer diffPanelMu.Unlock()
		return len(dp.readKeys)
	}
	if err := tt.Click("提交信息"); err != nil {
		t.Fatal(err)
	}
	before, sel, nread := st.draftSig.Peek(), selected(), reads()
	tt.Type(text)
	for _, k := range []ui.Key{ui.KeyJ, ui.KeyBracketRight, ui.KeyV, ui.KeySpace} {
		tt.Key(0, k)
	}
	if got := st.draftSig.Peek(); got != before+text {
		t.Fatalf("草稿 = %q，期望 %q", got, before+text)
	}
	if selected() != sel || reads() != nread {
		t.Fatalf("焦点在提交框时审阅快捷键吞了键入: selected %q→%q, reads %d→%d", sel, selected(), nread, reads())
	}

	// 焦点不在输入框时快捷键照常生效。
	if err := tt.Focus("a.go"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyJ)
	if selected() == sel {
		t.Fatal("焦点不在输入框时 j 未切换文件")
	}
}
