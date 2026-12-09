package mcodeui

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

type stewardDecisionCountFakeClient struct {
	*stewardFakeClient
	count int
}

func (f *stewardDecisionCountFakeClient) StewardOpenDecisionCount(context.Context) (int, error) {
	return f.count, nil
}

type attentionDecisionCountFakeClient struct {
	*attentionFakeClient
	count int
}

func (f *attentionDecisionCountFakeClient) StewardOpenDecisionCount(context.Context) (int, error) {
	return f.count, nil
}

func TestSidebarStewardDecisionCountBadgeHiddenWhenEmpty(t *testing.T) {
	base := stewardSectionFake()
	fake := &stewardDecisionCountFakeClient{stewardFakeClient: base, count: 0}
	state, view := buildRoot(fake)
	t.Cleanup(state.close)
	tt := ui.NewTester(view, 1000, 700)

	waitFor(t, tt, func() bool { return hasText(tt, "总管") })
	if hasText(tt, "0") {
		t.Fatalf("未答决策数为 0 时不应显示徽标，当前文本: %q", tt.Texts())
	}
}

func TestSidebarStewardDecisionAndAttentionMergedBadge(t *testing.T) {
	base := newAttentionFakeClient(
		attentionItem("a1", "thread_failed", "thread", "t1", "会话1出错", time.Minute),
	)
	base.stewardID = "t1"
	fake := &attentionDecisionCountFakeClient{attentionFakeClient: base, count: 2}
	state, view := buildRoot(fake)
	t.Cleanup(state.close)
	tt := ui.NewTester(view, 1000, 700)

	waitFor(t, tt, func() bool { return hasText(tt, "3 件事等你处理") })
	if err := tt.Click("3 件事等你处理"); err != nil {
		t.Fatalf("点击合并胶囊失败: %v", err)
	}
	waitFor(t, tt, func() bool { return hasText(tt, "会话1出错") })
}
