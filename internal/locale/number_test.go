package locale

import "testing"

func TestIdentifierNumbersUngrouped(t *testing.T) {
	tests := []struct {
		key string
		kv  []any
		en  string
		zh  string
	}{
		{
			key: "menuChatN",
			kv:  []any{"n", 1000},
			en:  "Chat 1000",
			zh:  "会话 1000",
		},
		{
			key: "gitDiffTurnN",
			kv:  []any{"n", 1234},
			en:  "Turn 1234",
			zh:  "第 1234 轮",
		},
		{
			key: "gitConflictRegionIndex",
			kv:  []any{"current", 1000, "total", 2000},
			en:  "1000/2000",
			zh:  "第 1000/2000 处",
		},
		{
			key: "gitConflictRegionChoiceLabel",
			kv:  []any{"index", 1000, "choice", "Current"},
			en:  "Conflict 1000: Current",
			zh:  "第 1000 处 Current",
		},
		{
			key: "gitPRNumberCreated",
			kv:  []any{"number", 1234},
			en:  "#1234 Created",
			zh:  "#1234 已创建",
		},
		{
			key: "gitPRWorktreeKept",
			kv:  []any{"number", 1234, "reason", "dirty"},
			en:  "Kept worktree for PR #1234: dirty",
			zh:  "已保留 PR #1234 的工作区：dirty",
		},
		{
			key: "gitPRResolveThreadTitle",
			kv:  []any{"number", 1234},
			en:  "Resolve PR #1234 Conflicts",
			zh:  "解决 PR #1234 冲突",
		},
		{
			key: "gitPRReviewThreadTitle",
			kv:  []any{"number", 1234},
			en:  "Review PR #1234",
			zh:  "审查 PR #1234",
		},
		{
			key: "gitPRChatCreated",
			kv:  []any{"number", 1234},
			en:  "Chat created for PR #1234",
			zh:  "PR #1234 的会话已创建",
		},
		{
			key: "gitPRViewItemAria",
			kv:  []any{"number", 1234, "title", "Fix"},
			en:  "View PR #1234 Fix",
			zh:  "查看 PR #1234 Fix",
		},
		{
			key: "gitPRReviewSelectItem",
			kv:  []any{"n", 1000},
			en:  "Select item 1000",
			zh:  "选择第 1000 条",
		},
		{
			key: "gitPRReviewRestoreItem",
			kv:  []any{"n", 1000},
			en:  "Restore item 1000",
			zh:  "恢复第 1000 条",
		},
		{
			key: "gitPRReviewFixItemWithAgent",
			kv:  []any{"n", 1000},
			en:  "Fix item 1000 with Agent",
			zh:  "让 agent 修复第 1000 条",
		},
		{
			key: "gitPRReviewSendItemToPR",
			kv:  []any{"n", 1000},
			en:  "Send item 1000 to PR",
			zh:  "将第 1000 条发到 PR",
		},
		{
			key: "gitPRReviewIgnoreItem",
			kv:  []any{"n", 1000},
			en:  "Ignore item 1000",
			zh:  "忽略第 1000 条",
		},
		{
			key: "gitReviewSideBySideTooltip",
			kv:  []any{"width", 1200},
			en:  "Available when pane is wider than 1200px",
			zh:  "面板宽于 1200 时可用",
		},
		{
			key: "gitJumpToLocation",
			kv:  []any{"path", "a.go", "line", 1234},
			en:  "Jump to a.go:1234",
			zh:  "跳转到 a.go:1234",
		},
		{
			key: "setCoreNumberRangeError",
			kv:  []any{"min", 1024, "max", 65535},
			en:  "Enter an integer between 1024 and 65535",
			zh:  "请输入 1024–65535 之间的整数",
		},
	}

	for _, tc := range tests {
		t.Run(tc.key, func(t *testing.T) {
			if got := In("en").T(tc.key, tc.kv...); got != tc.en {
				t.Errorf("In(en).T(%q) = %q, want %q", tc.key, got, tc.en)
			}
			if got := In("zh-Hans").T(tc.key, tc.kv...); got != tc.zh {
				t.Errorf("In(zh-Hans).T(%q) = %q, want %q", tc.key, got, tc.zh)
			}
		})
	}
}
