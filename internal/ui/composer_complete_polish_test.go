package mcodeui

import (
	"testing"
)

// 没有匹配项时面板保留，按补全类型显示空态文案，而不是整块消失。
func TestCompletionEmptyStateKeepsPanel(t *testing.T) {
	tests := []struct {
		name     string
		draft    string
		clickTab string
		want     string
	}{
		{name: "文件", draft: "@zzz_no_such_file", want: "没有匹配的文件"},
		{name: "会话", draft: "@zzz_no_such_thread", clickTab: "会话", want: "没有匹配的会话"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newChatState(NewFakeClient())
			tester := composerTester(s)
			tester.Type(tt.draft)
			if tt.clickTab != "" {
				waitFor(t, tester, func() bool { return hasText(tester, tt.clickTab) })
				if err := tester.Click(tt.clickTab); err != nil {
					t.Fatalf("click tab %q: %v", tt.clickTab, err)
				}
			}
			waitFor(t, tester, func() bool { return hasText(tester, tt.want) })
			if _, ok := tester.Find(tt.want); !ok {
				t.Fatalf("empty state %q missing, texts: %q", tt.want, tester.Texts())
			}
			s.mu.Lock()
			kind := s.completionKind
			s.mu.Unlock()
			if kind != completionMention {
				t.Fatalf("panel must stay open, kind = %v", kind)
			}
		})
	}
}

// 叶子候选面板底部带键位页脚，空态时也在。
func TestCompletionPanelFooter(t *testing.T) {
	s := newChatState(NewFakeClient())
	s.commandsCache["t1"] = []SlashCommand{{Name: "plan"}}
	tester := composerTester(s)
	tester.Type("/pl")
	waitFor(t, tester, func() bool { return hasText(tester, "/plan") })

	for _, label := range []string{"↑↓ 选择", "Tab 补全", "↵ 确认", "esc 关闭"} {
		if _, ok := tester.Find(label); !ok {
			t.Fatalf("footer hint %q missing, texts: %q", label, tester.Texts())
		}
	}
}
