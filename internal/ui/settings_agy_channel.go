package mcodeui

import (
	"github.com/egoist/mygo/ui"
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
	renderSettingRow(c, "row-agy-channel", "连接方式", func() {
		if acpSupported {
			ui.Text(c, "ACP").FontSize(uiFont(TypeBody)).TextColor(ThemeSecondaryText(c))
			return
		}
		if setting.AgyPrintModeConfirmed {
			ui.Row(c.Key("agy-channel-confirmed")).
				AlignItems(ui.Center).
				Gap(Space3).
				Children(func() {
					ui.Text(c, "单次输出").FontSize(uiFont(TypeBody)).TextColor(ThemeSecondaryText(c))
					Button(c, ButtonOpts{
						Key:      "btn-agy-printmode-revoke",
						Text:     "撤销",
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
			Text:     "使用单次输出",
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
		renderSettingRow(c, "row-agy-channel-update", "需要 1.5.8 以上", func() {
			_, available := providerTerminalCommand(st, "agy", "update")
			btn := ui.ButtonBase(c.Key("btn-agy-channel-update")).Label("更新").Disabled(!available).Radius(RadiusSM).Padding(settingsPillPadX, Space4).Background(ThemeHover(c))
			if btn.Clicked() && available {
				launchProviderTerminalAction(st, "agy", "update")
			}
			btn.Children(func() { ui.Text(c, "更新").FontSize(uiFont(TypeBody)).TextColor(ThemeAccent(c)) })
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
		Title:           "使用单次输出？",
		Body:            "当前 agy 版本不支持 ACP。单次输出方式可能不符合 Google 的使用规则，账号有被封禁的风险。建议先更新 agy 到 1.5.8 以上。",
		ConfirmLabel:    "我了解风险，继续使用",
		CancelLabel:     "取消",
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
