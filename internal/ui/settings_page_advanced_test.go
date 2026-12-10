package mcodeui

import (
	"testing"
)

func TestSettingsAdvancedPage_Sections(t *testing.T) {
	if _, ok := settingsTreePageOf("advanced"); ok {
		t.Fatal("旧高级页不应再注册")
	}
	for pageID, want := range map[string]struct{ id, title string }{
		"data":          {"advanced.data", "高级 · 自动清理策略"},
		"conversation":  {"advanced.conversation", "高级"},
		"swarm":         {"sec-steward-advanced", "高级"},
		"sourceControl": {"advanced.kanban", "高级"},
		"extensions":    {"advanced.artifact", "高级"},
	} {
		page, ok := settingsTreePageOf(pageID)
		if !ok || len(page.Sections) == 0 {
			t.Fatalf("页面 %q 未注册或没有分节", pageID)
		}
		section := page.Sections[len(page.Sections)-1]
		if section.ID != want.id || section.Title != want.title {
			t.Errorf("页面 %q 最后分节 = %q %q", pageID, section.ID, section.Title)
		}
	}
}
