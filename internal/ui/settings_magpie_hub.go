package mcodeui

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"mcode/internal/locale"
)

// magpieDefaultBaseURL 与 config.DefaultMagpieBaseURL 保持一致；UI 层不 import config，
// 这里保留一份字面量，改默认地址时两处要一起改。
const magpieDefaultBaseURL = "http://127.0.0.1:3425/v1"

// magpieHubState 记录网关弹窗的当前网关和保存状态，以及模型矩阵的构建缓存。
type magpieHubState struct {
	sheetGatewayID string
	sheetSaving    bool
	matrixCache    *magpieMatrixCacheEntry
}

// magpieGatewayStatusKind 决定网关状态胶囊的语义颜色。
type magpieGatewayStatusKind int

const (
	magpieGatewayStatusUnknown magpieGatewayStatusKind = iota
	magpieGatewayStatusOK
	magpieGatewayStatusDanger
)

// magpieGatewayStatus 是网关头部状态胶囊的内容：文字加语义类型。
type magpieGatewayStatus struct {
	Text string
	Kind magpieGatewayStatusKind
}

// magpieGatewayStatusOf 汇总一个网关的当前状态：未启用 / 未设置 API Key / 检测中 / 连接失败 / 已连接。
func magpieGatewayStatusOf(ep CustomEndpoint, pi []PiMagpieEndpoint) magpieGatewayStatus {
	if !ep.Enabled {
		return magpieGatewayStatus{Text: locale.T("setExtNotEnabled")}
	}
	if !ep.HasAPIKey {
		return magpieGatewayStatus{Text: locale.T("setExtNoAPIKey")}
	}
	var match *PiMagpieEndpoint
	for i := range pi {
		if pi[i].ID == ep.ID {
			match = &pi[i]
			break
		}
	}
	if match == nil {
		return magpieGatewayStatus{Text: locale.T("setExtDetecting")}
	}
	if match.Err != "" {
		return magpieGatewayStatus{Text: locale.T("setExtConnectFailedErr", "err", match.Err), Kind: magpieGatewayStatusDanger}
	}
	return magpieGatewayStatus{
		Text: locale.T("setExtConnectedModels", "count", len(match.Models)),
		Kind: magpieGatewayStatusOK,
	}
}

// renderMagpieHubStatusPill 渲染网关状态徽标。
func renderMagpieHubStatusPill(c *ui.Context, key string, status magpieGatewayStatus) {
	if strings.TrimSpace(status.Text) == "" {
		return
	}
	tone := ToneNeutral
	switch status.Kind {
	case magpieGatewayStatusOK:
		tone = ToneSuccess
	case magpieGatewayStatusDanger:
		tone = ToneDanger
	}
	Badge(c, key, status.Text, tone)
}

func magpieKeyPlaceholder(hasSavedKey bool) string {
	if hasSavedKey {
		return locale.T("setExtKeepSavedKeyPlaceholder")
	}
	return locale.T("setExtEnterGatewayAPIKeyPlaceholder")
}

// renderMagpieGatewayForm 渲染 Magpie 网关的行内编辑表单（复用自定义端点的草稿状态）。
func renderMagpieGatewayForm(c *ui.Context, st *SettingsState, id, keyDraft, webKeyDraft, personaURLDraft, personasJSONDraft string,
	editHasWebKey, editHasAPIKey, personaTestBusy, personaTestShown bool, personaTestErr string, personaTestResult PersonaSourceTestResult,
	quotaLoading bool, quotaErr string, quotaList []string, editQuotaMap map[string]bool,
	busy bool, testing, saving bool, editErr string, testErr string, testResult *CustomEndpointTestResult, modes ...string) {

	mode := "hub"
	if len(modes) > 0 {
		mode = modes[0]
	}
	st.mu.Lock()
	nameDraft := st.endpoints.editName
	baseURLDraft := st.endpoints.editBaseURL
	modelDraft := st.endpoints.editModel
	personaRulesDraft := st.endpoints.editPersonaRules
	st.mu.Unlock()
	if mode == "hub" {
		renderSettingsDivider(c, "div-hub-form")

		title := locale.T("setExtMagpieAddGatewayTitle")
		if id != "" {
			title = locale.T("setExtMagpieEditGatewayTitle")
		}
		ui.Row(c.Key("row-hub-form-title")).
			Padding(Space4, Space5, Space1, Space5).
			Children(func() {
				ui.Text(c, title).
					FontSize(uiFont(TypeProse)).
					FontWeight(600).
					TextColor(ThemePrimaryText(c))
			})

	}
	renderFields := func() {
		if mode == "hub" || mode == "gateway" {
			renderSettingRow(c, "row-magpie-gateway-name", locale.T("setExtName"), func() {
				TextField(c, TextFieldProps{
					Key:         "input-hub-name",
					Value:       &nameDraft,
					Label:       locale.T("setExtGatewayName"),
					Placeholder: "Magpie",
					Width:       settingsTextFieldWidth,
					OnChange: func(text string) {
						st.mu.Lock()
						st.endpoints.editName = text
						st.mu.Unlock()
					},
				})
			})

			renderSettingsDivider(c, "div-hub-form-1")

		}
		if mode != "persona" {
			renderSettingRow(c, "row-magpie-gateway-baseurl", locale.T("setExtBaseURL"), func() {
				textFunc(
					func(*SettingsState) (string, bool) { return baseURLDraft, false },
					func(st *SettingsState, v string) {
						st.mu.Lock()
						st.endpoints.editBaseURL = v
						st.mu.Unlock()
					},
					magpieDefaultBaseURL,
				).withWidth(settingsTextFieldWidth).render(c, st, setting{ID: "hub-baseurl", Title: locale.T("setExtGatewayBaseURL")})
			})

			renderSettingsDivider(c, "div-hub-form-2")

			if mode != "connect" {
				renderSettingRow(c, "row-magpie-gateway-model", locale.T("setExtDefaultModel"), func() {
					textFunc(
						func(*SettingsState) (string, bool) { return modelDraft, false },
						func(st *SettingsState, v string) {
							st.mu.Lock()
							st.endpoints.editModel = v
							st.mu.Unlock()
						},
						locale.T("setExtAuto"),
					).withWidth(settingsTextFieldWidth).render(c, st, setting{ID: "hub-model", Title: locale.T("setExtGatewayDefaultModel")})
				})

				renderSettingsDivider(c, "div-hub-form-3")

			}
			keyPlaceholder := magpieKeyPlaceholder(editHasAPIKey)
			renderSettingRow(c, "row-magpie-gateway-apikey", locale.T("setExtAPIKey"), func() {
				textFunc(
					func(*SettingsState) (string, bool) { return keyDraft, false },
					func(st *SettingsState, v string) {
						st.mu.Lock()
						st.endpoints.editAPIKey = v
						st.mu.Unlock()
					},
					keyPlaceholder,
				).withWidth(settingsTextFieldWidth).withSecret().render(c, st, setting{ID: "hub-apikey", Title: locale.T("setExtGatewayAPIKey")})
			})

		}
		if mode == "hub" || mode == "persona" {
			// 人设来源
			if mode == "hub" {
				renderSettingsDivider(c, "div-hub-persona")

				ui.Column(c.Key("row-hub-persona-header")).
					Padding(Space4, Space5, Space4, Space5).
					Gap(Space1).
					Children(func() {
						ui.Text(c, locale.T("setExtMagpiePersonaSourceOptional")).
							FontSize(uiFont(TypeProse)).
							FontWeight(600).
							TextColor(ThemePrimaryText(c))
					})

			}
			renderSettingRow(c, "row-magpie-persona-weburl", locale.T("setExtMagpiePersonaWebURL"), func() {
				textFunc(
					func(*SettingsState) (string, bool) { return personaURLDraft, false },
					func(st *SettingsState, v string) {
						st.mu.Lock()
						st.endpoints.editPersonaWebURL = v
						st.mu.Unlock()
					},
					locale.T("setExtMagpiePersonaWebURLPlaceholder"),
				).withWidth(settingsTextFieldWidth).render(c, st, setting{ID: "hub-persona-weburl", Title: locale.T("setExtMagpiePersonaWebURLA11y")})
			})

			if personaWebURLNeedsHTTPSWarning(personaURLDraft) {
				ui.Row(c.Key("row-hub-persona-weburl-warn")).
					Padding(0, Space5, Space4, Space5).
					Tooltip(locale.T("setExtMagpieHTTPWarningTooltip")).
					Children(func() {
						ui.Text(c, locale.T("setExtMagpieHTTPWarning")).
							FontSize(uiFont(TypeFootnote)).
							TextColor(ThemeWarning(c))
					})
			}

			renderSettingsDivider(c, "div-hub-persona-webkey")
			renderSettingRow(c, "row-magpie-persona-webkey", locale.T("setExtMagpiePersonaWebKey"), func() {
				placeholder := locale.T("setExtMagpiePersonaWebKeyPlaceholder")
				if editHasWebKey {
					placeholder = locale.T("setExtSavedLeaveBlankPlaceholder")
				}
				textFunc(
					func(*SettingsState) (string, bool) { return webKeyDraft, false },
					func(st *SettingsState, v string) {
						st.mu.Lock()
						st.endpoints.editWebKey = v
						st.mu.Unlock()
					},
					placeholder,
				).withWidth(settingsTextFieldWidth).withSecret().render(c, st, setting{ID: "hub-persona-webkey", Title: locale.T("setExtMagpiePersonaWebKeyA11y")})
			})

			renderSettingsDivider(c, "div-hub-persona-rules")
			renderStackedSettingRow(c, "row-magpie-persona-rules", locale.T("setExtMagpiePersonaRules"), func() {
				cb := ui.Checkbox(c.Key("input-hub-persona-rules"), &personaRulesDraft, locale.T("setExtMagpiePersonaRulesCheck")).Tooltip(locale.T("setExtMagpiePersonaRulesTip"))
				if cb.Changed() {
					st.mu.Lock()
					st.endpoints.editPersonaRules = personaRulesDraft
					st.mu.Unlock()
				}
			})

			renderSettingsDivider(c, "div-hub-persona-json")
			renderStackedSettingRow(c, "row-magpie-persona-json", locale.T("setExtMagpieManualPersonas"), func() {
				TextField(c, TextFieldProps{
					Key:         "area-hub-persona-json",
					Value:       &personasJSONDraft,
					Label:       locale.T("setExtMagpieManualPersonasA11y"),
					Placeholder: locale.T("setExtMagpieManualPersonasPlaceholder"),
					FillWidth:   true,
					Multiline:   true,
					MinLines:    3,
					MaxLines:    8,
					OnChange: func(text string) {
						st.mu.Lock()
						st.endpoints.editPersonasJSON = text
						st.mu.Unlock()
					},
				})
			})

			if mode == "hub" {
				renderSettingsDivider(c, "div-hub-persona-test")
				renderSettingRow(c, "row-magpie-persona-test", locale.T("setExtMagpieTestPersonas"), func() {
					testLabel := locale.T("setExtTestAndRefresh")
					if personaTestBusy {
						testLabel = locale.T("setExtTesting")
					}
					personaTestBtn := ui.ButtonBase(c.Key("btn-hub-persona-test")).
						Label(testLabel).
						Radius(RadiusSM).
						Padding(Space1, Space4).
						Background(ThemeHover(c)).
						Disabled(busy).
						Cursor(ui.CursorPointer)
					scale := motionPressScale(c, personaTestBtn, "button-press-scale", !busy && personaTestBtn.Pressed())
					personaTestBtn.Scale(scale, scale)
					if !busy && personaTestBtn.Hovered() {
						personaTestBtn.Background(ThemeOverlay(c, 0.15))
					}
					focusRing(c, personaTestBtn)
					if !busy && personaTestBtn.Clicked() {
						testMagpiePersonas(st)
					}
					personaTestBtn.Children(func() {
						ui.Text(c, testLabel).
							FontSize(uiFont(TypeFootnote)).
							TextColor(ThemeAccent(c))
					})
				})
			}

			if personaTestErr != "" {
				ui.Row(c.Key("row-hub-persona-test-err")).
					Padding(Space1, Space5).
					Children(func() {
						ui.Text(c, personaTestErr).
							FontSize(uiFont(TypeFootnote)).
							TextColor(ThemeDanger(c))
					})
			} else if personaTestShown {
				text := personaTestResult.Message
				if text == "" {
					text = locale.T("setExtMagpiePersonaTestOK")
				}
				ui.Row(c.Key("row-hub-persona-test-res")).
					Padding(Space1, Space5).
					Children(func() {
						ui.Text(c, text).
							FontSize(uiFont(TypeFootnote)).
							TextColor(ThemeSecondaryText(c))
					})
			}

		}
		if (mode == "hub" || mode == "gateway") && id != "" {
			// 菜单栏额度
			renderSettingsDivider(c, "div-hub-quota")

			renderSettingRow(c, "row-magpie-gateway-quota", locale.T("setExtMenuBarQuota"), func() {
				refreshProvidersLabel := locale.T("setExtRefreshProviders")
				refreshBtn := ui.ButtonBase(c.Key("btn-hub-quota-refresh")).
					Label(refreshProvidersLabel).
					Disabled(busy).
					Radius(RadiusSM).
					Padding(Space1, Space4).
					Background(ThemeHover(c)).
					Cursor(ui.CursorPointer)
				if !busy && refreshBtn.Hovered() {
					refreshBtn.Background(ThemeOverlay(c, 0.15))
				}
				focusRing(c, refreshBtn)
				if !busy && refreshBtn.Clicked() {
					loadMagpieQuotaProviders(st, id)
				}
				refreshBtn.Children(func() {
					ui.Text(c, refreshProvidersLabel).
						FontSize(uiFont(TypeFootnote)).
						TextColor(ThemeSecondaryText(c))
				})
			})

			if quotaLoading {
				ui.Row(c.Key("row-hub-quota-loading")).
					Padding(Space2, Space5, Space4, Space5).
					Children(func() {
						ui.Text(c, locale.T("setExtLoadingGatewayProviders")).
							FontSize(uiFont(TypeFootnote)).
							TextColor(ThemeSecondaryText(c))
					})
			} else if quotaErr != "" {
				ui.Row(c.Key("row-hub-quota-err")).
					Padding(Space2, Space5, Space4, Space5).
					Children(func() {
						ui.Text(c, locale.T("setExtLoadQuotaProvidersErr", "err", quotaErr)).
							FontSize(uiFont(TypeFootnote)).
							TextColor(ThemeDanger(c))
					})
			} else if len(quotaList) == 0 {
				ui.Row(c.Key("row-hub-quota-empty")).
					Padding(Space2, Space5, Space4, Space5).
					Children(func() {
						ui.Text(c, locale.T("setExtMagpieNoQuotaCards")).
							FontSize(uiFont(TypeFootnote)).
							TextColor(ThemeSecondaryText(c))
					})
			} else {
				ui.Column(c.Key("col-hub-quota-list")).
					Padding(Space2, Space5).
					Gap(Space2).
					Children(func() {
						for _, qID := range quotaList {
							idCapture := qID
							checked := editQuotaMap[idCapture]
							cb := ui.Checkbox(c.Key("input-hub-quota-"+idCapture), &checked, trayQuotaProviderLabel(idCapture))
							if cb.Changed() {
								st.mu.Lock()
								if st.endpoints.editQuotaProviders == nil {
									st.endpoints.editQuotaProviders = make(map[string]bool)
								}
								st.endpoints.editQuotaProviders[idCapture] = checked
								st.mu.Unlock()
							}
						}
					})
			}

		}
	}
	if mode == "persona" || mode == "gateway" {
		renderSettingsSection(c, "sec-magpie-form-"+mode, "", renderFields)
	} else {
		renderFields()
	}
	// 测试结果
	if mode != "persona" && mode != "connect" && testErr != "" {
		if mode == "hub" {
			renderSettingsDivider(c, "div-hub-form-test-err")
		}
		ui.Row(c.Key("row-hub-form-test-err")).
			Padding(Space3, Space5).
			Children(func() {
				ui.Text(c, testErr).
					FontSize(uiFont(TypeFootnote)).
					TextColor(ThemeDanger(c))
			})
	} else if mode != "persona" && mode != "connect" && testResult != nil {
		if mode == "hub" {
			renderSettingsDivider(c, "div-hub-form-test-res")
		}
		text := locale.T("setExtConnectSuccessModels", "ms", testResult.Latency.Milliseconds(), "count", len(testResult.Models))
		if !testResult.OK {
			text = testResult.Message
			if text == "" {
				text = locale.T("setExtConnectFailed")
			}
		}
		ui.Row(c.Key("row-hub-form-test-res")).
			Padding(Space3, Space5).
			Children(func() {
				ui.Text(c, text).
					FontSize(uiFont(TypeFootnote)).
					TextColor(ThemeSecondaryText(c))
			})
	}

	if editErr != "" {
		if mode == "hub" {
			renderSettingsDivider(c, "div-hub-form-edit-err")
		}
		ui.Row(c.Key("row-hub-form-edit-err")).
			Padding(Space3, Space5).
			Children(func() {
				ui.Text(c, editErr).
					FontSize(uiFont(TypeFootnote)).
					TextColor(ThemeDanger(c))
			})
	}

	if mode == "gateway" || mode == "persona" {
		return
	}
	if mode == "hub" {
		renderSettingsDivider(c, "div-hub-form-actions")
	}

	buttonsRow := ui.Row(c.Key("row-hub-form-buttons"))
	// 行内表单（未连接时的「连接」表单）没有行内边距，按钮自己留白，
	// 让左边与上面的表单项对齐、下边与卡片底边留出间距。
	if mode == "connect" || mode == "hub" {
		buttonsRow = buttonsRow.Padding(Space3, Space5)
	}
	buttonsRow.Gap(Space4).
		Children(func() {
			if mode == "hub" {
				testLabel := locale.T("setExtTestConnection")
				if testing {
					testLabel = locale.T("setExtTesting")
				}
				testBtn := ui.ButtonBase(c.Key("btn-hub-test")).
					Label(testLabel).
					Radius(RadiusSM).
					Padding(Space2, Space4).
					Background(ThemeHover(c)).
					Disabled(busy).
					Cursor(ui.CursorPointer)
				scale := motionPressScale(c, testBtn, "button-press-scale", !busy && testBtn.Pressed())
				testBtn.Scale(scale, scale)
				if !busy && testBtn.Hovered() {
					testBtn.Background(ThemeOverlay(c, 0.15))
				}
				focusRing(c, testBtn)
				if !busy && testBtn.Clicked() {
					testCustomEndpoint(st)
				}
				testBtn.Children(func() {
					ui.Text(c, testLabel).
						FontSize(uiFont(TypeBody)).
						TextColor(ThemeSecondaryText(c))
				})

			}
			saveLabel := locale.T("commonSave")
			if mode == "connect" {
				saveLabel = locale.T("setExtConnect")
			}
			if saving {
				saveLabel = locale.T("setExtSaving")
			}
			saveBtn := ui.ButtonBase(c.Key("btn-hub-save")).
				Label(saveLabel).
				Radius(RadiusSM).
				Padding(Space2, Space4).
				Background(ThemeAccent(c)).
				Disabled(busy).
				Cursor(ui.CursorPointer)
			scale := motionPressScale(c, saveBtn, "button-press-scale", !busy && saveBtn.Pressed())
			saveBtn.Scale(scale, scale)
			if !busy && saveBtn.Hovered() {
				saveBtn.Background(ThemeAccent(c).Alpha(0.85))
			}
			focusRing(c, saveBtn)
			if !busy && saveBtn.Clicked() {
				saveCustomEndpoint(st)
			}
			saveBtn.Children(func() {
				ui.Text(c, saveLabel).
					FontSize(uiFont(TypeBody)).
					TextColor(ThemeOnAccent(c))
			})

			if mode != "connect" {
				cancelLabel := locale.T("commonCancel")
				cancelBtn := ui.ButtonBase(c.Key("btn-hub-cancel")).
					Label(cancelLabel).
					Radius(RadiusSM).
					Padding(Space2, Space4).
					Background(ThemeHover(c)).
					Disabled(busy).
					Cursor(ui.CursorPointer)
				scale := motionPressScale(c, cancelBtn, "button-press-scale", !busy && cancelBtn.Pressed())
				cancelBtn.Scale(scale, scale)
				if !busy && cancelBtn.Hovered() {
					cancelBtn.Background(ThemeOverlay(c, 0.15))
				}
				focusRing(c, cancelBtn)
				if !busy && cancelBtn.Clicked() {
					st.mu.Lock()
					closeCustomEndpointForm(st)
					st.mu.Unlock()
					st.invalidate()
				}
				cancelBtn.Children(func() {
					ui.Text(c, cancelLabel).
						FontSize(uiFont(TypeBody)).
						TextColor(ThemeSecondaryText(c))
				})
			}
		})
}

func renderMagpieSheetFooter(c *ui.Context, st *SettingsState, testKey, testLabel string, busy, saving bool, onTest, onSave func()) {
	testBtn := ui.ButtonBase(c.Key(testKey)).
		Label(testLabel).
		Radius(RadiusSM).
		Padding(Space2, Space4).
		Background(ThemeHover(c)).
		Disabled(busy).
		Cursor(ui.CursorPointer)
	{
		scale := motionPressScale(c, testBtn, "button-press-scale", !busy && testBtn.Pressed())
		testBtn.Scale(scale, scale)
	}
	if !busy && testBtn.Hovered() {
		testBtn.Background(ThemeOverlay(c, 0.15))
	}
	focusRing(c, testBtn)
	if !busy && testBtn.Clicked() && onTest != nil {
		onTest()
	}
	testBtn.Children(func() {
		ui.Text(c, testLabel).
			FontSize(uiFont(TypeBody)).
			TextColor(ThemeSecondaryText(c))
	})

	ui.Spacer(c)

	cancelLabel := locale.T("commonCancel")
	cancelBtn := ui.ButtonBase(c.Key("btn-hub-cancel")).
		Label(cancelLabel).
		Radius(RadiusSM).
		Padding(Space2, Space4).
		Background(ThemeHover(c)).
		Disabled(busy).
		Cursor(ui.CursorPointer)
	{
		scale := motionPressScale(c, cancelBtn, "button-press-scale", !busy && cancelBtn.Pressed())
		cancelBtn.Scale(scale, scale)
	}
	if !busy && cancelBtn.Hovered() {
		cancelBtn.Background(ThemeOverlay(c, 0.15))
	}
	focusRing(c, cancelBtn)
	if !busy && cancelBtn.Clicked() {
		st.mu.Lock()
		closeCustomEndpointForm(st)
		st.mu.Unlock()
		closeSettingsSheet(st)
		st.invalidate()
	}
	cancelBtn.Children(func() {
		ui.Text(c, cancelLabel).
			FontSize(uiFont(TypeBody)).
			TextColor(ThemeSecondaryText(c))
	})

	saveLabel := locale.T("commonSave")
	if saving {
		saveLabel = locale.T("setExtSaving")
	}
	saveBtn := ui.ButtonBase(c.Key("btn-hub-save")).
		Label(saveLabel).
		Radius(RadiusSM).
		Padding(Space2, Space4).
		Background(ThemeAccent(c)).
		Disabled(busy).
		Cursor(ui.CursorPointer)
	{
		scale := motionPressScale(c, saveBtn, "button-press-scale", !busy && saveBtn.Pressed())
		saveBtn.Scale(scale, scale)
	}
	if !busy && saveBtn.Hovered() {
		saveBtn.Background(ThemeAccent(c).Alpha(0.85))
	}
	focusRing(c, saveBtn)
	if !busy && saveBtn.Clicked() && onSave != nil {
		onSave()
	}
	saveBtn.Children(func() {
		ui.Text(c, saveLabel).
			FontSize(uiFont(TypeBody)).
			TextColor(ThemeOnAccent(c))
	})
}

func renderMagpieGatewaySheetFooter(c *ui.Context, st *SettingsState) {
	st.mu.Lock()
	e := st.endpoints
	busy := e.saving || e.testing || e.personaTestBusy || e.toggling || e.deletingID != ""
	testing := e.testing
	saving := e.saving
	st.mu.Unlock()

	testLabel := locale.T("setExtTestConnection")
	if testing {
		testLabel = locale.T("setExtTesting")
	}
	renderMagpieSheetFooter(c, st, "btn-hub-test", testLabel, busy, saving, func() {
		testCustomEndpoint(st)
	}, func() {
		st.mu.Lock()
		st.magpieHub.sheetSaving = true
		st.mu.Unlock()
		saveCustomEndpoint(st)
	})
}

func renderMagpiePersonasSheetFooter(c *ui.Context, st *SettingsState) {
	st.mu.Lock()
	e := st.endpoints
	busy := e.saving || e.testing || e.personaTestBusy || e.toggling || e.deletingID != ""
	personaTestBusy := e.personaTestBusy
	saving := e.saving
	st.mu.Unlock()

	testLabel := locale.T("setExtMagpieTestPersonas")
	if personaTestBusy {
		testLabel = locale.T("setExtTesting")
	}
	renderMagpieSheetFooter(c, st, "btn-hub-persona-test", testLabel, busy, saving, func() {
		testMagpiePersonas(st)
	}, func() {
		saveCustomEndpoint(st)
	})
}
