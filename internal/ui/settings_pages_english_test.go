package mcodeui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mcode/internal/locale"
)

func renderSettingsPagesEnglishCheck(t *testing.T, render func(*SettingsState), setup func(*SettingsState), want, forbid []string) {
	t.Helper()
	useTestLocale(t, "en")
	chat := newChatState(NewFakeClient())
	t.Cleanup(chat.close)
	st := NewSettingsState(settingsTestDir(t), nil, chat)
	if setup != nil {
		setup(st)
	}
	tt := ui.NewTester(func() { render(st) }, 1000, 4000)
	texts := make(map[string]bool)
	for _, s := range tt.Texts() {
		texts[s] = true
	}
	for _, w := range want {
		if !texts[w] {
			t.Fatalf("英文设置页缺少 %q: %v", w, tt.Texts())
		}
	}
	for _, f := range forbid {
		if texts[f] {
			t.Fatalf("英文设置页不应出现中文 %q: %v", f, tt.Texts())
		}
	}
}

func TestSettingsPagesEnglish_Workbench(t *testing.T) {
	renderSettingsPagesEnglishCheck(t, renderPageWorkbench, nil,
		[]string{"Board & Tasks", "Default View", "Run in Isolated Worktree", "Allow AI to Manage Board", "Automation", "Prevent Sleep During Automation", "Advanced"},
		[]string{"看板与任务", "默认视图", "在独立工作树中执行", "允许 AI 操作看板", "自动化", "自动化运行时保持唤醒", "高级"},
	)
}

func TestSettingsPagesEnglish_Conversation(t *testing.T) {
	renderSettingsPagesEnglishCheck(t, renderPageConversation, nil,
		[]string{"Replies & Thinking", "Show Thinking", "AI Reply Language", "Match interface language", "Input & Sending", "Send Shortcut", "Send While Running", "Instructions & Context", "Inject Project Guidance", "Retention & Archive", "Advanced"},
		[]string{"回复与思考", "显示思考过程", "AI 回复语言", "不提醒", "跟随界面语言", "输入与发送", "发送消息快捷键", "运行中发消息", "指令与上下文", "保留与归档", "高级"},
	)
}

func TestSettingsPagesEnglish_Swarm(t *testing.T) {
	renderSettingsPagesEnglishCheck(t, renderPageSwarm, nil,
		[]string{"Orchestration", "Steward", "Core", "Enable Swarm", "Orchestration Policy", "Collaboration Mode", "Model Pairs", "Bee Tiers", "Finish & Merge", "Review Before Merge", "Advanced"},
		[]string{"多代理编排", "总管", "核心", "启用编排", "协作模式", "模型配对", "子代理档位", "完成与合并", "合并前审查", "高级"},
	)
}

func TestSettingsPagesEnglish_Remote(t *testing.T) {
	renderSettingsPagesEnglishCheck(t, renderPageRemote, func(st *SettingsState) {
		st.cfg.Remote.Enabled = true
		setSettingsSectionExpandedFor(st, "advanced.remote", true)
		st.mu.Lock()
		st.remote.status.State = RemoteStateRunning
		st.remote.statusLoaded = true
		st.remote.devicesLoaded = true
		st.mu.Unlock()
	},
		[]string{"Service Status", "Enable Remote Control Service", "Status", "Devices", "Add Device", "No authorized devices", "LAN & Push", "Tailscale", "Custom Domain HTTPS", "Advanced", "Listen Port", "Allowed Extra Hosts"},
		[]string{"服务状态", "启用远程控制服务", "运行状态", "连接设备", "添加设备", "已授权设备", "暂无已授权设备", "局域网与推送", "监听端口", "额外允许的访问域名", "节点名称", "重置节点"},
	)
}

func TestSettingsPagesEnglish_General(t *testing.T) {
	renderSettingsPagesEnglishCheck(t, renderPageGeneral, nil,
		[]string{"General", "Default Permission", "Notifications & Sounds", "Notify When Finished", "Window & Tray", "Shortcuts", "Global Shortcut", "External Apps & Terminal", "Default Terminal", "Open In", "Advanced"},
		[]string{"常规", "默认权限", "通知与提示音", "完成后通知", "窗口与托盘", "快捷键", "全局快捷键", "外部应用与终端", "高级"},
	)
}

func TestSettingsPagesEnglish_Steward(t *testing.T) {
	renderSettingsPagesEnglishCheck(t, renderPageSteward, func(st *SettingsState) {
		st.cfg.Orchestration.Steward.Enabled = true
		setSettingsSectionExpandedFor(st, "sec-steward-advanced", true)
	},
		[]string{"Steward", "Enable Steward", "Models", "Frontdesk Model", "Task Model", "Watch & Quiet Hours", "No-Progress Alert", "Enable Quiet Hours", "Advanced", "Home Directory"},
		[]string{"启用总管", "前台模型", "任务模型", "值守与安静时段", "无进展提醒", "启用安静时段", "主目录", "高级"},
	)
}

func TestSettingsPagesEnglish_KeysAndDate(t *testing.T) {
	useTestLocale(t, "en")
	checkKey := func(key string) {
		t.Helper()
		if key == "" {
			return
		}
		if got := locale.In("en").T(key); got == "" || got == key {
			t.Errorf("en 缺少文案键 %q", key)
		}
		if got := locale.In("zh-Hans").T(key); got == "" || got == key {
			t.Errorf("zh-Hans 缺少文案键 %q", key)
		}
	}
	for _, page := range []settingsPage{pageWorkbench, pageConversation, pageSwarm, pageRemote, pageGeneral, pageSteward} {
		for _, sec := range page.Sections {
			for _, row := range sec.Rows {
				checkKey(row.TitleKey)
				if ch, ok := row.Control.(choiceControl); ok {
					for _, opt := range ch.opts {
						checkKey(opt.LabelKey)
					}
				}
			}
		}
	}
	checkKey(trayIconTitleKey("windows"))
	checkKey(trayIconTitleKey("darwin"))

	if got := formatRemotePairedAt(time.Date(2026, 12, 3, 11, 30, 0, 0, time.UTC)); got == "" {
		t.Fatal("formatRemotePairedAt 在英文下不应返回空")
	}
}
