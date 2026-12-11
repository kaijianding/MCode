package mcodeui

import (
	"strings"

	"mcode/internal/locale"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func renderAutomationConfig(a Automation) {
	ui.Column().Key("automation-config").Style(s.Width(s.Fill), s.Gap(Space7), motionTransition(ui.Transition{Animation: ui.Animation{Duration: DurBase, Ease: EaseOut}, Opacity: true}, s.Opacity(0), s.Attr{})).Children(func() {
		ui.Text(a.Prompt).Style(s.FontSize(uiFontBind(TypeBody)), s.Width(s.Fill), s.TextColor(s.Palette.Text)).Selectable()
		section := func(key, title string, body func()) {
			ui.Column().Key(key).Style(s.Width(s.Fill), s.Gap(Space3)).Children(func() {
				ui.Text(title).Style(s.FontSize(uiFontBind(TypeBody)), s.FontWeight(500), s.TextColor(s.Palette.Text))
				body()
			})
		}
		field := func(name, value string) {
			if strings.TrimSpace(value) != "" {
				ui.Text(locale.T("swmFieldKV", "name", name, "value", value)).Style(s.FontSize(uiFontBind(TypeFootnote)), s.Width(s.Fill), s.TextColor(s.Palette.Text)).Selectable()
			}
		}
		section("automation-config-schedule", locale.T("swmAutoSectionSchedule"), func() {
			schedule := automationScheduleText(a.Schedule)
			if a.Schedule.Timezone != "" {
				schedule += " · " + a.Schedule.Timezone
			}
			field(locale.T("swmAutoFieldSchedule"), schedule)
			status := locale.T("swmAutoStatusPaused")
			if a.Enabled {
				status = locale.T("swmAutoStatusEnabled")
			}
			field(locale.T("swmAutoFieldStatus"), status)
		})
		section("automation-config-execution", locale.T("swmAutoSectionExecution"), func() {
			field(locale.T("swmAutoFieldRunMode"), a.RunMode)
			field(locale.T("swmAutoFieldProvider"), a.Provider)
			field(locale.T("swmAutoFieldModel"), a.Model)
			field(locale.T("swmAutoFieldEffort"), a.Effort)
			if a.RuntimeMode != "" {
				field(locale.T("swmAutoFieldPermission"), automationRuntimeModeLabel(a.RuntimeMode))
			}
		})
		section("automation-config-limits", locale.T("swmAutoSectionLimits"), func() {
			field(locale.T("swmAutoFieldStopWhen"), a.StopWhen)
			maxRuns := a.MaxRuns
			if maxRuns == 0 {
				maxRuns = a.MaxIterations
			}
			limit := locale.T("swmAutoUnlimited")
			if maxRuns != 0 {
				limit = locale.T("swmAutoMaxRunsCount", "count", maxRuns)
			}
			field(locale.T("swmAutoFieldRunLimit"), limit)
			catchUp := locale.T("swmAutoSwitchOff")
			if a.CatchUp {
				catchUp = locale.T("swmAutoSwitchOn")
			}
			field(locale.T("swmAutoFieldCatchUp"), catchUp)
			if a.MaxConsecutiveFailures > 0 {
				field(locale.T("swmAutoFieldPause"), locale.T("swmAutoPauseAfterFailures", "count", a.MaxConsecutiveFailures))
			}
		})
	})
}
