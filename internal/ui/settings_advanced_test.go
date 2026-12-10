package mcodeui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// newSettingsAdvancedTester 打开设置面板，返回记下的 SettingsState。
func newSettingsAdvancedTester(t *testing.T) (*ui.Tester, *SettingsState) {
	t.Helper()
	var st *SettingsState
	tt := ui.NewTester(Root(NewFakeClient(), WithSettings(settingsTestDir(t), nil), func(s *chatState) {
		st = getChatSettings(s)
	}), 1400, 4200)
	waitFor(t, tt, func() bool { return hasText(tt, "设置") })
	clickWhenSettled(t, tt, "设置")
	waitFor(t, tt, func() bool { return st != nil })
	return tt, st
}

// openSettingsAdvancedPage 切到指定页（与导航点击走同一条路径）。
func openSettingsAdvancedPage(t *testing.T, tt *ui.Tester, st *SettingsState, page string) {
	t.Helper()
	st.selectSettingsPage(page)
	tt.Frame()
	if page == "models" {
		waitFor(t, tt, func() bool {
			st.mu.Lock()
			defer st.mu.Unlock()
			return st.providerRows.loaded
		})
		tt.Frame()
	}
}

// TestSettingsAdvanced_TreePagesHaveNoCollapsedArea 覆盖：已迁入页面树的页面没有页底高级折叠区。
func TestSettingsAdvanced_TreePagesHaveNoCollapsedArea(t *testing.T) {
	for _, id := range []string{"general", "data", "conversation", "swarm", "extensions", "sourceControl", "remote"} {
		page, ok := settingsTreePageOf(id)
		if !ok {
			t.Fatalf("页 %q 应在页面树里", id)
		}
		if page.ID != id {
			t.Fatalf("settingsTreePageOf(%q) 返回了 %q", id, page.ID)
		}
	}
	for _, page := range settingsTreePages() {
		for _, section := range page.Sections {
			if strings.HasPrefix(section.Title, "高级（") {
				t.Fatalf("树页 %q 不应有「高级（N 项）」折叠入口", page.ID)
			}
			for _, row := range section.Rows {
				if strings.HasPrefix(row.Title, "高级（") {
					t.Fatalf("树页 %q 不应有「高级（N 项）」折叠入口", page.ID)
				}
			}
		}
	}
}

// TestSettingsModels_NoAdvancedArea 覆盖：模型页不再有页底「高级（N 项）」折叠区。
func TestSettingsModels_NoAdvancedArea(t *testing.T) {
	tt, st := newSettingsAdvancedTester(t)
	openSettingsAdvancedPage(t, tt, st, "models")
	waitFor(t, tt, func() bool { return hasText(tt, "收藏模型") && hasText(tt, "添加供应商") })
	if _, ok := tt.Find("高级（"); ok {
		t.Fatal("模型页不应有高级折叠区")
	}
	for _, section := range pageModels.Sections {
		if strings.HasPrefix(section.Title, "高级") {
			t.Fatalf("模型页不应有高级区: %q", section.Title)
		}
	}
}

// TestSettingsModels_SearchExpandsProviderRow 覆盖：搜索命中 agy 调度项后定位到供应商列表。
func TestSettingsModels_SearchExpandsProviderRow(t *testing.T) {
	tt, st := newSettingsAdvancedTester(t)
	openSettingsAdvancedPage(t, tt, st, "models")
	st.navSearch.Set("调度策略")
	tt.Frame()
	if _, ok := tt.Find("调度策略"); !ok {
		t.Fatalf("没有调度策略搜索结果: %v", tt.Texts())
	}
	clickWhenSettled(t, tt, "调度策略")
	tt.Frame()
	st.mu.Lock()
	page := st.currentPage
	st.mu.Unlock()
	if page != "models" {
		t.Fatalf("搜索结果应打开模型页，实际 %q", page)
	}
	if _, ok := tt.Find(providerDisplayName("agy")); !ok {
		t.Fatalf("供应商列表缺少 agy: %v", tt.Texts())
	}
}
