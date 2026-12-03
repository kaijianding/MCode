package swarm

import "testing"

// TestStripGoalPrefix 验证 /goal 的判定边界：仅整条等于 /goal 或其后接空白才算。
func TestStripGoalPrefix(t *testing.T) {
	cases := []struct {
		in   string
		want string
		goal bool
	}{
		{"/goal 修复 X", "修复 X", true},
		{"  /goal\n多行\n正文 ", "多行\n正文", true},
		{"/goal", "Continue the current task until it is fully done.", true},
		{"/goalpost 别的命令", "/goalpost 别的命令", false},
		{"请 /goal 修复", "请 /goal 修复", false},
		{"普通消息", "普通消息", false},
	}
	for _, c := range cases {
		got, goal := StripGoalPrefix(c.in)
		if got != c.want || goal != c.goal {
			t.Errorf("StripGoalPrefix(%q) = %q, %v，期望 %q, %v", c.in, got, goal, c.want, c.goal)
		}
	}
}
