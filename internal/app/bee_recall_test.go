package app

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"mcode/internal/nmem"
)

func TestFormatBeeRecall(t *testing.T) {
	t.Run("跳过已废弃记忆并保留普通格式", func(t *testing.T) {
		memories := []nmem.Memory{
			{
				Title:    nmem.DeprecatedTitlePrefix + " 旧约定",
				UnitType: "decision",
				Content:  "不该出现的旧记忆",
			},
			{
				Title:    "  " + nmem.DeprecatedTitlePrefix + " 带空白前缀的旧记忆",
				UnitType: "fact",
				Content:  "也不该出现",
			},
			{
				Title:    "标题",
				UnitType: "decision",
				Content:  "摘要\n换行会压成空格",
			},
			{
				Title:   "",
				Content: "无类型与空标题回落",
			},
		}

		got := formatBeeRecall(memories)
		want := "- **标题** (decision): 摘要 换行会压成空格\n- **Untitled memory**: 无类型与空标题回落"
		if got != want {
			t.Fatalf("formatBeeRecall() = %q, want %q", got, want)
		}
		if strings.Contains(got, nmem.DeprecatedTitlePrefix) {
			t.Fatalf("output must not contain deprecated prefix %q: %q", nmem.DeprecatedTitlePrefix, got)
		}
	})

	t.Run("超长总预算按条装填不截断行且继续尝试后续短记忆", func(t *testing.T) {
		longTitle := func(idx int, length int) string {
			return fmt.Sprintf("条%d_%s", idx, strings.Repeat("甲", length))
		}
		memories := []nmem.Memory{
			{
				Title:    longTitle(1, 1400),
				UnitType: "context",
				Content:  "第一条较长记忆",
			},
			{
				Title:    longTitle(2, 1400),
				UnitType: "context",
				Content:  "第二条较长记忆",
			},
			{
				Title:    longTitle(3, 500),
				UnitType: "context",
				Content:  "第三条超出剩余预算应跳过",
			},
			{
				Title:    "短记忆",
				UnitType: "learning",
				Content:  "第三条放不下时第四条仍应放入",
			},
		}

		expectedLines := make(map[string]bool, len(memories))
		for _, m := range memories {
			line := formatBeeRecall([]nmem.Memory{m})
			if line == "" {
				t.Fatalf("single memory %q rendered empty", m.Title)
			}
			expectedLines[line] = true
		}

		got := formatBeeRecall(memories)
		if gotRunes := utf8.RuneCountInString(got); gotRunes > beeRecallMaxRunes {
			t.Fatalf("output rune count = %d, want <= %d", gotRunes, beeRecallMaxRunes)
		}

		lines := strings.Split(got, "\n")
		if len(lines) != 3 {
			t.Fatalf("expected 3 lines (1, 2, 4), got %d:\n%s", len(lines), got)
		}
		for i, line := range lines {
			if !expectedLines[line] {
				t.Fatalf("line %d is not a complete rendered item (truncated or malformed): %q", i, line)
			}
		}
		if !strings.Contains(got, "- **短记忆** (learning): 第三条放不下时第四条仍应放入") {
			t.Fatalf("expected trailing short memory to be included, got:\n%s", got)
		}
		if strings.Contains(got, "第三条超出剩余预算应跳过") {
			t.Fatalf("expected oversized item 3 to be skipped, got:\n%s", got)
		}
	})
}
