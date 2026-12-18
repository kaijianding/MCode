package mcodeui

import "github.com/egoist/mygo/ui"

// providerSheetShape 是供应商面板的结构键：模型节与 Magpie 路由行是否出现。
type providerSheetShape struct{ models, route bool }

// providerSheetHasModels 与 providerSheetCatalog 的 found 同义（供应商在模型库里：已启用，
// 且有模型或可用），但只读 chat.providers 与启用状态，没有 modelsPageLibrary 的副作用。
func providerSheetHasModels(st *SettingsState, id string) bool {
	st.mu.Lock()
	chat := st.chat
	var settings []ProviderSetting
	if st.modelsPage != nil {
		settings = st.modelsPage.providerSettings
	}
	enabled := providerEnabledMap(st.cfg, st.providerRows.settings, settings)
	st.mu.Unlock()
	if chat == nil || providerDisabled(enabled, id) {
		return false
	}
	chat.mu.Lock()
	defer chat.mu.Unlock()
	for _, p := range chat.providers {
		if p.ID == id {
			return len(p.Models) > 0 || p.Available
		}
	}
	return false
}

func init() {
	settingsTreeSheetDefs = append(settingsTreeSheetDefs,
		settingsSheet{
			ID:             "provider",
			Width:          720,
			MinWidth:       settingsProviderSheetMinWidth,
			Title:          "供应商",
			TitleKey:       "setCoreSheetProvider",
			BodyOwnsScroll: true,
			FitContent:     true,
			FooterVisible: func(st *SettingsState) bool {
				kind, id := currentProviderSheet(st)
				return id != "" && (kind == "preset" || kind == "custom")
			},
			Header: renderProviderSheetHero,
			Body: func(st *SettingsState) {
				kind, id := currentProviderSheet(st)
				// 面板只在结构变化时重建：模型节出现/消失，或 Magpie 路由行出现/消失。
				// 目录内容、刷新中/结束都由模型行自己订阅，重建整个面板会拆掉滚动区、把滚动位置拉回顶部。
				// 键里不调 modelsPageLibrary：它有 bindUI、applyOperations 与后台加载的副作用。
				ui.DynamicOn(func() providerSheetShape {
					st.domainSignal(settingsDomainProviders).Get()
					return providerSheetShape{
						models: kind == "cli" && providerSheetHasModels(st, id),
						route:  kind == "cli" && providerSheetMagpieRouteAvailable(st, id),
					}
				}, func(providerSheetShape) { renderProviderSheetBody(st) })
			},
			Footer: func(st *SettingsState) {
				kind, id := currentProviderSheet(st)
				if id == "" || (kind != "preset" && kind != "custom") {
					return
				}
				renderAPIProviderSheetFooter(st, kind, id)
			},
		},
		settingsSheet{
			ID:       "provider-add",
			Width:    720,
			Title:    "添加供应商",
			TitleKey: "setCoreSheetProviderAdd",
			Body: func(st *SettingsState) {
				renderProviderAddSheetBody(st, func() []providerListEntry {
					return cliProviderListEntries(st, modelsPageLibrary(st))
				})
			},
			FooterVisible: func(st *SettingsState) bool {
				st.domainSignal(settingsDomainProviders).Get()
				st.mu.Lock()
				kind := st.presets.addType
				st.mu.Unlock()
				return kind == 1 || kind == 2
			},
			Footer: renderProviderAddSheetFooter,
		},
	)
	// 供应商面板用 Body 分发内容，Sections 只为搜索与跳转登记 agy 那几行的 ID。
	registerAgyProviderSheetSections()
}
