package mcodeui

import (
	"regexp"
	"testing"
)

func TestSettingsTitlesEnglishNoHan(t *testing.T) {
	useTestLocale(t, "en")
	hanRe := regexp.MustCompile(`[\x{4e00}-\x{9fff}]`)

	checkTitle := func(pageID, sectionID, rawTitle, rawKey, resolved string) {
		t.Helper()
		if rawTitle == "" && rawKey == "" {
			return
		}
		if resolved == "" || hanRe.MatchString(resolved) {
			t.Errorf("英文界面标题包含汉字或为空: page=%q section=%q resolvedTitle=%q", pageID, sectionID, resolved)
		}
	}

	seenPages := make(map[string]bool)
	for _, nav := range settingsPages() {
		p, ok := settingsTreePageOf(nav.id)
		if !ok {
			t.Errorf("settingsPages() 页面 %q 未注册到 settingsTreePages()", nav.id)
			continue
		}
		seenPages[p.ID] = true
		checkTitle(p.ID, "", p.Title, p.TitleKey, p.resolvedTitle())
		for _, sec := range p.Sections {
			checkTitle(p.ID, sec.ID, sec.Title, sec.TitleKey, sec.resolvedTitle())
		}
	}

	for _, p := range settingsTreePages() {
		if seenPages[p.ID] {
			continue
		}
		checkTitle(p.ID, "", p.Title, p.TitleKey, p.resolvedTitle())
		for _, sec := range p.Sections {
			checkTitle(p.ID, sec.ID, sec.Title, sec.TitleKey, sec.resolvedTitle())
		}
	}

	for _, sh := range settingsTreeSheets() {
		checkTitle("sheet:"+sh.ID, "", sh.Title, sh.TitleKey, sh.resolvedTitle())
		for _, sec := range sh.Sections {
			checkTitle("sheet:"+sh.ID, sec.ID, sec.Title, sec.TitleKey, sec.resolvedTitle())
		}
	}
}
