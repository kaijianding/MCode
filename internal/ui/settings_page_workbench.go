package mcodeui

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mcode/internal/config"
	"mcode/internal/locale"
	"mcode/internal/projctx"
	"mcode/internal/providers/loginenv"
)

// localizedNumberControl 包装 numberControl，在渲染时按当前语言读取单位文案。
type localizedNumberControl struct {
	build func() numberControl
}

func localizedNumber(b bind[int], unit func() string, minV, maxV int) localizedNumberControl {
	return localizedNumberControl{
		build: func() numberControl { return number(b, unit(), minV, maxV) },
	}
}

func localizedNumberFn(build func() numberControl) localizedNumberControl {
	return localizedNumberControl{build: build}
}

func (l localizedNumberControl) render(st *SettingsState, s setting) {
	l.build().render(st, s)
}

func (l localizedNumberControl) renderDisabled(st *SettingsState, s setting, disabled bool) {
	l.build().renderDisabled(st, s, disabled)
}

func (l localizedNumberControl) reset(cfg *config.Config) {
	l.build().reset(cfg)
}

// autoRescueStuckVisible 判断卡死任务自动救援超时设置是否显示。
func autoRescueStuckVisible(st *SettingsState) bool {
	if st == nil {
		return true
	}
	st.domainSignal(settingsDomainCfg).Get()
	return st.cfg.Workbench.AutoRescueStuckEnabled()
}

// kanbanSections 是「Git 与看板」页中看板与自动化页签的分节声明。
var kanbanSections = []settingsSection{
	{
		ID:       "workbench.kanban",
		Title:    "看板与任务",
		TitleKey: "setPageWbSecKanbanTasks",
		Rows: []setting{
			{
				ID:       "row-kanban-default-view",
				TitleKey: "setPageWbDefaultView",
				Aliases:  []string{"看板", "视图", "kanban", "list", "任务", "工作区"},
				Control: choice(val(func(c *config.Config) *string { return &c.Workbench.KanbanDefaultView }, config.KanbanViewKanban), []choiceOption{
					{Value: config.KanbanViewKanban, LabelKey: "setPageWbViewKanban"},
					{Value: config.KanbanViewList, LabelKey: "setPageWbViewList"},
				}),
			},
			{
				ID:       "row-kanban-run-in-worktree",
				TitleKey: "setPageWbRunInWorktree",
				Aliases:  []string{"看板", "任务", "工作树", "worktree"},
				Control:  toggle(ptr(func(c *config.Config) **bool { return &c.Workbench.KanbanRunInWorktree }, true)),
			},
			{
				ID:       "row-kanban-auto-review",
				TitleKey: "setPageWbAutoReview",
				Aliases:  []string{"看板", "任务", "完成", "验收", "review", "审查", "子代理"},
				Control:  toggle(ptr(func(c *config.Config) **bool { return &c.Workbench.KanbanAutoReview }, true)),
			},
			{
				ID:       "row-tasks-auto-merge-worktree",
				TitleKey: "setPageWbAutoMergeWorktree",
				Aliases:  []string{"看板", "任务", "验收", "合并", "worktree"},
				Control:  toggle(ptr(func(c *config.Config) **bool { return &c.Workbench.TasksAutoMergeWorktree }, true)),
			},
			{
				ID:       "row-kanban-auto-start-on-create",
				TitleKey: "setPageWbAutoStartOnCreate",
				Aliases:  []string{"看板", "任务", "创建", "启动"},
				Control:  toggle(val(func(c *config.Config) *bool { return &c.Workbench.KanbanAutoStartOnCreate }, false)),
			},
			{
				ID:       "row-kanban-mcp-tools",
				TitleKey: "setPageWbKanbanAllowAI",
				Aliases:  []string{"看板", "MCP", "工具", "tool", "会话", "agent", "普通会话暴露单一入口", "入口", "kanban"},
				Control: toggle(bindCustom(true,
					func(c *config.Config) bool { return c.Workbench.KanbanMCPToolsEnabled() },
					func(c *config.Config, on bool) {
						v1, v2 := on, on
						c.Workbench.KanbanMCPEnabled = &v1
						c.Workbench.KanbanEntryOrdinary = &v2
					},
					func(c *config.Config) {
						c.Workbench.KanbanMCPEnabled = nil
						c.Workbench.KanbanEntryOrdinary = nil
					},
				)),
			},
		},
	},
	{
		ID:       "workbench.automation",
		Title:    "自动化",
		TitleKey: "setPageWbSecAutomation",
		Rows: []setting{
			{
				ID:       "row-automation-prevent-sleep",
				TitleKey: "setPageGenPreventSleep",
				Aliases:  []string{"保持唤醒", "定时任务前保持唤醒", "防休眠", "自动化", "休眠"},
				Control:  toggle(ptr(func(c *config.Config) **bool { return &c.Automation.PreventSleep }, true)),
			},
		},
	},
}

// advancedKanban 是看板与自动化的高级设置。
var advancedKanban = settingsSection{
	ID:        "advanced.kanban",
	Title:     "高级",
	TitleKey:  "setPageAdvanced",
	Collapsed: true,
	Rows: []setting{
		{
			ID:       "row-kanban-auto-rescue-stuck",
			TitleKey: "setPageWbAutoRescueStuck",
			Aliases:  []string{"看板", "任务", "卡死", "救援", "stuck"},
			Control:  toggle(ptr(func(c *config.Config) **bool { return &c.Workbench.AutoRescueStuck }, true)),
		},
		{
			ID:       "row-kanban-stuck-nudge-timeout",
			TitleKey: "setPageWbNudgeTimeout",
			Aliases:  []string{"看板", "卡死", "提醒", "超时", "stuck", "分钟"},
			Visible:  autoRescueStuckVisible,
			Control:  nudgeTimeoutControl{},
		},
		{
			ID:       "row-kanban-stuck-interrupt-timeout",
			TitleKey: "setPageWbInterruptTimeout",
			Aliases:  []string{"看板", "卡死", "中断", "超时", "stuck", "分钟"},
			Visible:  autoRescueStuckVisible,
			Control:  interruptTimeoutControl{},
		},
	},
}

// advancedWorkbench 保留供兼容引用。
var advancedWorkbench = advancedKanban

var pageWorkbench = settingsPage{
	ID:       "workbench",
	Title:    "工作台",
	TitleKey: "setCoreNavWorkbench",
	Icon:     IconLayoutDashboard(),
	Sections: append(append([]settingsSection{}, kanbanSections...), advancedKanban),
}

// renderPageWorkbench 兼容旧测试入口：渲染看板与自动化相关分节。
func renderPageWorkbench(st *SettingsState) {
	if c := ui.Current(); c != nil {
		st.bindUI(c)
	}
	renderSettingsTreePage(st, pageWorkbench)
}

type globalInstructionsControl struct{}

func (g globalInstructionsControl) render(st *SettingsState, s setting) {
	g.renderDisabled(st, s, false)
}

func (globalInstructionsControl) renderDisabled(st *SettingsState, s setting, disabled bool) {
	if st == nil {
		return
	}
	path := st.globalInstructions.path
	displayPath := formatDisplayPathHome(path)

	ui.Column().Key(s.ID+"-stack").Style(style.Width(style.Fill), style.Grow(1), style.Gap(Space2)).Children(func() {
		ui.Row().Key(s.ID+"-actions").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(Space2)).Children(func() {
			ui.Spacer()
			if displayPath != "" {
				Button(ButtonOpts{
					Key:     s.ID + "-path",
					Text:    displayPath,
					Icon:    IconFolderOpen(),
					Variant: ButtonGhost,
					Size:    ControlSM,
					Tooltip: displayPath,
					OnClick: func() { revealGlobalInstructionsPath(path) },
				})
			}
			Button(ButtonOpts{
				Key:      s.ID + "-expand",
				Text:     locale.T("setPageWbExpandEditor"),
				Icon:     IconSquareArrowOutUpRight(),
				Variant:  ButtonSecondary,
				Size:     ControlSM,
				Disabled: func() bool { return disabled },
				OnClick:  func() { openGlobalInstructionsEditor(st) },
			})
		})

		valSig := ui.NewSignal(st.globalInstructions.value)
		mounted := false
		ui.Watch(func() string {
			st.domainSignal(settingsDomainPage).Get()
			return st.globalInstructions.value
		}, func(v, _ string) {
			if !mounted {
				mounted = true
				return
			}
			if valSig.Peek() != v {
				valSig.Set(v)
			}
		})
		TextField(TextFieldProps{
			Key:       s.ID + "-area",
			Value:     valSig,
			Label:     s.Title,
			Multiline: true,
			MinLines:  6,
			MaxLines:  20,
			FillWidth: true,
			Disabled:  func() bool { return disabled },
			OnChange: func(text string) {
				st.globalInstructions.value = text
				st.globalInstructions.dirty = true
				st.noteTextEdit()
			},
		})
	})
}

func (globalInstructionsControl) reset(*config.Config) {}

// workbenchDocsControl 渲染项目文档的注入开关。文档清单随项目变化，无法静态声明成行，
// 因此在这里按清单动态绘制开关，并把结果写回 ContextInjectCustomDocs。
type workbenchDocsControl struct{}

func (d workbenchDocsControl) render(st *SettingsState, s setting) {
	d.renderDisabled(st, s, false)
}

var workbenchDocsRowRenderHook func()

func (d workbenchDocsControl) renderDisabled(st *SettingsState, s setting, disabled bool) {
	if st != nil {
		st.workbenchCtx.mu.Lock()
		if !st.workbenchCtx.guidanceInit {
			st.workbenchCtx.guidanceInit = true
			st.workbenchCtx.lastGuidance = !disabled
		} else if st.workbenchCtx.lastGuidance != !disabled {
			st.workbenchCtx.lastGuidance = !disabled
			st.workbenchCtx.loaded = false
		}
		st.workbenchCtx.mu.Unlock()
	}
	docsMemo := ui.NewMemoFunc(func() []workbenchInjectDoc {
		st.domainSignal(settingsDomainPage).Get()
		return workbenchContextInjectEntries(workbenchContextManifest(st))
	}, slices.Equal)
	ui.Show(func() bool { return len(docsMemo.Get()) == 0 }, func() {
		settingStatus(s.ID+"-empty", locale.T("setPageWbNoProjectDocs"))
	}, func() {
		ui.Column().Key(s.ID + "-list").Style(style.Gap(settingsCompactPadX)).Children(func() {
			ui.For(docsMemo, func(doc workbenchInjectDoc) string { return doc.refID }, func(doc workbenchInjectDoc) {
				if workbenchDocsRowRenderHook != nil {
					workbenchDocsRowRenderHook()
				}
				always := doc.refID == projctx.DocInstructions || doc.refID == projctx.DocOverview
				rowID := s.ID + doc.refID
				ctl := toggleFunc(
					func(*SettingsState) (bool, bool) {
						return always || contextInjectDocEnabled(st.cfg.Workbench.ContextInjectCustomDocs, doc.refID), false
					},
					func(_ *SettingsState, value bool) {
						if disabled || always {
							return
						}
						commitSettingsControl(st, func(cfg *config.Config) {
							cfg.Workbench.ContextInjectCustomDocs = setContextInjectDocEnabled(cfg.Workbench.ContextInjectCustomDocs, doc.refID, value)
						})
						invalidateWorkbenchContextCache(st)
					},
				)
				ui.Row().Key(rowID).Style(style.Gap(Space4), style.Align(style.Center)).Children(func() {
					ui.Text(doc.title).Style(style.FontSize(uiFontBind(TypeProse)), style.FontWeight(500), style.TextColor(style.Palette.Text), style.SingleLine(true), style.Grow(1))
					ctl.renderDisabled(st, setting{ID: rowID, Title: doc.title}, disabled || always)
					if always {
						settingBadge(rowID+"-always", locale.T("setPageWbAlwaysInject"))
					} else if doc.standard && !doc.exists {
						settingBadge(rowID+"-missing", locale.T("setPageWbNotCreated"))
					}
				})
			})
		})
	})
}

func (d workbenchDocsControl) reset(cfg *config.Config) {
	cfg.Workbench.ContextInjectCustomDocs = nil
}

// nudgeTimeoutControl 在提醒阈值变化后把中断阈值抬到提醒之后，避免出现提醒晚于中断的组合；界面单位为分钟。
type nudgeTimeoutControl struct{}

func nudgeTimeoutMinutesBind() bind[int] {
	return bindCustom(
		config.DefaultStuckNudgeTimeout/60,
		func(c *config.Config) int {
			sec := c.Workbench.StuckNudgeTimeout
			if sec <= 0 {
				sec = config.DefaultStuckNudgeTimeout
			}
			return sec / 60
		},
		func(c *config.Config, minutes int) {
			sec := minutes * 60
			c.Workbench.StuckNudgeTimeout = sec
			if c.Workbench.StuckInterruptTimeout <= sec {
				c.Workbench.StuckInterruptTimeout = sec + 60
			}
		},
		func(c *config.Config) {
			c.Workbench.StuckNudgeTimeout = config.DefaultStuckNudgeTimeout
		},
	)
}

func (n nudgeTimeoutControl) number() numberControl {
	return number(nudgeTimeoutMinutesBind(), locale.T("setPageUnitMinutes"), config.MinStuckNudgeTimeout/60, config.MaxStuckNudgeTimeout/60)
}

func (n nudgeTimeoutControl) render(st *SettingsState, s setting) {
	n.renderDisabled(st, s, false)
}

func (n nudgeTimeoutControl) renderDisabled(st *SettingsState, s setting, disabled bool) {
	n.number().renderDisabled(st, s, disabled)
}

func (n nudgeTimeoutControl) reset(cfg *config.Config) {
	n.number().reset(cfg)
}

// interruptTimeoutControl 的下限跟随提醒阈值，保证中断总在提醒之后；界面单位为分钟。
type interruptTimeoutControl struct{}

func interruptTimeoutMinutesBind() bind[int] {
	return bindCustom(
		config.DefaultStuckInterruptTimeout/60,
		func(c *config.Config) int {
			sec := c.Workbench.StuckInterruptTimeout
			if sec <= 0 {
				sec = config.DefaultStuckInterruptTimeout
			}
			return sec / 60
		},
		func(c *config.Config, minutes int) {
			c.Workbench.StuckInterruptTimeout = minutes * 60
		},
		func(c *config.Config) {
			c.Workbench.StuckInterruptTimeout = config.DefaultStuckInterruptTimeout
		},
	)
}

func (i interruptTimeoutControl) render(st *SettingsState, s setting) {
	i.renderDisabled(st, s, false)
}

func (i interruptTimeoutControl) renderDisabled(st *SettingsState, s setting, disabled bool) {
	nudge := st.cfg.Workbench.StuckNudgeTimeout
	if nudge <= 0 {
		nudge = config.DefaultStuckNudgeTimeout
	}
	maxMin := config.MaxStuckInterruptTimeout / 60
	lowerMin := min(max(nudge/60+1, config.MinStuckNudgeTimeout/60+1), maxMin)
	number(interruptTimeoutMinutesBind(), locale.T("setPageUnitMinutes"), lowerMin, maxMin).
		renderDisabled(st, s, disabled)
}

func (i interruptTimeoutControl) reset(cfg *config.Config) {
	cfg.Workbench.StuckInterruptTimeout = config.DefaultStuckInterruptTimeout
}

// terminalShellControl 渲染默认终端选择；选项来自当前系统可用的终端列表。
type terminalShellControl struct{}

func (t terminalShellControl) render(st *SettingsState, s setting) {
	t.renderDisabled(st, s, false)
}

func (t terminalShellControl) renderDisabled(st *SettingsState, s setting, disabled bool) {
	options, current := terminalAppOptions(st.cfg.Workbench.TerminalShell)
	curSig := ui.NewSignal(current)
	ui.Select(curSig, options).Key(s.ID+"-select").
		Label(s.Title).
		Style(style.Width(settingsSidePanelWidth), style.MinWidth(96), style.MaxWidth(settingsSidePanelWidth)).
		Disabled(disabled)
	mounted := false
	ui.Watch(curSig.Get, func(next, _ string) {
		if !mounted {
			mounted = true
			return
		}
		if disabled || next == current {
			return
		}
		commitSettingsControl(st, func(cfg *config.Config) { cfg.Workbench.TerminalShell = next })
	})
}

func (t terminalShellControl) reset(cfg *config.Config) {
	cfg.Workbench.TerminalShell = ""
}

type commandShellControl struct{}

func (t commandShellControl) render(st *SettingsState, s setting) {
	t.renderDisabled(st, s, false)
}

func (t commandShellControl) renderDisabled(st *SettingsState, s setting, disabled bool) {
	options, current := commandShellOptions(st.cfg.Workbench.CommandShell, loginenv.AvailableCommandShells())
	curSig := ui.NewSignal(current)
	ui.Select(curSig, options).Key(s.ID + "-select").
		Label(s.Title).
		Style(style.Width(settingsSidePanelWidth)).
		Disabled(disabled)
	mounted := false
	ui.Watch(curSig.Get, func(next, _ string) {
		if !mounted {
			mounted = true
			return
		}
		if disabled || next == current {
			return
		}
		pref := commandShellPreference(next)
		commitSettingsControl(st, func(cfg *config.Config) { cfg.Workbench.CommandShell = pref })
	})
}

func (t commandShellControl) reset(cfg *config.Config) {
	cfg.Workbench.CommandShell = ""
}

func commandShellOptions(current string, available []string) (options []string, selected string) {
	autoLabel := locale.T("setPageAuto")
	options, selected = []string{autoLabel}, autoLabel
	for _, pref := range available {
		var label string
		switch pref {
		case "git-bash":
			label = "Git Bash"
		case "pwsh":
			label = "PowerShell 7"
		case "powershell":
			label = "Windows PowerShell"
		default:
			continue
		}
		options = append(options, label)
		if pref == current {
			selected = label
		}
	}
	return options, selected
}

func commandShellPreference(label string) string {
	switch label {
	case "Git Bash":
		return "git-bash"
	case "PowerShell 7":
		return "pwsh"
	case "Windows PowerShell":
		return "powershell"
	}
	return ""
}

type workbenchInjectDoc struct {
	refID    string // 配置中保存的 key
	title    string // 展示标题
	standard bool
	exists   bool
}

// workbenchContextInjectEntries 把清单展开为注入开关列表：四篇标准文档在前（缺失也列出），自定义文档在后。
// refID 与注入侧 BuildGuidanceWithOptions 使用的 key 对齐：标准文档为名称，自定义文档为 docs/<file>。
func workbenchContextInjectEntries(manifest *projctx.Manifest) []workbenchInjectDoc {
	if manifest == nil {
		return nil
	}
	var docs []workbenchInjectDoc
	for _, info := range manifest.Standard() {
		docs = append(docs, workbenchInjectDoc{refID: info.RefID(), title: info.Title, standard: true, exists: info.Exists})
	}
	for _, info := range manifest.Custom() {
		docs = append(docs, workbenchInjectDoc{refID: info.RefID(), title: info.Title, exists: info.Exists})
	}
	return docs
}

// contextInjectDocKey 把配置中保存的注入 key 规整为文档 refID；无法识别时原样返回。
// 历史配置里自定义文档按文件名保存（notes.md），这里规整为 docs/notes.md 以兼容旧值。
func contextInjectDocKey(name string) string {
	// docs/ 下的自定义文档不能交给 ParseRef：它去掉前缀后会按标准名匹配，docs/notes.md 会被当成标准文档 notes。
	if strings.HasPrefix(name, projctx.DocsDir+"/") {
		return name
	}
	ref, err := projctx.ParseRef(name)
	if err != nil {
		return name
	}
	if ref.Standard {
		return ref.Info.Name
	}
	return projctx.DocsDir + "/" + ref.Name
}

// contextInjectDocEnabled 判断文档是否已被选入注入列表；name 可以是 refID 或历史保存的文件名。
func contextInjectDocEnabled(names []string, name string) bool {
	want := contextInjectDocKey(name)
	for _, n := range names {
		if n == name || contextInjectDocKey(n) == want {
			return true
		}
	}
	return false
}

// setContextInjectDocEnabled 按开关状态增删注入文档，保持其余顺序不变；name 以 refID 形式保存。
func setContextInjectDocEnabled(names []string, name string, enabled bool) []string {
	key := contextInjectDocKey(name)
	out := make([]string, 0, len(names)+1)
	for _, n := range names {
		if n == key || n == name || contextInjectDocKey(n) == key {
			continue
		}
		out = append(out, n)
	}
	if enabled {
		out = append(out, key)
	}
	return out
}
