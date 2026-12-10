package mcodeui

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mcode/internal/config"
	"mcode/internal/git"
	"mcode/internal/locale"
)

type sourceControlTab int

const (
	sourceControlTabGit sourceControlTab = iota
	sourceControlTabKanban
)

func generateCommitMessageVisible(st *SettingsState) bool {
	if st == nil {
		return true
	}
	st.domainSignal(settingsDomainCfg).Get()
	return st.cfg.SourceControl.GenerateCommitMessageEnabled()
}

func cloneIgnoredPatternsVisible(st *SettingsState) bool {
	if st == nil {
		return true
	}
	st.domainSignal(settingsDomainCfg).Get()
	return git.CloneIgnoredSupported() && st.cfg.SourceControl.CloneIgnoredOnWorktreeEnabled()
}

// advancedSourceControl 是 Git 与工作树的高级设置。
var advancedSourceControl = settingsSection{
	ID:        "advanced.sourceControl",
	Title:     "高级",
	TitleKey:  "setExtScSecAdvanced",
	Collapsed: true,
	Rows: []setting{
		{
			ID:       "row-sc-init-submodules",
			TitleKey: "setExtScInitSubmodules",
			Aliases:  []string{"工作树", "子模块", "submodule", "worktree", "默认"},
			Lock:     "init-submodules",
			Control: gitToggleControl{
				b: ptr(func(c *config.Config) **bool { return &c.SourceControl.InitSubmodules }, true),
				sync: func(cfg *config.Config) {
					git.SetInitSubmodules(cfg.SourceControl.InitSubmodulesEnabled())
				},
			},
		},
		{
			ID:       "row-sc-clone-ignored",
			TitleKey: "setExtScCloneIgnored",
			Aliases:  []string{"工作树", "克隆", "依赖", "node_modules", "worktree", "APFS", "复制", "忽略"},
			Lock:     "clone-ignored-on-worktree",
			Enabled:  func(st *SettingsState) bool { return git.CloneIgnoredSupported() },
			Control: gitToggleControl{
				b: ptr(func(c *config.Config) **bool { return &c.SourceControl.CloneIgnoredOnWorktree }, true),
				sync: func(cfg *config.Config) {
					git.SetCloneIgnored(cfg.SourceControl.CloneIgnoredOnWorktreeEnabled(), cfg.SourceControl.CloneIgnoredPatternList())
				},
			},
		},
		{
			ID:       "row-sc-clone-ignored-patterns",
			TitleKey: "setExtScClonePatterns",
			Aliases:  []string{"工作树", "克隆", "目录", "glob", "node_modules", "逗号", "通配"},
			Lock:     "clone-ignored-on-worktree",
			Visible:  cloneIgnoredPatternsVisible,
			Control:  gitPatternsControl{},
		},
	},
}

var pageSourceControl = settingsPage{
	ID:       "sourceControl",
	Title:    "Git 与看板",
	TitleKey: "setCoreNavSourceControl",
	Icon:     IconGitBranch(),
	Keywords: []string{
		"git", "commit", "titles", "text generation", "clone",
		"repository", "repositories", "repo",
		"版本控制", "仓库", "分支", "worktree", "工作树",
		"kanban", "board", "task", "tasks", "automation", "sleep", "看板", "任务", "自动化", "唤醒",
	},
	Sections: []settingsSection{
		{
			ID:       "sourceControl.commit",
			Title:    "提交",
			TitleKey: "setExtScSecCommit",
			Rows: []setting{
				{
					ID:       "row-sc-auto-commit",
					TitleKey: "setExtScAutoCommit",
					Aliases:  []string{"提交", "commit", "auto", "worktree", "single"},
					Lock:     "auto-commit",
					Control:  toggle(ptr(func(c *config.Config) **bool { return &c.SourceControl.AutoCommit }, true)),
				},
				{
					ID:       "row-sc-generate-commit-msg",
					TitleKey: "setExtScGenerateCommitMsg",
					Aliases:  []string{"提交", "commit", "utility", "模型"},
					Lock:     "generate-commit-message",
					Control:  toggle(ptr(func(c *config.Config) **bool { return &c.SourceControl.GenerateCommitMessage }, true)),
				},
				{
					ID:       "row-sc-commit-instructions",
					TitleKey: "setExtScCommitInstructions",
					Aliases:  []string{"提交", "commit", "规范", "指令", "prompt"},
					Lock:     "commit-instructions",
					Visible:  generateCommitMessageVisible,
					Control:  commitInstructionsControl{},
				},
			},
		},
		{
			ID:       "sourceControl.worktrees",
			Title:    "工作区与工作树",
			TitleKey: "setExtScSecWorktrees",
			Rows: []setting{
				{
					ID:       "row-sc-default-workspace-mode",
					TitleKey: "setExtScDefaultWorkspaceMode",
					Aliases:  []string{"工作区", "工作树", "worktree", "local", "本地", "独立", "新会话", "形态", "目录"},
					Lock:     "default-workspace-mode",
					Control: choice(val(func(c *config.Config) *string { return &c.SourceControl.DefaultWorkspaceMode }, config.WorkspaceModeLocal), []choiceOption{
						{Value: config.WorkspaceModeLocal, LabelKey: "setExtScModeLocal"},
						{Value: config.WorkspaceModeWorktree, LabelKey: "setExtScModeWorktree"},
					}),
				},
				{
					ID:       "row-sc-worktree-location",
					TitleKey: "setExtScWorktreeLocation",
					Aliases:  []string{"工作树", "worktree", "目录", "数据目录", "项目内"},
					Lock:     "worktree-location",
					Control: choice(val(func(c *config.Config) *string { return &c.SourceControl.WorktreeLocation }, config.WorktreeLocationCentral), []choiceOption{
						{Value: config.WorktreeLocationCentral, LabelKey: "setExtScLocCentral"},
						{Value: config.WorktreeLocationProject, LabelKey: "setExtScLocProject"},
					}),
				},
				{
					ID:       "row-sc-auto-cleanup-delete",
					TitleKey: "setExtScAutoCleanupDelete",
					Aliases:  []string{"工作树", "删除", "清理", "cleanup", "会话", "分支", "移除"},
					Lock:     "auto-cleanup-worktrees-on-delete",
					Control:  toggle(ptr(func(c *config.Config) **bool { return &c.SourceControl.AutoCleanupWorktreesOnDelete }, true)),
				},
				{
					ID:       "row-sc-auto-cleanup-merged",
					TitleKey: "setExtScAutoCleanupMerged",
					Aliases:  []string{"工作树", "合并", "清理", "merged", "cleanup", "分支", "任务"},
					Lock:     "auto-cleanup-merged-worktrees",
					Control:  toggle(ptr(func(c *config.Config) **bool { return &c.SourceControl.AutoCleanupMergedWorktrees }, true)),
				},
				{
					ID:       "row-sc-worktree-cleanup",
					TitleKey: "setExtScWorktreeCleanup",
					Aliases:  []string{"工作树", "清理", "worktree"},
					Control:  link(worktreeCleanupCount, "worktree"),
				},
			},
		},
		advancedSourceControl,
	},
}

var sourceControlGitSectionCount int

func init() {
	sourceControlGitSectionCount = len(pageSourceControl.Sections)
	pageSourceControl.Sections = append(pageSourceControl.Sections, kanbanSections...)
	pageSourceControl.Sections = append(pageSourceControl.Sections, advancedKanban)
	settingsTreePageDefs = append(settingsTreePageDefs, pageSourceControl)
}

func sourceControlTabValid(tab sourceControlTab) sourceControlTab {
	if tab < sourceControlTabGit || tab > sourceControlTabKanban {
		return sourceControlTabGit
	}
	return tab
}

func sourceControlTabSections(tab sourceControlTab) []settingsSection {
	if tab == sourceControlTabKanban {
		return pageSourceControl.Sections[sourceControlGitSectionCount:]
	}
	return pageSourceControl.Sections[:sourceControlGitSectionCount]
}

func sourceControlTabForRowID(id string) (sourceControlTab, bool) {
	if id == "" {
		return 0, false
	}
	if strings.HasPrefix(id, "row-kanban-") || strings.HasPrefix(id, "row-tasks-") || id == "row-automation-prevent-sleep" {
		return sourceControlTabKanban, true
	}
	if strings.HasPrefix(id, "row-sc-") {
		return sourceControlTabGit, true
	}
	return 0, false
}

func sourceControlTabForTarget(id, section string) (sourceControlTab, bool) {
	if strings.HasPrefix(section, "workbench.") || section == "advanced.kanban" {
		return sourceControlTabKanban, true
	}
	if tab, ok := sourceControlTabForRowID(id); ok {
		return tab, true
	}
	return sourceControlTabGit, true
}

func syncSourceControlTab(st *SettingsState) sourceControlTab {
	if st == nil {
		return sourceControlTabGit
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if tab, ok := sourceControlTabForRowID(st.jumpToItemID); ok {
		st.sourceControlTab = tab
	} else if tab, ok := sourceControlTabForRowID(st.highlightItemID); ok {
		st.sourceControlTab = tab
	}
	st.sourceControlTab = sourceControlTabValid(st.sourceControlTab)
	return st.sourceControlTab
}

func setSourceControlTab(st *SettingsState, tab sourceControlTab) {
	if st == nil {
		return
	}
	tab = sourceControlTabValid(tab)
	st.mu.Lock()
	changed := st.sourceControlTab != tab
	st.sourceControlTab = tab
	if targetTab, ok := sourceControlTabForRowID(st.jumpToItemID); ok && targetTab != tab {
		st.jumpToItemID = ""
	}
	if targetTab, ok := sourceControlTabForRowID(st.highlightItemID); ok && targetTab != tab {
		st.highlightItemID = ""
	}
	st.mu.Unlock()
	if changed {
		st.publish(settingsDomainPage)
	}
}

func renderPageSourceControl(st *SettingsState) {
	st.bindUI(ui.Current())
	tab := syncSourceControlTab(st)
	selected := ui.NewSignal(int(tab))
	ui.Watch(func() int {
		st.domainSignal(settingsDomainPage).Get()
		return int(syncSourceControlTab(st))
	}, func(v, _ int) {
		selected.Set(v)
	})
	ui.Column().Key("source-control-page").Style(style.Width(style.Fill), style.Gap(settingsSectionGap)).Children(func() {
		SegmentedFill("source-control-tab", selected, []Segment{
			{Label: locale.T("setExtScTabGit")},
			{Label: locale.T("setExtScTabKanban")},
		}, func(next int) {
			if int(syncSourceControlTab(st)) != next {
				setSourceControlTab(st, sourceControlTab(next))
			}
		})

		ui.Dynamic(func() {
			tabPage := pageSourceControl
			tabPage.Sections = sourceControlTabSections(sourceControlTab(selected.Get()))
			renderSettingsTreePage(st, tabPage)
		})
	})
}

// commitInstructionsControl 保留多行输入：text 控件只有单行，附加说明需要整段编辑。
type commitInstructionsControl struct{}

func (commitInstructionsControl) render(st *SettingsState, s setting) {
	commitInstructionsControl{}.renderDisabled(st, s, false)
}

func (commitInstructionsControl) renderDisabled(st *SettingsState, s setting, disabled bool) {
	st.mu.Lock()
	st.cfgMu.Lock()
	draft := st.cfg.SourceControl.CommitInstructions
	st.cfgMu.Unlock()
	st.mu.Unlock()
	draftSig := ui.NewSignal(draft)
	TextField(TextFieldProps{
		Key:         s.ID + "-area",
		Value:       draftSig,
		Label:       s.resolved().Title,
		Placeholder: "Conventional Commits",
		Multiline:   true,
		MinLines:    3,
		MaxLines:    8,
		FillWidth:   true,
		Disabled:    func() bool { return disabled },
		OnChange: func(text string) {
			st.mu.Lock()
			st.cfgMu.Lock()
			st.cfg.SourceControl.CommitInstructions = text
			st.cfgMu.Unlock()
			st.mu.Unlock()
			st.noteTextEdit()
		},
	})
}

func (commitInstructionsControl) reset(cfg *config.Config) {
	cfg.SourceControl.CommitInstructions = ""
}

// resettableCustomControl 让复杂的现有控件也能参与页面树的重置。
type resettableCustomControl struct {
	renderFn func(st *SettingsState, s setting)
	resetFn  func(cfg *config.Config)
}

func (r resettableCustomControl) render(st *SettingsState, s setting) {
	r.renderFn(st, s)
}

func (r resettableCustomControl) renderDisabled(st *SettingsState, s setting, disabled bool) {
	r.renderFn(st, s)
}

func (r resettableCustomControl) reset(cfg *config.Config) {
	r.resetFn(cfg)
}

// gitToggleControl 在开关写入配置后同步 git 包的全局默认值。
type gitToggleControl struct {
	b    bind[bool]
	sync func(cfg *config.Config)
}

func (g gitToggleControl) render(st *SettingsState, s setting) {
	g.renderDisabled(st, s, false)
}

func (g gitToggleControl) renderDisabled(st *SettingsState, s setting, disabled bool) {
	old := g.b.value(&st.cfg)
	toggle(g.b).renderDisabled(st, s, disabled)
	if disabled || g.b.value(&st.cfg) == old {
		return
	}
	if g.sync != nil {
		g.sync(&st.cfg)
	}
}

func (g gitToggleControl) reset(cfg *config.Config) {
	g.b.reset(cfg)
	if g.sync != nil {
		g.sync(cfg)
	}
}

// gitPatternsControl 在文本写入配置后同步 git 包的忽略目录设置。
type gitPatternsControl struct{}

func (gitPatternsControl) bind() bind[string] {
	return bind[string]{
		field: func(c *config.Config) **string { return &c.SourceControl.CloneIgnoredPatterns },
		def:   config.DefaultCloneIgnoredPatterns,
	}
}

func (g gitPatternsControl) render(st *SettingsState, s setting) {
	g.renderDisabled(st, s, false)
}

func (g gitPatternsControl) renderDisabled(st *SettingsState, s setting, disabled bool) {
	old := st.cfg.SourceControl.CloneIgnoredPatternsText()
	text(g.bind(), config.DefaultCloneIgnoredPatterns).renderDisabled(st, s, disabled)
	if disabled || st.cfg.SourceControl.CloneIgnoredPatternsText() == old {
		return
	}
	git.SetCloneIgnored(st.cfg.SourceControl.CloneIgnoredOnWorktreeEnabled(), st.cfg.SourceControl.CloneIgnoredPatternList())
}

func (g gitPatternsControl) reset(cfg *config.Config) {
	// 目录名单是用户自己维护的列表数据，settingsResetKeepFields 也明确保留它；
	// 页面树重置不应把它改回默认值。
}

// modelSelectionFromConfig 把配置中的模型选择转换为组件使用的 ModelSelection。
func modelSelectionFromConfig(sel config.ModelSelectionConfig) ModelSelection {
	return ModelSelection{Provider: sel.Provider, Model: sel.Model, Effort: sel.Effort, Fast: sel.Fast}
}

// saveCommitMessageModel 持久化「提交信息 / 会话标题生成模型」的选择。
func saveCommitMessageModel(st *SettingsState, sel ModelSelection) {
	// 改 cfg 要同时持有 mu 与 cfgMu（顺序 mu → cfgMu），save 与 invalidate 在两把锁之外调。
	st.mu.Lock()
	st.cfgMu.Lock()
	st.cfg.SourceControl.CommitMessageModel = config.ModelSelectionConfig{
		Provider: sel.Provider,
		Model:    sel.Model,
		Effort:   sel.Effort,
		Fast:     sel.Fast,
	}
	st.cfgMu.Unlock()
	st.mu.Unlock()
	st.save()
	st.publish(settingsDomainPage, settingsDomainCfg)
}
