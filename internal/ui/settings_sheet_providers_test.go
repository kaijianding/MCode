package mcodeui

import (
	"testing"

	"mcode/internal/locale"
)

func TestProviderSheet_OpensOnClick(t *testing.T) {
	tt, st := openProvidersPageTest(t, NewFakeClient())
	clickProviderDetailTabForTest(t, tt, "claude", "")
	waitFor(t, tt, func() bool {
		sheet, _ := settingsTreeSheetState(st)
		_, id := currentProviderSheet(st)
		return sheet == "provider" && id == "claude" && hasText(tt, "可执行文件路径")
	})
	closeSettingsSheet(st)
	tt.Frame()
	if err := tt.Click("添加供应商"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		sheet, _ := settingsTreeSheetState(st)
		return sheet == "provider-add" && hasText(tt, "智能体") && hasText(tt, "API Key")
	})
}

func TestProviderSheet_ProvidersSingleCard(t *testing.T) {
	resetRuntimeTheme(t)
	tt, _ := openProvidersPageTest(t, NewFakeClient())
	count := 0
	for _, node := range tt.AccessAll() {
		if node.Name == locale.T("setCoreSectionCard", "key", "sec-providers") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("供应商卡片数量 = %d，期望 1", count)
	}
}
