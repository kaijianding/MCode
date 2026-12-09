package mcodeui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// stewardBadgeFixture 造一个总管会话为 t9（不是当前选中的 t1）的客户端：决策 dc 张、待处理 attn 条。
func stewardBadgeFixture(t *testing.T, dc, attn int) (*chatState, *ui.Tester) {
	t.Helper()
	items := make([]AttentionItem, 0, attn)
	for i := 0; i < attn; i++ {
		id := string(rune('a' + i))
		items = append(items, attentionItem(id, "thread_failed", "thread", "t1", "会话出错"+id, time.Minute))
	}
	base := newAttentionFakeClient(items...)
	base.stewardID = "t9"
	fake := &attentionDecisionCountFakeClient{attentionFakeClient: base, count: dc}
	state, view := buildRoot(fake)
	t.Cleanup(state.close)
	return state, ui.NewTester(view, 1000, 700)
}

func TestSidebarStewardBadgeMergesCounts(t *testing.T) {
	_, tt := stewardBadgeFixture(t, 1, 2)
	waitFor(t, tt, func() bool { return hasText(tt, "件事等你处理") })
	if !hasText(tt, "3 件事等你处理") {
		t.Fatalf("胶囊标签应含「3 件事等你处理」，当前文本: %q", tt.Texts())
	}
	if !hasExactText(tt, "3") {
		t.Fatalf("胶囊文字应为 3，当前文本: %q", tt.Texts())
	}
	if hasText(tt, "未答决策 1 张") || hasText(tt, "待你处理 2 条") {
		t.Fatalf("不应再有两个独立徽标，当前文本: %q", tt.Texts())
	}
	assertReactiveClean(t, tt, "sidebar_steward")
}

func TestSidebarStewardBadgeHiddenWhenZero(t *testing.T) {
	_, tt := stewardBadgeFixture(t, 0, 0)
	waitFor(t, tt, func() bool { return hasText(tt, "总管") })
	if hasText(tt, "件事等你处理") {
		t.Fatalf("两者都为 0 时不应有胶囊，当前文本: %q", tt.Texts())
	}
}

func TestSidebarStewardBadgeClickOpensPopoverWithoutSwitching(t *testing.T) {
	state, tt := stewardBadgeFixture(t, 0, 2)
	waitFor(t, tt, func() bool { return hasText(tt, "件事等你处理") })
	if got := selectedThreadForTest(state); got != "t1" {
		t.Fatalf("初始选中应为 t1，实际 %q", got)
	}
	if err := tt.Click("2 件事等你处理"); err != nil {
		t.Fatalf("点击胶囊失败: %v", err)
	}
	waitFor(t, tt, func() bool { return hasText(tt, "会话出错a") })
	if got := selectedThreadForTest(state); got != "t1" {
		t.Fatalf("点击胶囊不应切换会话，实际选中 %q", got)
	}
}

func TestSidebarStewardBadgePopoverShowsDecisionsRow(t *testing.T) {
	state, tt := stewardBadgeFixture(t, 2, 1)
	var got taskCenterTarget
	var calls int
	state.openTasksWindowTargetFn = func(target taskCenterTarget) { got = target; calls++ }

	waitFor(t, tt, func() bool { return hasText(tt, "件事等你处理") })
	if err := tt.Click("3 件事等你处理"); err != nil {
		t.Fatalf("点击胶囊失败: %v", err)
	}
	waitFor(t, tt, func() bool { return hasExactText(tt, "未答决策") })
	if err := tt.Click("未答决策"); err != nil {
		t.Fatalf("点击未答决策行失败: %v", err)
	}
	if calls != 1 || got.Kind != "attention" {
		t.Fatalf("应打开任务中心 attention: calls=%d target=%+v", calls, got)
	}
	waitFor(t, tt, func() bool { return !hasText(tt, "会话出错a") })
}

func TestSidebarStewardBadgePopoverHidesDecisionsRowWhenNone(t *testing.T) {
	_, tt := stewardBadgeFixture(t, 0, 1)
	waitFor(t, tt, func() bool { return hasText(tt, "件事等你处理") })
	if err := tt.Click("1 件事等你处理"); err != nil {
		t.Fatalf("点击胶囊失败: %v", err)
	}
	waitFor(t, tt, func() bool { return hasText(tt, "会话出错a") })
	if hasExactText(tt, "未答决策") {
		t.Fatal("决策数为 0 时不应有未答决策行")
	}
}
