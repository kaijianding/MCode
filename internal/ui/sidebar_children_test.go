package mcodeui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// 本文件覆盖「父会话 + 可折叠子容器」：子容器只装 bee 子代理，共用一份折叠状态
// （sidebarBeeFolded，按 parentID 记）；派生会话是独立会话，始终作为顶层行渲染。

// newForkChildSidebar 构造一个「来源会话 + 派生会话」的侧边栏，返回状态与 Tester。
func newForkChildSidebar(t *testing.T, threads []Thread) (*chatState, *ui.Tester) {
	t.Helper()
	ResetBeeFolded()
	t.Cleanup(ResetBeeFolded)
	resetSidebarHoverCardForTest()
	t.Cleanup(resetSidebarHoverCardForTest)

	fake := NewFakeClient()
	fake.SetProjectsAndThreads(
		[]Project{{ID: "p1", Name: "mcode-test", Path: "/path/to/children"}},
		map[string][]Thread{"p1": threads},
	)
	state, view := buildRoot(fake)
	tt := ui.NewTester(view, 1000, 700)
	waitFor(t, tt, func() bool {
		return len(threads) == 0 || hasText(tt, threads[0].Title)
	})
	return state, tt
}

// selectedThreadIDOf 读当前选中的会话 ID（渲染线程与测试共享同一份 chatState）。
func selectedThreadIDOf(s *chatState) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.selectedThreadID
}

// TestGroupThreadsByParentPromotesOrphanFork 验证派生会话不管来源会话是否还在列表里、
// 来源会话本身是不是 bee 子行，都作为独立会话留在顶层。
func TestGroupThreadsByParentPromotesOrphanFork(t *testing.T) {
	now := time.Now()
	threads := []Thread{
		{ID: "lead", Title: "来源会话", UpdatedAt: now},
		{ID: "bee-1", Title: "Aspen: 子任务", ParentThreadID: "lead", IsHelper: true, UpdatedAt: now},
		// 来源会话不在本次列表里（例如已归档或被搜索过滤掉）。
		{ID: "fork-orphan", Title: "孤儿派生", ForkedFromThreadID: "missing", UpdatedAt: now},
		// 来源会话自己是 bee 子行：派生会话同样留在顶层。
		{ID: "fork-of-bee", Title: "派生自子代理", ForkedFromThreadID: "bee-1", UpdatedAt: now},
	}

	topLevel, childrenByParent := GroupThreadsByParent(threads)

	topIDs := make(map[string]bool, len(topLevel))
	for _, th := range topLevel {
		topIDs[th.ID] = true
	}
	for _, wantID := range []string{"lead", "fork-orphan", "fork-of-bee"} {
		if !topIDs[wantID] {
			t.Fatalf("顶层会话应包含 %s，实际: %+v", wantID, topLevel)
		}
	}
	if len(childrenByParent["lead"]) != 1 || childrenByParent["lead"][0].ID != "bee-1" {
		t.Fatalf("来源会话下应只有 bee 子行，实际: %+v", childrenByParent["lead"])
	}
	for pID, list := range childrenByParent {
		for _, th := range list {
			if th.ID == "fork-orphan" || th.ID == "fork-of-bee" {
				t.Fatalf("派生会话不应留在 %s 的子列表里: %+v", pID, th)
			}
		}
	}
}

// TestSidebarBeeSubRowStillRendersBees 回归验证：派生会话进入顶层后，原有 bee 头像条仍然渲染在
// 来源会话的可折叠子容器里；派生会话本身不受折叠影响。
func TestSidebarBeeSubRowStillRendersBees(t *testing.T) {
	now := time.Now()
	_, tt := newForkChildSidebar(t, []Thread{
		{ID: "t1", ProjectID: "p1", Title: "来源会话", UpdatedAt: now.Add(-time.Minute)},
		{ID: "t2", ProjectID: "p1", Title: "派生出来的会话", ForkedFromThreadID: "t1", UpdatedAt: now},
		{ID: "h1", ProjectID: "p1", Title: "Aspen: 子任务", ParentThreadID: "t1", IsHelper: true, UpdatedAt: now},
	})

	if !hasText(tt, "派生出来的会话") {
		t.Fatalf("派生会话应作为顶层行渲染，texts: %q", tt.Texts())
	}
	SetBeeFolded("t1", false)
	tt.Frame()
	tt.Advance(DurBase + 50*time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find("Aspen"); !ok {
		t.Fatalf("bee 头像应仍渲染（以人设名作为可点击标签），texts: %q", tt.Texts())
	}

	if err := tt.Click("来源会话"); err != nil {
		t.Fatalf("点击父会话标题收起失败: %v", err)
	}
	tt.Frame()
	if hasText(tt, "+1") {
		t.Fatalf("运行中的子代理不应被收进「+N」，texts: %q", tt.Texts())
	}
	if _, ok := tt.Find("Aspen"); !ok {
		t.Fatalf("折叠后运行中的子代理头像应保留，texts: %q", tt.Texts())
	}
	if hasText(tt, "个派生会话") {
		t.Fatalf("折叠行不应再统计派生会话，texts: %q", tt.Texts())
	}
	if !hasText(tt, "派生出来的会话") {
		t.Fatalf("折叠后派生会话作为顶层行仍应可见，texts: %q", tt.Texts())
	}
}
