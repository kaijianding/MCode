package textgen

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCleanTitleEnglishWordBoundary(t *testing.T) {
	// 英文长标题超过 60 rune 时按最后一个空格边界截断，不切断单词。
	exact60 := "Refactor authentication middleware and session token refresh logic for mobile clients"
	if got := CleanTitle(exact60); got != "Refactor authentication middleware and session token refresh" {
		t.Fatalf("CleanTitle(%q) = %q, want %q", exact60, got, "Refactor authentication middleware and session token refresh")
	}

	midWord := "Implement distributed rate limiting across gateway cluster instances"
	got := CleanTitle(midWord)
	want := "Implement distributed rate limiting across gateway cluster"
	if got != want {
		t.Fatalf("CleanTitle(%q) = %q, want %q", midWord, got, want)
	}
	if utf8.RuneCountInString(got) > 60 {
		t.Fatalf("英文标题超过 60 rune：%d", utf8.RuneCountInString(got))
	}

	// 截断后末尾残留标点会被清理。
	withPunct := "Build reliable deployment pipeline, monitoring dashboards, alerting rules"
	if got := CleanTitle(withPunct); got != "Build reliable deployment pipeline, monitoring dashboards" {
		t.Fatalf("CleanTitle(%q) = %q", withPunct, got)
	}

	// 无空格的长英文单词退化为硬截断 60 rune。
	noSpace := strings.Repeat("a", 75)
	if got := CleanTitle(noSpace); utf8.RuneCountInString(got) != 60 {
		t.Fatalf("无空格英文长标题应硬截断为 60 rune，实际 %d", utf8.RuneCountInString(got))
	}

	// 含 CJK 字符的长标题保持 30 rune 上限。
	for _, tc := range []struct {
		name  string
		input string
	}{
		{"中文", "这是一个非常非常非常非常非常非常非常非常非常非常非常长的中文标题需要截断"},
		{"中英混排", "修复 authentication middleware 超时问题并且补充完整测试"},
		{"日语假名", "ユーザー認証のセッション管理とリフレッシュ処理を修正する長いタイトル"},
		{"韩语谚文", "사용자 인증 세션 관리와 토큰 갱신 로직을 수정하는 아주 긴 제목입니다"},
	} {
		got := CleanTitle(tc.input)
		if n := utf8.RuneCountInString(got); n != 30 {
			t.Errorf("%s长标题应截断为 30 rune，实际 %d (%q)", tc.name, n, got)
		}
	}
}
