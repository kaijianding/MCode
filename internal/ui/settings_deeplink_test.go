package mcodeui

import (
	"github.com/egoist/mygo/ui"
	"testing"
)

func TestNormalizeSettingsPageID(t *testing.T) {
	cases := map[string]string{
		"providers": "models", "steward": "swarm", "openIn": "general",
		"quickReplies": "conversation", "sourceControl": "sourceControl", "storage": "data", "archive": "conversation",
		"shortcuts": "general", "about": "about", "skills": "extensions",
		"mcp": "extensions", "nowledge": "extensions", "artifact": "extensions",
		"general": "general", "appearance": "appearance", "data": "data", "conversation": "conversation",
		"models": "models", "magpie": "magpie", "swarm": "swarm", "extensions": "extensions",
		"workbench": "sourceControl", "kanban": "sourceControl", "project": "project", "remote": "remote", "advanced": "general", "": "",
	}
	for id, want := range cases {
		if got := normalizeSettingsPageID(id); got != want {
			t.Errorf("normalizeSettingsPageID(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestSettingsLegacyPageDeepLinks(t *testing.T) {
	for _, tc := range []struct{ id, page, sheet, jump string }{
		{"shortcuts", "general", "shortcuts", ""},
		{"quickReplies", "conversation", "quick-replies", ""},
		{"appearance", "appearance", "", ""},
		{"steward", "swarm", "", ""},
		{"nowledge", "extensions", "", "row-memory-backend"},
		{"sourceControl", "sourceControl", "", ""},
		{"storage", "data", "", "row-storage-cleanup"},
		{"archive", "conversation", "archive", ""},
		{"openIn", "general", "open-in", ""},
	} {
		t.Run(tc.id, func(t *testing.T) {
			st := NewSettingsState(settingsTestDir(t), nil, nil)
			tt := ui.NewTester(func() { renderSettingsDetail(st) }, 1400, 4200)
			st.OpenPage(tc.id)
			if tc.jump != "" && st.jumpToItemID != tc.jump {
				t.Fatalf("OpenPage(%q) jumpToItemID=%q, want %q", tc.id, st.jumpToItemID, tc.jump)
			}
			tt.Frame()
			sheet, _ := settingsTreeSheetState(st)
			if st.currentPage != tc.page || sheet != tc.sheet {
				t.Fatalf("page=%q sheet=%q, want %q %q", st.currentPage, sheet, tc.page, tc.sheet)
			}
		})
	}
}

func TestSettingsAdvanced_SearchIdle(t *testing.T) {
	st := NewSettingsState(settingsTestDir(t), nil, nil)
	st.open = true
	st.navSearch.Set("空闲")
	tt := ui.NewTester(func() { renderSettingsNav(st) }, 1000, 2500)
	tt.Frame()
	if !hasText(tt, "同步编排子代理会话") {
		t.Fatal("未命中扩展页的同步编排子代理会话")
	}
	if err := tt.Click("同步编排子代理会话"); err != nil {
		t.Fatal(err)
	}
	if st.currentPage != "extensions" {
		t.Fatalf("搜索命中后页面为 %q", st.currentPage)
	}
}
