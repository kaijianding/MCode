package mcodeui

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"pgregory.net/rapid"
)

// TestUILifecycleAndReactiveCleanProp 验证 F09 UI 生命周期、会话切换与响应式清白不变量：
// 在连续随机切换激活会话与变更审批集合后，页面信号更新正确且不产生 untracked read / owned write / store write / static effect。
// 注意：internal/ui 测试严禁使用 t.Parallel()。
func TestUILifecycleAndReactiveCleanProp(t *testing.T) {
	setAppReduceMotion(t, true)
	s := newChatState(NewFakeClient())
	t.Cleanup(s.close)

	tt := ui.NewTester(func() {
		s.bindUIContext(ui.Current())
		ui.Dynamic(func() {
			s.timelineSignal().Get()
			renderApproval(s)
		})
	}, 800, 600)

	threads := []string{"t-life-1", "t-life-2", "t-life-3"}
	reqSeq := 0
	rapid.Check(t, func(rt *rapid.T) {
		reqSeq++
		tid := rapid.SampledFrom(threads).Draw(rt, "tid")
		showAppr := rapid.Bool().Draw(rt, "showAppr")

		s.mu.Lock()
		s.selectedThreadID = tid
		s.mu.Unlock()

		var apprs []Approval
		detail := fmt.Sprintf("appr-%d", reqSeq)
		if showAppr {
			apprs = []Approval{{
				ThreadID:  tid,
				RequestID: detail,
				Kind:      ApprovalKindCommand,
				Title:     "cmd",
				Detail:    detail,
				Options:   allowDenyOptions(),
			}}
		}
		s.onWatchApprovals(tid, apprs)
		s.invalidate()
		tt.Frame()

		if showAppr && !hasText(tt, detail) {
			rt.Fatalf("expected approval detail %q after switch to %s", detail, tid)
		}
		if !showAppr && hasText(tt, detail) {
			rt.Fatalf("stale approval detail %q remained after clear", detail)
		}
	})

	assertReactiveClean(t, tt, "approval", "chat")
}
