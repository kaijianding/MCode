package mcodeui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mcode/internal/config"
)

// newSendKeyTestState 给会话注册一个发送键已固定的设置状态：
// 有设置状态时 composerSendKey 只读内存配置，不会回退去读本机的持久化配置。
func newSendKeyTestState(s *chatState, sendKey string) {
	st := &SettingsState{}
	// 用默认配置打底，避免空 cfg 影响其他设置项在渲染时的取值。
	st.cfg = config.Defaults()
	st.cfg.Session.ComposerSendKey = sendKey
	setChatSettings(s, st)
}

// clearSendKeyTestState 注销测试期间注册的设置状态，避免影响同包其他用例。
func clearSendKeyTestState(t *testing.T, s *chatState) {
	t.Helper()
	t.Cleanup(func() {
		settingsMu.Lock()
		delete(settingsList, s)
		settingsMu.Unlock()
	})
}

// 场景 2：切到 Shift+Enter 发送后，普通 Enter 只换行，Shift+Enter 才发送。
func TestRootSendKeyShiftEnterSends(t *testing.T) {
	fake := NewFakeClient()
	var state *chatState
	tt := ui.NewTester(Root(fake, func(s *chatState) {
		state = s
		newSendKeyTestState(s, config.ComposerSendKeyShiftEnter)
	}), 1000, 700)
	clearSendKeyTestState(t, state)

	waitChatReady(t, tt)
	fake.ResetCalls()

	tt.Type("hello shift enter")
	// 普通 Enter 只换行，不发送。
	tt.Key(0, ui.KeyEnter)
	waitFor(t, tt, func() bool {
		state.mu.Lock()
		defer state.mu.Unlock()
		return strings.Contains(state.draft, "\n")
	})
	if fake.SendCalls() != 0 {
		t.Fatalf("Shift+Enter 发送模式下普通 Enter 不应发送，got %d", fake.SendCalls())
	}

	// Shift+Enter 发送，尾随换行被去掉。
	tt.Key(ui.Shift, ui.KeyEnter)
	waitFor(t, tt, func() bool {
		return fake.LastSentText() == "hello shift enter"
	})
}
