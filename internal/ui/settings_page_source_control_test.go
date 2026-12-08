package mcodeui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSettingsSourceControl_LockedKeys(t *testing.T) {
	fake := NewFakeClient()
	dataDir := settingsTestDir(t)
	locked := map[string]bool{
		"generate-commit-message": true,
		"commit-instructions":     true,
	}

	st := NewSettingsState(dataDir, locked, newChatState(fake))
	tt := ui.NewTester(func() { renderPageSourceControl(st) }, 1000, 5000)

	waitFor(t, tt, func() bool {
		return hasText(tt, "锁定")
	})
	// Badge 给行节点和文字节点登记同一个 Label，tt.Texts() 因此把每个徽章算两次；
	// 相邻去重后数的是徽章个数。
	badges, prev := 0, false
	for _, text := range tt.Texts() {
		match := strings.Contains(text, "锁定")
		if match && !prev {
			badges++
		}
		prev = match
	}
	if badges != 2 {
		t.Fatalf("expected 2 locked badges, got %d: %v", badges, tt.Texts())
	}
	if hasText(tt, "由启动参数指定，无法更改") {
		t.Fatalf("锁定不再使用说明句: %v", tt.Texts())
	}
}
