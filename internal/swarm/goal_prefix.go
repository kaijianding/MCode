package swarm

import (
	"strings"
	"unicode"
)

// StripGoalPrefix 判断用户原文是否以 /goal 开头（整条等于 /goal，或 /goal 后接空白），
// 是则去掉前缀返回剩余正文；剩余为空时改为继续当前任务的固定提示。
func StripGoalPrefix(prompt string) (string, bool) {
	trimmed := strings.TrimSpace(prompt)
	rest, ok := strings.CutPrefix(trimmed, "/goal")
	if !ok || (rest != "" && !unicode.IsSpace([]rune(rest)[0])) {
		return prompt, false
	}
	if rest = strings.TrimSpace(rest); rest == "" {
		rest = "Continue the current task until it is fully done."
	}
	return rest, true
}
