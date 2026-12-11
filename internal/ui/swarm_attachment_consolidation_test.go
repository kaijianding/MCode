package mcodeui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSwarmReportAvatarInitial(t *testing.T) {
	tester := ui.NewTester(func() {
		renderSwarmReportAvatar("test-report-avatar", " 中文名 ", ControlSM, TypeCaption)
	}, 100, 100)
	if !hasText(tester, "中") || hasText(tester, "中文名") {
		t.Fatal("汇报头像应显示中文名首字")
	}
}

func TestSwarmReportCopyConsolidated(t *testing.T) {
	const key = "consolidated-swarm-report"
	t.Cleanup(func() {
		copyFeedbackMu.Lock()
		delete(copyFeedbackAt, key+"-copy")
		copyFeedbackMu.Unlock()
	})
	tester := ui.NewTester(func() {
		renderSwarmReportCopyButton(nil, key, "汇报正文")
	}, 200, 100)
	if err := tester.Click("复制汇报"); err != nil {
		t.Fatal(err)
	}
	if got := tester.Clipboard(); got != "汇报正文" {
		t.Fatalf("剪贴板 = %q", got)
	}
	if !copyFeedbackActive(key+"-copy", time.Now()) {
		t.Fatal("复制后没有记录反馈")
	}
	tester.Frame()
	if _, ok := tester.Find("复制成功"); !ok {
		t.Fatal("复制后没有显示对勾")
	}
	tester.Advance(copyFeedbackDuration)
	if _, ok := tester.Find("复制成功"); ok {
		t.Fatal("复制反馈到期后仍显示对勾")
	}
}

func TestSwarmEmptyPanelConsolidated(t *testing.T) {
	const leadID = "consolidated-empty-panel"
	t.Cleanup(func() {
		swarmFloatMu.Lock()
		delete(swarmFloatPanelDismissed, leadID)
		delete(swarmFloatDismissedBees, leadID)
		swarmFloatMu.Unlock()
	})
	s := &chatState{}
	tester := ui.NewTester(func() {
		ui.Column().Style(style.Width(300), style.Height(200)).Children(func() {
			renderSwarmEmptyTeamPanel(s, ui.NewMemoFunc(func() swarmFloatFrame { return swarmFloatFrame{leadID: leadID} }, func(a, b swarmFloatFrame) bool { return a.leadID == b.leadID }))
		})
	}, 300, 200)
	if !hasText(tester, "暂无子代理") {
		t.Fatal("没有显示空团队提示")
	}
	if err := tester.Click("关闭编排面板"); err != nil {
		t.Fatal(err)
	}
	if !isSwarmFloatPanelDismissed(leadID, nil) {
		t.Fatal("点击关闭后面板没有关闭")
	}
}

func TestAttachmentStoppedDoesNotShowProgress(t *testing.T) {
	for _, tc := range []struct {
		name, err string
	}{
		{"取消", ""}, {"失败", "上传失败"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tester := ui.NewTester(func() {
				renderImageAttachmentCard(&chatState{}, composerAttachment{
					LocalID: "stopped", Name: "图片", Err: tc.err, Progress: 1,
				}, false)
			}, 200, 100)
			if _, ok := tester.Find("上传进度 100%"); ok {
				t.Fatal("已停止的上传不应显示进度轨道")
			}
		})
	}
}
