package mcodeui

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mcode/internal/testenv"
)

type scriptsSheetRecordingClient struct {
	*FakeClient
	recMu    sync.Mutex
	getCalls []string
	setCalls []string
}

func newScriptsSheetRecordingClient() *scriptsSheetRecordingClient {
	return &scriptsSheetRecordingClient{FakeClient: NewFakeClient()}
}

func (c *scriptsSheetRecordingClient) ProjectScripts(ctx context.Context, threadID string) ([]ProjectScript, error) {
	c.recMu.Lock()
	c.getCalls = append(c.getCalls, threadID)
	c.recMu.Unlock()
	return c.FakeClient.ProjectScripts(ctx, threadID)
}

func (c *scriptsSheetRecordingClient) SetProjectScripts(ctx context.Context, threadID string, scripts []ProjectScript) error {
	c.recMu.Lock()
	c.setCalls = append(c.setCalls, threadID)
	c.recMu.Unlock()
	return c.FakeClient.SetProjectScripts(ctx, threadID, scripts)
}

func (c *scriptsSheetRecordingClient) projectScriptGetCalls() []string {
	c.recMu.Lock()
	defer c.recMu.Unlock()
	return slices.Clone(c.getCalls)
}

func (c *scriptsSheetRecordingClient) projectScriptSetCalls() []string {
	c.recMu.Lock()
	defer c.recMu.Unlock()
	return slices.Clone(c.setCalls)
}

func TestScriptsSheetOpenForProjectNoThreads(t *testing.T) {
	testenv.TempHome(t)
	client := newScriptsSheetRecordingClient()
	s := newChatState(client)
	t.Cleanup(s.close)
	t.Cleanup(func() { modalDragReset(modalDragScriptsSheet) })

	now := time.Now()
	s.mu.Lock()
	s.threadsByProj = map[string][]Thread{
		"p2": {{ID: "t2", ProjectID: "p2", UpdatedAt: now}},
	}
	s.threads = []Thread{{ID: "t2", ProjectID: "p2", UpdatedAt: now}}
	s.mu.Unlock()

	if openScriptsSheetForProject(nil, "p1") {
		t.Fatal("nil chatState 不应打开弹窗")
	}
	if openScriptsSheetForProject(s, "") {
		t.Fatal("空 projectID 不应打开弹窗")
	}
	if openScriptsSheetForProject(s, "p1") {
		t.Fatal("没有会话的项目不应打开弹窗")
	}

	st := getScriptsSheetState(s)
	st.mu.Lock()
	open, inSettings, threadID := st.open, st.inSettings, st.threadID
	st.mu.Unlock()
	if open || inSettings || threadID != "" {
		t.Fatalf("状态异常: open=%v inSettings=%v threadID=%q", open, inSettings, threadID)
	}
	if calls := client.projectScriptGetCalls(); len(calls) != 0 {
		t.Fatalf("没有会话时不应请求加载脚本: %v", calls)
	}
}

func TestScriptsSheetOpenForProjectUsesLatestThreadAndRendersInSettings(t *testing.T) {
	testenv.TempHome(t)
	client := newScriptsSheetRecordingClient()
	if err := client.FakeClient.SetProjectScripts(context.Background(), "t-new", []ProjectScript{
		{ID: "s1", Name: "lint", Command: "npm run lint"},
	}); err != nil {
		t.Fatal(err)
	}
	s := newChatState(client)
	t.Cleanup(s.close)
	t.Cleanup(func() { modalDragReset(modalDragScriptsSheet) })

	now := time.Now()
	s.mu.Lock()
	s.selectedThreadID = "t-other"
	s.threadsByProj = map[string][]Thread{
		"p1": {
			{ID: "t-old", ProjectID: "p1", UpdatedAt: now.Add(-2 * time.Hour)},
			{ID: "t-new", ProjectID: "p1", UpdatedAt: now.Add(-10 * time.Minute)},
		},
	}
	s.threads = []Thread{
		{ID: "t-other", ProjectID: "p2", UpdatedAt: now},
	}
	s.mu.Unlock()

	if !openScriptsSheetForProject(s, "p1") {
		t.Fatal("有会话的项目应打开脚本弹窗")
	}

	st := getScriptsSheetState(s)
	gitPaneWait(t, func() bool {
		st.mu.Lock()
		defer st.mu.Unlock()
		return !st.loading && len(st.rows) == 1
	})

	st.mu.Lock()
	open, inSettings, threadID := st.open, st.inSettings, st.threadID
	st.mu.Unlock()
	if !open || !inSettings || threadID != "t-new" {
		t.Fatalf("打开状态异常: open=%v inSettings=%v threadID=%q", open, inSettings, threadID)
	}
	if calls := client.projectScriptGetCalls(); !slices.Equal(calls, []string{"t-new"}) {
		t.Fatalf("应按最新会话加载脚本: got=%v want=[t-new]", calls)
	}

	mainTT := ui.NewTester(func(c *ui.Context) { renderScriptsSheet(c, s) }, 1000, 800)
	mainTT.Frame()
	if mainTT.HasText("项目脚本") {
		t.Fatal("inSettings 为真时主窗口不应渲染脚本弹窗")
	}

	st.mu.Lock()
	open, inSettings = st.open, st.inSettings
	st.mu.Unlock()
	if !open || !inSettings {
		t.Fatalf("主窗口选中别的会话时不应关闭设置弹窗: open=%v inSettings=%v", open, inSettings)
	}

	settingsTT := ui.NewTester(func(c *ui.Context) { renderSettingsScriptsSheet(c, s) }, 1000, 800)
	settingsTT.Frame()
	if !settingsTT.HasText("项目脚本") {
		t.Fatal("设置窗口应渲染脚本弹窗")
	}

	// 再次刷新主窗口，设置窗口中的弹窗仍保持打开。
	mainTT.Frame()
	settingsTT.Frame()
	st.mu.Lock()
	open, inSettings = st.open, st.inSettings
	st.mu.Unlock()
	if !open || !inSettings || !settingsTT.HasText("项目脚本") {
		t.Fatalf("主窗口刷新后设置弹窗不应关闭: open=%v inSettings=%v", open, inSettings)
	}

	// 验证仅 s.threads 有数据时也能按 ProjectID 挑最近更新的会话。
	forceCloseScriptsSheet(s)
	s.mu.Lock()
	s.threadsByProj = nil
	s.threads = []Thread{
		{ID: "t-flat-old", ProjectID: "p3", UpdatedAt: now.Add(-time.Hour)},
		{ID: "t-flat-new", ProjectID: "p3", UpdatedAt: now.Add(-time.Minute)},
		{ID: "t-other", ProjectID: "p2", UpdatedAt: now},
	}
	s.mu.Unlock()

	if !openScriptsSheetForProject(s, "p3") {
		t.Fatal("应从 s.threads 找到项目会话")
	}
	gitPaneWait(t, func() bool {
		st.mu.Lock()
		defer st.mu.Unlock()
		return !st.loading
	})
	st.mu.Lock()
	threadID = st.threadID
	st.mu.Unlock()
	if threadID != "t-flat-new" {
		t.Fatalf("从 s.threads 选错会话: got=%q want=t-flat-new", threadID)
	}
}

func TestScriptsSheetInSettingsResetsOnCloseSaveAndDiscard(t *testing.T) {
	setup := func(t *testing.T) (*chatState, *scriptsSheetRecordingClient, *scriptsSheetState, *ui.Tester) {
		t.Helper()
		testenv.TempHome(t)
		client := newScriptsSheetRecordingClient()
		if err := client.FakeClient.SetProjectScripts(context.Background(), "t-proj", []ProjectScript{
			{ID: "s1", Name: "lint", Command: "npm run lint"},
		}); err != nil {
			t.Fatal(err)
		}
		s := newChatState(client)
		t.Cleanup(s.close)
		t.Cleanup(func() { modalDragReset(modalDragScriptsSheet) })

		s.mu.Lock()
		s.selectedThreadID = "t-other"
		s.threadsByProj = map[string][]Thread{
			"p1": {{ID: "t-proj", ProjectID: "p1", UpdatedAt: time.Now()}},
		}
		s.mu.Unlock()

		if !openScriptsSheetForProject(s, "p1") {
			t.Fatal("应打开项目脚本弹窗")
		}
		st := getScriptsSheetState(s)
		gitPaneWait(t, func() bool {
			st.mu.Lock()
			defer st.mu.Unlock()
			return !st.loading && len(st.rows) == 1
		})
		tt := ui.NewTester(func(c *ui.Context) { renderSettingsScriptsSheet(c, s) }, 1000, 800)
		tt.Frame()
		return s, client, st, tt
	}

	t.Run("close_clean", func(t *testing.T) {
		_, _, st, tt := setup(t)
		if err := tt.Click("取消脚本编辑"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		st.mu.Lock()
		open, inSettings := st.open, st.inSettings
		st.mu.Unlock()
		if open || inSettings {
			t.Fatalf("关闭后未复位状态: open=%v inSettings=%v", open, inSettings)
		}
	})

	t.Run("discard_dirty", func(t *testing.T) {
		_, _, st, tt := setup(t)
		st.mu.Lock()
		st.rows[0].command = "npm test"
		st.mu.Unlock()
		tt.Frame()

		if err := tt.Click("取消脚本编辑"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText("放弃未保存修改？") {
			t.Fatal("未弹出放弃确认框")
		}
		if err := tt.Click("放弃修改"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		st.mu.Lock()
		open, inSettings := st.open, st.inSettings
		st.mu.Unlock()
		if open || inSettings {
			t.Fatalf("放弃后未复位状态: open=%v inSettings=%v", open, inSettings)
		}
	})

	t.Run("save_success", func(t *testing.T) {
		_, client, st, tt := setup(t)
		st.mu.Lock()
		st.rows[0].command = "npm run build"
		st.mu.Unlock()
		tt.Frame()

		if err := tt.Click("保存脚本"); err != nil {
			t.Fatal(err)
		}
		gitPaneWait(t, func() bool {
			st.mu.Lock()
			defer st.mu.Unlock()
			return !st.saving && !st.open
		})
		tt.Frame()

		st.mu.Lock()
		open, inSettings := st.open, st.inSettings
		st.mu.Unlock()
		if open || inSettings {
			t.Fatalf("保存成功后未复位状态: open=%v inSettings=%v", open, inSettings)
		}
		if calls := client.projectScriptSetCalls(); !slices.Equal(calls, []string{"t-proj"}) {
			t.Fatalf("保存目标会话异常: got=%v want=[t-proj]", calls)
		}
		scripts, err := client.FakeClient.ProjectScripts(context.Background(), "t-proj")
		if err != nil {
			t.Fatal(err)
		}
		if len(scripts) != 1 || scripts[0].Command != "npm run build" {
			t.Fatalf("保存内容异常: %+v", scripts)
		}
	})
}

func TestScriptsSheetOpenThreadFlowUnchanged(t *testing.T) {
	testenv.TempHome(t)
	client := newScriptsSheetRecordingClient()
	if err := client.FakeClient.SetProjectScripts(context.Background(), "t1", []ProjectScript{
		{ID: "s1", Name: "test", Command: "go test ./..."},
	}); err != nil {
		t.Fatal(err)
	}
	s := newChatState(client)
	t.Cleanup(s.close)
	t.Cleanup(func() { modalDragReset(modalDragScriptsSheet) })

	s.mu.Lock()
	s.selectedThreadID = "t1"
	s.threads = []Thread{{ID: "t1", ProjectID: "p1", UpdatedAt: time.Now()}}
	s.mu.Unlock()

	openScriptsSheet(s, "t1")
	st := getScriptsSheetState(s)
	gitPaneWait(t, func() bool {
		st.mu.Lock()
		defer st.mu.Unlock()
		return !st.loading && len(st.rows) == 1
	})

	st.mu.Lock()
	open, inSettings, threadID := st.open, st.inSettings, st.threadID
	st.mu.Unlock()
	if !open || inSettings || threadID != "t1" {
		t.Fatalf("原打开路径状态异常: open=%v inSettings=%v threadID=%q", open, inSettings, threadID)
	}

	settingsTT := ui.NewTester(func(c *ui.Context) { renderSettingsScriptsSheet(c, s) }, 1000, 800)
	settingsTT.Frame()
	if settingsTT.HasText("项目脚本") {
		t.Fatal("非设置打开路径不应在设置窗口渲染")
	}

	mainTT := ui.NewTester(func(c *ui.Context) { renderScriptsSheet(c, s) }, 1000, 800)
	mainTT.Frame()
	if !mainTT.HasText("项目脚本") {
		t.Fatal("主窗口应正常渲染脚本弹窗")
	}

	s.mu.Lock()
	s.selectedThreadID = "t2"
	s.mu.Unlock()
	mainTT.Frame()

	st.mu.Lock()
	open, inSettings = st.open, st.inSettings
	st.mu.Unlock()
	if open || inSettings {
		t.Fatalf("主窗口切换会话后应关闭弹窗: open=%v inSettings=%v", open, inSettings)
	}
}
