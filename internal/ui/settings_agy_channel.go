package mcodeui

import (
	"github.com/egoist/mygo/ui"

	"mcode/internal/locale"
	"mcode/internal/providers/agy"
)

func renderAgyChannelRow(c *ui.Context, st *SettingsState, locked bool) {
	st.mu.Lock()
	setting := st.providerRows.settings["agy"]
	_, loaded := st.providerRows.settings["agy"]
	saving := st.providerRows.saving["agy"]
	version := st.providerRows.versions["agy"].Installed
	saveErr := st.providerRows.saveErr["agy"]
	st.mu.Unlock()
	disabled := locked || saving || !loaded
	acpSupported := agy.ACPSupported(version)
	renderSettingRow(c, "row-agy-channel", locale.T("setExtAgyConnectionMethod"), func() {
		if acpSupported {
			ui.Text(c, "ACP").FontSize(uiFont(TypeBody)).TextColor(ThemeSecondaryText(c))
			return
		}
		if setting.AgyPrintModeConfirmed {
			ui.Row(c.Key("agy-channel-confirmed")).
				AlignItems(ui.Center).
				Gap(Space3).
				Children(func() {
					ui.Text(c, locale.T("setExtAgyPrintMode")).FontSize(uiFont(TypeBody)).TextColor(ThemeSecondaryText(c))
					Button(c, ButtonOpts{
						Key:      "btn-agy-printmode-revoke",
						Text:     locale.T("setExtRevoke"),
						Variant:  ButtonSecondary,
						Size:     ControlSM,
						Disabled: disabled,
						OnClick: func() {
							saveProviderRowSetting(st, "agy", func(s *ProviderSetting) { s.AgyPrintModeConfirmed = false })
						},
					})
				})
			return
		}
		Button(c, ButtonOpts{
			Key:      "btn-agy-printmode-enable",
			Text:     locale.T("setExtAgyUsePrintMode"),
			Variant:  ButtonDanger,
			Size:     ControlSM,
			Disabled: disabled,
			OnClick: func() {
				st.mu.Lock()
				st.providerRows.agyPrintModeConfirmOpen = true
				st.mu.Unlock()
				st.invalidate()
			},
		})
	})
	if !acpSupported {
		renderSettingRow(c, "row-agy-channel-update", locale.T("setExtAgyRequiresVersion"), func() {
			_, available := providerTerminalCommand(st, "agy", "update")
			updateLabel := locale.T("setExtUpdate")
			btn := ui.ButtonBase(c.Key("btn-agy-channel-update")).Label(updateLabel).Disabled(!available).Radius(RadiusSM).Padding(settingsPillPadX, Space4).Background(ThemeHover(c))
			if btn.Clicked() && available {
				launchProviderTerminalAction(st, "agy", "update")
			}
			btn.Children(func() { ui.Text(c, updateLabel).FontSize(uiFont(TypeBody)).TextColor(ThemeAccent(c)) })
		})
	}
	if saveErr != "" {
		ui.Text(c, saveErr).FontSize(uiFont(TypeFootnote)).TextColor(ThemeDanger(c))
	}
}

// renderAgyPrintModeConfirm 把低版本 agy 启用单次输出的封号风险确认框放在设置卡片及二级面板之上。
func renderAgyPrintModeConfirm(c *ui.Context, st *SettingsState) {
	if st == nil {
		return
	}
	st.mu.Lock()
	open := st.providerRows.agyPrintModeConfirmOpen
	st.mu.Unlock()
	RenderConfirmDialog(c, ConfirmDialog{
		Key:             "agy-printmode-confirm",
		Open:            open,
		Tone:            ConfirmDanger,
		Title:           locale.T("setExtAgyPrintModeConfirmTitle"),
		Body:            locale.T("setExtAgyPrintModeConfirmBody"),
		ConfirmLabel:    locale.T("setExtAgyPrintModeConfirmBtn"),
		CancelLabel:     locale.T("commonCancel"),
		CancelAutoFocus: true,
		OnConfirm: func() {
			st.mu.Lock()
			st.providerRows.agyPrintModeConfirmOpen = false
			st.mu.Unlock()
			saveProviderRowSetting(st, "agy", func(s *ProviderSetting) { s.AgyPrintModeConfirmed = true })
			st.invalidate()
		},
		OnCancel: func() {
			st.mu.Lock()
			st.providerRows.agyPrintModeConfirmOpen = false
			st.mu.Unlock()
			st.invalidate()
		},
	})
}
