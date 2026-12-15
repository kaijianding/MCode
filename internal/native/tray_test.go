package native

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/i18n"
)

func TestTrayMenu(t *testing.T) {
	menuWithoutOpts := makeTrayMenu(TrayOptions{}, 3)
	for _, item := range menuWithoutOpts.Items() {
		if item.Label == "检查更新…" {
			t.Fatal("makeTrayMenu(TrayOptions{}, 3) 菜单不应包含『检查更新…』")
		}
	}

	quitCalled := false
	opts := TrayOptions{
		OnQuit: func() {
			quitCalled = true
		},
	}
	menu := makeTrayMenu(opts, 3)

	var hasShowWindow, hasRunningCount, hasQuit bool
	for _, item := range menu.Items() {
		switch item.Label {
		case "显示窗口":
			hasShowWindow = true
		case "正在运行 3 个会话":
			hasRunningCount = true
		case "退出 MCode":
			hasQuit = true
			if item.Click != nil {
				item.Click(item, nil)
			}
		}
	}

	if !hasShowWindow {
		t.Fatal("makeTrayMenu 菜单应包含『显示窗口』")
	}
	if !hasRunningCount {
		t.Fatal("makeTrayMenu 菜单应包含『正在运行 3 个会话』")
	}
	if !hasQuit {
		t.Fatal("makeTrayMenu 菜单应包含『退出 MCode』")
	}
	if !quitCalled {
		t.Fatal("点击『退出 MCode』应调用 OnQuit")
	}
}

func TestTrayMenuSettings(t *testing.T) {
	for _, item := range makeTrayMenu(TrayOptions{}, 0).Items() {
		if item.Label == "设置…" {
			t.Fatal("没有设置回调时不应显示设置菜单")
		}
	}

	called := false
	items := makeTrayMenu(TrayOptions{OnOpenSettings: func() { called = true }}, 0).Items()
	if len(items) < 2 || items[0].Label != "显示窗口" || items[1].Label != "设置…" || items[1].Click == nil {
		t.Fatal("设置菜单应位于显示窗口之后并带有回调")
	}
	items[1].Click(items[1], nil)
	if !called {
		t.Fatal("点击设置菜单应调用 OnOpenSettings")
	}
}

func TestTrayMenuCheckForUpdates(t *testing.T) {
	called := false
	opts := TrayOptions{OnOpenSettings: func() {}, OnCheckForUpdates: func() { called = true }}
	for _, count := range []int{3, 4} {
		items := makeTrayMenu(opts, count).Items()
		if len(items) < 4 || items[1].Label != "设置…" || items[2].Label != "检查更新…" || items[2].Click == nil || items[3].Label != fmt.Sprintf("正在运行 %d 个会话", count) {
			t.Fatalf("检查更新菜单顺序或回调不正确：%v", items)
		}
		items[2].Click(items[2], nil)
		if !called {
			t.Fatal("点击检查更新应调用 OnCheckForUpdates")
		}
		called = false
	}
}

func TestTrayAccessibilityLabel(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	if got := trayAccessibilityLabel(0); got != "MCode, 正在运行 0 个会话" {
		t.Fatalf("zh-Hans count=0 = %q", got)
	}
	if got := trayAccessibilityLabel(2); got != "MCode, 正在运行 2 个会话" {
		t.Fatalf("zh-Hans count=2 = %q", got)
	}

	i18n.SetLocaleFunc(func() string { return "en" })
	if got := trayAccessibilityLabel(1); got != "MCode, 1 chat running" {
		t.Fatalf("en count=1 = %q", got)
	}
	if got := trayAccessibilityLabel(3); got != "MCode, 3 chats running" {
		t.Fatalf("en count=3 = %q", got)
	}
}
