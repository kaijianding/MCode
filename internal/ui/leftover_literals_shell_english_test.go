package mcodeui

import (
	"strings"
	"testing"

	"mcode/internal/config"
)

func TestLeftoverLiteralsEnglishShell(t *testing.T) {
	useTestLocale(t, "en")

	s := newChatState(NewFakeClient())
	t.Cleanup(s.close)

	items := buildPaletteItems(s)
	settingsCount := 0
	for _, it := range items {
		if strings.HasPrefix(it.id, "cmd-settings-") {
			settingsCount++
			if it.title == "" || containsHan(it.title) {
				t.Errorf("英文模式下设置页命令 %q 标题异常或含汉字: %q", it.id, it.title)
			}
		}
	}
	if settingsCount == 0 {
		t.Fatal("buildPaletteItems 应包含设置页命令")
	}

	if item := paletteItemByID(items, "cmd-settings-appearance"); item.id == "" {
		t.Fatal("缺少 cmd-settings-appearance")
	} else if !strings.Contains(item.keywords, "外观") || !strings.Contains(item.keywords, "Appearance") {
		t.Errorf("设置页命令 keywords 应保留双语搜索: %q", item.keywords)
	}

	for _, it := range sidePanePaletteItems(s) {
		if it.title == "" || containsHan(it.title) {
			t.Errorf("英文模式下侧栏面板命令 %q 标题异常或含汉字: %q", it.id, it.title)
		}
	}
	for _, it := range sidePaneMenuItems() {
		if it.Label == "" || containsHan(it.Label) {
			t.Errorf("英文模式下侧栏菜单标签异常或含汉字: %q", it.Label)
		}
	}
	if got := sidePaneMenuLabel(&sidePane{id: "custom", title: "Custom"}); got == "" || containsHan(got) {
		t.Errorf("英文模式下侧栏菜单回退标签异常或含汉字: %q", got)
	}

	fake := NewFakeClient()
	for _, got := range []string{memoryEntryLabel(fake), memoryMenuLabel(fake), memoryEntryLabel(nil), memoryMenuLabel(nil)} {
		if got == "" || containsHan(got) {
			t.Errorf("英文模式下 Nowledge 记忆菜单标签异常或含汉字: %q", got)
		}
	}
	fake.memoryBackend = config.MemoryBackendLocal
	for _, got := range []string{memoryEntryLabel(fake), memoryMenuLabel(fake)} {
		if got == "" || containsHan(got) {
			t.Errorf("英文模式下本地记忆菜单标签异常或含汉字: %q", got)
		}
	}

	if msg := shortcutReservedMessage(); msg == "" || containsHan(msg) {
		t.Errorf("英文模式下系统保留快捷键提示异常或含汉字: %q", msg)
	}
	if got := shortcutOverrideError("Cmd+Q"); got == "" || containsHan(got) {
		t.Errorf("英文模式下系统保留快捷键校验返回异常或含汉字: %q", got)
	}

	useProjectIconDataDir(t)
	if err := setProjectIcon("p1", "x.ico"); err == nil || containsHan(err.Error()) {
		t.Errorf("英文模式下项目图标错误异常或含汉字: %v", err)
	}
}
