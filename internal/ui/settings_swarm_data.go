package mcodeui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mcode/internal/config"
	"mcode/internal/locale"
)

var advancedOrchestration = settingsSection{
	ID:        "advanced.orchestration",
	Title:     "高级",
	TitleKey:  "setPageAdvanced",
	Collapsed: true,
	Visible:   swarmEnabled,
	Rows: []setting{
		{
			ID: "row-swarm-workspace-mode", TitleKey: "setPageSwarmWorkspaceMode", Lock: "swarm-workspace-mode",
			Aliases: []string{"每个子代理在独立工作树里改代码，互不干扰"},
			Control: choice(
				val(func(c *config.Config) *string { return &c.Orchestration.WorkspaceMode }, config.WorkspaceModeWorktree),
				[]choiceOption{
					{Value: config.WorkspaceModeWorktree, LabelKey: "setPageSwarmModeWorktree"},
					{Value: config.WorkspaceModeShared, LabelKey: "setPageSwarmModeShared"},
				},
			),
		},
		swarmForwardQuestionSetting(),
		{
			ID: "row-swarm-retry-failed", TitleKey: "setPageSwarmRetryFailed", Lock: "swarm-retry-failed",
			Aliases: []string{"子代理遇到异常失败时自动重试一次"},
			Control: toggle(val(func(c *config.Config) *bool { return &c.Orchestration.RetryFailed }, true)),
		},
		{
			ID: "row-swarm-auto-pops-bees", TitleKey: "setPageSwarmAutoPopBees",
			Aliases: []string{"关闭时集中显示，开启时为空间允许的子代理分别显示面板"},
			Control: toggle(val(func(c *config.Config) *bool { return &c.Orchestration.AutoPopsBees }, true)),
		},
		{
			ID: "row-swarm-max-bees", TitleKey: "setPageSwarmMaxBees", Lock: "swarm-max-bees",
			Aliases: []string{"子代理", "并发", "默认", "自动"},
			Control: number(val(func(c *config.Config) *int { return &c.Orchestration.MaxBees }, 4), "", config.MinSwarmMaxBees, config.MaxSwarmMaxBees),
		},
		{
			ID: "row-swarm-max-rounds", TitleKey: "setPageSwarmMaxRounds",
			Aliases: []string{"子代理", "派发", "默认", "不限"},
			Control: localizedNumberFn(func() numberControl {
				return numberControl{b: val(func(c *config.Config) *int { return &c.Orchestration.MaxRounds }, 10), unit: locale.T("setPageSwarmUnitRounds"), min: config.MinSwarmMaxRounds, max: config.MaxSwarmMaxRounds, display: func(v int) int { return max(0, v) }}
			}),
		},
		{
			ID: "row-swarm-bee-timeout", TitleKey: "setPageSwarmBeeTimeout", Lock: "swarm-bee-timeout",
			Aliases: []string{"子代理", "超时", "默认"},
			Control: localizedNumberFn(func() numberControl {
				return numberControl{b: val(func(c *config.Config) *int { return &c.Orchestration.BeeTimeoutMinutes }, config.DefaultSwarmBeeTimeoutMinutes), unit: locale.T("setPageUnitMinutes"), min: config.MinSwarmBeeTimeoutMinutes, max: config.MaxSwarmBeeTimeoutMinutes, display: func(v int) int {
					if v <= 0 {
						return config.DefaultSwarmBeeTimeoutMinutes
					}
					return min(max(v, config.MinSwarmBeeTimeoutMinutes), config.MaxSwarmBeeTimeoutMinutes)
				}}
			}),
		},
		{
			ID: "row-swarm-request-timeout", TitleKey: "setPageSwarmRequestTimeout", Lock: "swarm-request-timeout",
			Aliases: []string{"子代理", "超时", "默认"},
			Control: localizedNumberFn(func() numberControl {
				return numberControl{b: val(func(c *config.Config) *int { return &c.Orchestration.RequestTimeoutMinutes }, config.DefaultSwarmRequestTimeoutMinutes), unit: locale.T("setPageUnitMinutes"), min: config.MinSwarmRequestTimeoutMinutes, max: config.MaxSwarmRequestTimeoutMinutes, step: 10, display: func(v int) int {
					if v <= 0 {
						return config.DefaultSwarmRequestTimeoutMinutes
					}
					return min(max(v, config.MinSwarmRequestTimeoutMinutes), config.MaxSwarmRequestTimeoutMinutes)
				}}
			}),
		},
		{
			ID: "row-swarm-review-max-lines", TitleKey: "setPageSwarmReviewMaxLines", Lock: "swarm-review-bees",
			Aliases: []string{"审查", "行数", "默认"},
			Control: localizedNumberFn(func() numberControl {
				return numberControl{b: val(func(c *config.Config) *int { return &c.Orchestration.ReviewMaxChangedLines }, config.DefaultReviewMaxChangedLines), unit: locale.T("setPageWbUnitLines"), min: config.MinReviewMaxChangedLines, max: config.MaxReviewMaxChangedLines, display: func(v int) int { return max(0, v) }}
			}),
			Visible: func(st *SettingsState) bool {
				return swarmEnabled(st) && (st == nil || st.cfg.Orchestration.ReviewModeValue() == config.ReviewModeAI)
			},
		},
	},
}

var stewardAdvancedSection = settingsSection{
	ID:        "sec-steward-advanced",
	Title:     "高级",
	TitleKey:  "setPageAdvanced",
	Collapsed: true,
	Visible:   stewardEnabled,
	Rows: []setting{
		{ID: "row-steward-cli-fallback", TitleKey: "setPageStewardCLIFallback", Control: toggle(
			val(func(cfg *config.Config) *bool { return &cfg.Orchestration.Steward.CLIFallback }, false))},
		{
			ID: "row-steward-home-dir", TitleKey: "setPageStewardHomeDir",
			Aliases: []string{"总管", "存储", "目录", "默认"},
			Control: custom(func(st *SettingsState) {
				ui.Text(func() string {
					st.domainSignal(settingsDomainCfg).Get()
					return st.cfg.Orchestration.Steward.ResolvedHomeDir(st.dataDir)
				}).Style(s.FontSize(uiFontBind(TypeFootnote)), s.TextColor(s.Palette.TextMuted))
			}),
		},
	},
}

// codexBeeHistorySetting 是归位到 Codex 供应商详情面板的「Codex 子会话历史」设置行。
var codexBeeHistorySetting = setting{
	ID:       "row-swarm-archives-codex-bees",
	TitleKey: "setPageSwarmCodexHistory",
	Lock:     "swarm-archives-codex-bees",
	Aliases:  []string{"Codex", "只归档成功完成的 Codex 子会话，可后续恢复", "子会话", "归档", "保留"},
	Control: choice(
		bindCustom("keep",
			func(c *config.Config) string {
				if c.Orchestration.ArchivesCodexBees {
					return "archive"
				}
				return "keep"
			},
			func(c *config.Config, v string) {
				c.Orchestration.ArchivesCodexBees = v == "archive"
			},
			func(c *config.Config) {
				c.Orchestration.ArchivesCodexBees = false
			},
		),
		[]choiceOption{
			{Value: "keep", LabelKey: "setPageSwarmCodexKeep"},
			{Value: "archive", LabelKey: "setPageSwarmCodexArchive"},
		},
	),
}

// renderCodexBeeHistoryRow 在 Codex 供应商设置面板中渲染「Codex 子会话历史」行。
func renderCodexBeeHistoryRow(st *SettingsState) {
	renderSettingsTreeSetting(st, codexBeeHistorySetting)
}
