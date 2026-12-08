package mcodeui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestErrorSummaryLine 验证错误行摘要只取首行、压缩空白，并在超过字数上限时截断加省略号。
func TestErrorSummaryLine(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"空文本", "", ""},
		{"只有空白", "  \n\t\n ", ""},
		{"单行去首尾空白", "  boom  ", "boom"},
		{"多行只取首行", "第一行\n第二行", "第一行"},
		{"行尾换行不算多行", "boom\n", "boom"},
		{"行内空白压成一个空格", "a   b\tc", "a b c"},
		{"正好上限不截断", strings.Repeat("错", errorSummaryMaxRunes), strings.Repeat("错", errorSummaryMaxRunes)},
		{"超过上限截断", strings.Repeat("错", errorSummaryMaxRunes+1), strings.Repeat("错", errorSummaryMaxRunes) + "…"},
	}
	for _, tc := range cases {
		if got := errorSummaryLine(tc.text); got != tc.want {
			t.Fatalf("%s: errorSummaryLine(%q) = %q, want %q", tc.name, tc.text, got, tc.want)
		}
	}
}

// TestErrorNeedsDetailToggle 验证「详情」开关的判定：超过一行或超过字数上限时才显示。
func TestErrorNeedsDetailToggle(t *testing.T) {
	cases := []struct {
		name string
		text string
		want bool
	}{
		{"空文本", "", false},
		{"单行短文本", "连接失败", false},
		{"单行末尾换行", "连接失败\n", false},
		{"多行文本", "连接失败\n第二行细节", true},
		{"首行为空、实际只有一行", "\n第二行细节", false},
		{"正好上限", strings.Repeat("错", errorSummaryMaxRunes), false},
		{"超过上限", strings.Repeat("错", errorSummaryMaxRunes+1), true},
	}
	for _, tc := range cases {
		if got := errorNeedsDetailToggle(tc.text); got != tc.want {
			t.Fatalf("%s: errorNeedsDetailToggle(%q) = %v, want %v", tc.name, tc.text, got, tc.want)
		}
	}
}

// TestErrorIsLastMessage 验证「这条错误是否是会话最后一条消息」的判定。
func TestErrorIsLastMessage(t *testing.T) {
	messages := []Message{
		{ID: "u1", Role: "user", Text: "跑一下"},
		{ID: "e1", Role: "error", Text: "失败了"},
	}
	if !errorIsLastMessage(messages, messages[1]) {
		t.Fatalf("末条错误应判定为最后一条消息")
	}
	if errorIsLastMessage(messages, messages[0]) {
		t.Fatalf("非末条消息不应判定为最后一条")
	}
	if errorIsLastMessage(nil, messages[1]) {
		t.Fatalf("空消息列表不应判定为最后一条")
	}
	if errorIsLastMessage(messages, Message{Role: "error", Text: "无 ID"}) {
		t.Fatalf("没有 ID 的消息不应判定为最后一条")
	}
}

// TestUIReview4ErrorRowLastMessageRetry 验证 renderErrorMessage 直接读取会话消息末尾判定是否显示「继续」。
func TestUIReview4ErrorRowLastMessageRetry(t *testing.T) {
	s := newChatState(NewFakeClient())
	t.Cleanup(s.close)
	errLast := Message{ID: "e2", Role: "assistant", Kind: "error", Text: "最后一条失败"}
	errOlder := Message{ID: "e1", Role: "assistant", Kind: "error", Text: "早期失败"}
	s.mu.Lock()
	s.selectedThreadID = "t1"
	s.messages = []Message{
		{ID: "u1", Role: "user", Text: "跑一下"},
		errOlder,
		errLast,
	}
	s.mu.Unlock()

	ttLast := ui.NewTester(func() {
		renderErrorMessage(s, errLast)
	}, 600, 200)
	ttLast.Frame()
	if !hasText(ttLast, "继续") {
		t.Fatalf("最后一条错误应显示「继续」，当前文案: %q", ttLast.Texts())
	}

	ttOlder := ui.NewTester(func() {
		renderErrorMessage(s, errOlder)
	}, 600, 200)
	ttOlder.Frame()
	if hasText(ttOlder, "继续") {
		t.Fatalf("非最后一条错误不应显示「继续」，当前文案: %q", ttOlder.Texts())
	}
}
