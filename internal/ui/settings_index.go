package mcodeui

import (
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"mcode/internal/locale"
)

// themeColorRowPrefix 是主题颜色行索引条目与行 key 的前缀：行 key 为 row-theme-color-<key>。
const themeColorRowPrefix = "row-theme-color-"

// settingsItem 是设置面板里可被逐项搜索命中的一条设置项。
//
// ID 就是页面树行渲染器（renderSettingRow）用的控件 key，由 renderSettingsTreeSetting 传下去；
// Page 是新版设置页的 id（与 settingsPages() 一致）；Block 表示区块级条目（列表区而非单行控件），
// Dynamic 表示按数据循环生成的模板行，此时 ID 只登记固定前缀。
type settingsItem struct {
	ID         string
	Page       string
	Sheet      string
	Section    string
	SectionKey string
	Title      string
	TitleKey   string
	Aliases    []string
	AliasKeys  []string
	// NmemOnly 表示只在 Nowledge Mem 后端渲染的行：本地记忆后端下这类行不渲染，
	// 逐项搜索也必须过滤掉，否则点进去会落到一个不存在的行。
	NmemOnly bool
	Block    bool
	Dynamic  bool
}

// settingsItemHit 是一条匹配结果；rank 越小越靠前（标题前缀 0、标题包含 1、别名 2）。
type settingsItemHit struct {
	Item settingsItem
	rank int
}

// bilingualLowerCache 按文案键缓存 zh-Hans 和 en 的小写文本，随键不可变，避免搜索时重复格式化。
var bilingualLowerCache sync.Map // string -> [2]string

func bilingualLower(key string) (zh, en string) {
	if key == "" {
		return "", ""
	}
	if v, ok := bilingualLowerCache.Load(key); ok {
		pair := v.([2]string)
		return pair[0], pair[1]
	}
	pair := [2]string{
		strings.ToLower(locale.In("zh-Hans").T(key)),
		strings.ToLower(locale.In("en").T(key)),
	}
	bilingualLowerCache.Store(key, pair)
	return pair[0], pair[1]
}

// settingsItems 是设置项索引表，由两部分组成：手写表里尚未迁入页面树的条目，
// 以及页面树派生的条目。已迁入页面树的条目必须从 settingsLegacyItems 删除，
// settings_index_test.go 会对重复登记报错。
func settingsItems() []settingsItem {
	legacy := settingsLegacyItems()
	tree := settingsTreeItems()

	inTree := make(map[string]bool, len(tree))
	for _, item := range tree {
		inTree[item.ID] = true
	}

	items := make([]settingsItem, 0, len(legacy)+len(tree))
	for _, item := range legacy {
		if inTree[item.ID] {
			continue
		}
		items = append(items, item)
	}
	for _, item := range tree {
		items = append(items, settingsTreeItemToItem(item))
	}
	return items
}

// settingsLegacyItemDefs 是尚未迁入页面树的手写索引声明（只存文案键与英文标识，显示时按当前语言取文案）。
var settingsLegacyItemDefs = []settingsItem{
	{ID: "row-theme-name", Page: "appearance", Sheet: "themes", TitleKey: "setCoreThemeRowName", AliasKeys: []string{"setCoreAliasTheme"}},
	{ID: "row-theme-color-canvas", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecBackground", TitleKey: "setCoreThemeColorCanvas", Aliases: []string{"canvas"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme"}},
	{ID: "row-theme-color-main", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecBackground", TitleKey: "setCoreThemeColorMain", Aliases: []string{"main"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme"}},
	{ID: "row-theme-color-card", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecBackground", TitleKey: "setCoreThemeColorCard", Aliases: []string{"card"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme"}},
	{ID: "row-theme-color-raised", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecBackground", TitleKey: "setCoreThemeColorRaised", Aliases: []string{"raised"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme"}},
	{ID: "row-theme-color-popover", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecBackground", TitleKey: "setCoreThemeColorPopover", Aliases: []string{"popover"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme"}},
	{ID: "row-theme-color-text", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecText", TitleKey: "setCoreThemeColorText", Aliases: []string{"text"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme"}},
	{ID: "row-theme-color-text_secondary", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecText", TitleKey: "setCoreThemeColorTextSecondary", Aliases: []string{"text_secondary"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme"}},
	{ID: "row-theme-color-text_tertiary", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecText", TitleKey: "setCoreThemeColorTextTertiary", Aliases: []string{"text_tertiary"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme"}},
	{ID: "row-theme-color-code_text", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecText", TitleKey: "setCoreThemeColorCodeText", Aliases: []string{"code_text"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme", "setCoreAliasInlineCode"}},
	{ID: "row-theme-color-code_heading", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecText", TitleKey: "setCoreThemeColorCodeHeading", Aliases: []string{"code_heading", "Markdown"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme"}},
	{ID: "row-theme-color-code_muted", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecText", TitleKey: "setCoreThemeColorCodeMuted", Aliases: []string{"code_muted", "Markdown"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme", "setCoreAliasList", "setCoreAliasQuote"}},
	{ID: "row-theme-color-code_link", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecText", TitleKey: "setCoreThemeColorCodeLink", Aliases: []string{"code_link", "Markdown"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme"}},
	{ID: "row-theme-color-code_strong", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecText", TitleKey: "setCoreThemeColorCodeStrong", Aliases: []string{"code_strong", "Markdown"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme"}},
	{ID: "row-theme-color-quote_text", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecText", TitleKey: "setCoreThemeColorQuoteText", Aliases: []string{"quote_text"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme", "setCoreAliasQuote"}},
	{ID: "row-theme-color-code_background", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecBackground", TitleKey: "setCoreThemeColorCodeBackground", Aliases: []string{"code_background"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme", "setCoreAliasInlineCode"}},
	{ID: "row-theme-color-table_header", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecBackground", TitleKey: "setCoreThemeColorTableHeader", Aliases: []string{"table_header"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme", "setCoreAliasTable"}},
	{ID: "row-theme-color-composer_background", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecBackground", TitleKey: "setCoreThemeColorComposerBackground", Aliases: []string{"composer_background"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme", "setCoreAliasInputBox", "setCoreAliasDialog"}},
	{ID: "row-theme-color-user_message_background", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecBackground", TitleKey: "setCoreThemeColorUserMessageBg", Aliases: []string{"user_message_background"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme", "setCoreAliasBubble"}},
	{ID: "row-theme-color-quote_bar", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecBackground", TitleKey: "setCoreThemeColorQuoteBar", Aliases: []string{"quote_bar"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme", "setCoreAliasQuote"}},
	{ID: "row-theme-color-accent", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecAccent", TitleKey: "setCoreThemeColorAccent", Aliases: []string{"accent"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme"}},
	{ID: "row-theme-accent-system", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecAccent", TitleKey: "commonSystem", AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme"}},
	{ID: "row-theme-color-danger", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecStatus", TitleKey: "setCoreThemeColorDanger", Aliases: []string{"danger"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme"}},
	{ID: "row-theme-color-warning", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecStatus", TitleKey: "setCoreThemeColorWarning", Aliases: []string{"warning"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme"}},
	{ID: "row-theme-color-success", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecStatus", TitleKey: "setCoreThemeColorSuccess", Aliases: []string{"success"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme"}},
	{ID: "row-theme-color-caution", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecStatus", TitleKey: "setCoreThemeColorCaution", Aliases: []string{"caution"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme"}},
	{ID: "row-theme-color-plan", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecStatus", TitleKey: "setCoreThemeColorPlan", Aliases: []string{"plan"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme"}},
	{ID: "row-theme-color-border", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecLines", TitleKey: "setCoreThemeColorBorder", Aliases: []string{"border"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme"}},
	{ID: "row-theme-color-divider", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecLines", TitleKey: "setCoreThemeColorDivider", Aliases: []string{"divider"}, AliasKeys: []string{"setCoreAliasColor", "setCoreAliasTheme"}},
	{ID: "row-theme-font-sidebar", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecFontSize", TitleKey: "setCoreThemeFontSidebar", Aliases: []string{"sidebar"}, AliasKeys: []string{"setCoreThemeSecFontSize", "setCoreAliasTheme", "setCoreSecAppearanceFonts", "setCoreAliasScale"}},
	{ID: "row-theme-font-conversation", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecFontSize", TitleKey: "setCoreThemeFontConversation", Aliases: []string{"conversation"}, AliasKeys: []string{"setCoreThemeSecFontSize", "setCoreAliasTheme", "setCoreSecAppearanceFonts", "setCoreAliasScale"}},
	{ID: "row-theme-font-interface", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecFontSize", TitleKey: "setCoreThemeFontInterface", Aliases: []string{"interface"}, AliasKeys: []string{"setCoreThemeSecFontSize", "setCoreAliasTheme", "setCoreSecAppearanceFonts", "setCoreAliasScale"}},
	{ID: "row-theme-font-code", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecFontSize", TitleKey: "setCoreThemeFontCode", Aliases: []string{"code"}, AliasKeys: []string{"setCoreThemeSecFontSize", "setCoreAliasTheme", "setCoreSecAppearanceFonts", "setCoreAliasScale"}},
	{ID: "row-theme-font-terminal", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecFontSize", TitleKey: "setCoreThemeFontTerminal", Aliases: []string{"terminal"}, AliasKeys: []string{"setCoreThemeSecFontSize", "setCoreAliasTheme", "setCoreSecAppearanceFonts", "setCoreAliasScale"}},
	{ID: "row-theme-font-editor", Page: "appearance", Sheet: "themes", SectionKey: "setCoreThemeSecFontSize", TitleKey: "setCoreThemeFontEditor", Aliases: []string{"editor"}, AliasKeys: []string{"setCoreThemeSecFontSize", "setCoreAliasTheme", "setCoreSecAppearanceFonts", "setCoreAliasScale"}},
	// ---- 工作台：打开方式（按应用循环的模板行） ----
	{ID: "row-openin-", Page: "workbench", Sheet: "open-in", SectionKey: "setCoreSheetOpenIn", TitleKey: "setCoreSheetOpenIn", AliasKeys: []string{"setCoreAliasApp", "setCoreAliasExternalEditor"}, Dynamic: true},
	// ---- 工作台：快捷回复（列表区） ----
	{ID: "block-quick-replies", Page: "conversation", Sheet: "quick-replies", SectionKey: "setCoreSheetQuickReplies", TitleKey: "setCoreSheetQuickReplies", AliasKeys: []string{"setCoreSheetQuickReplies", "setCoreAliasTemplate", "setCoreAliasInputBox"}, Block: true},

	// ---- 编排：子代理完成时（其余编排行已迁入页面树） ----
	{ID: "row-swarm-review-bees", Page: "swarm", SectionKey: "setCoreIdxSecSwarmDone", TitleKey: "setCoreIdxRowSwarmReviewBees", AliasKeys: []string{"setCoreAliasReview", "setCoreAliasAIReview", "setCoreAliasMerge", "setCoreAliasChanges"}},
	{ID: "row-swarm-review-model", Page: "swarm", SectionKey: "setCoreIdxSecSwarmDone", TitleKey: "setCoreIdxRowSwarmReviewModel", AliasKeys: []string{"setCoreIdxRowSwarmReviewModel", "setCoreIdxSecModel", "setCoreAliasAuto"}},
	// ---- 编排：存储 ----
	// ---- 编排：档位（列表区） ----

	// ---- Magpie：网关面板 ----
	{ID: "sheet-magpie-gateway", Page: "magpie", Sheet: "magpie-gateway", TitleKey: "setCoreSheetMagpieGateway", Aliases: []string{"magpie"}, AliasKeys: []string{"setCoreIdxSecMagpieGateway"}, Block: true},
	{ID: "row-magpie-gateway-enabled", Page: "magpie", Sheet: "magpie-gateway", SectionKey: "setCoreIdxSecMagpieGateway", TitleKey: "setCoreIdxRowEnable", Aliases: []string{"magpie"}, AliasKeys: []string{"setCoreIdxSecMagpieGateway"}},
	{ID: "row-magpie-gateway-operations", Page: "magpie", Sheet: "magpie-gateway", SectionKey: "setCoreIdxSecMagpieGateway", TitleKey: "setCoreIdxRowManage", Aliases: []string{"magpie"}, AliasKeys: []string{"setCoreAliasOperations", "setCoreIdxSecMagpieGateway"}},
	{ID: "row-magpie-gateway-name", Page: "magpie", Sheet: "magpie-gateway", SectionKey: "setCoreIdxSecMagpieGateway", TitleKey: "setCoreThemeRowName", Aliases: []string{"magpie"}, AliasKeys: []string{"setCoreIdxSecMagpieGateway"}},
	{ID: "row-magpie-gateway-baseurl", Page: "magpie", Sheet: "magpie-gateway", SectionKey: "setCoreIdxSecMagpieGateway", TitleKey: "setCoreIdxRowBaseURL", Aliases: []string{"magpie"}, AliasKeys: []string{"setCoreIdxSecMagpieGateway", "setCoreAliasAddress"}},
	{ID: "row-magpie-gateway-model", Page: "magpie", Sheet: "magpie-gateway", SectionKey: "setCoreIdxSecMagpieGateway", TitleKey: "setCoreIdxRowDefaultModel", Aliases: []string{"magpie"}, AliasKeys: []string{"setCoreIdxSecMagpieGateway", "setCoreIdxSecModel"}},
	{ID: "row-magpie-gateway-apikey", Page: "magpie", Sheet: "magpie-gateway", SectionKey: "setCoreIdxSecMagpieGateway", TitleKey: "setCoreIdxRowAPIKey", Aliases: []string{"magpie"}, AliasKeys: []string{"setCoreIdxSecMagpieGateway", "setCoreAliasKey"}},
	{ID: "row-magpie-gateway-quota", Page: "magpie", Sheet: "magpie-gateway", SectionKey: "setCoreIdxSecMagpieGateway", TitleKey: "setCoreIdxRowTrayQuota", Aliases: []string{"magpie"}, AliasKeys: []string{"setCoreIdxSecMagpieGateway", "setCoreAliasQuota"}},
	// ---- Magpie：人设面板 ----
	{ID: "row-magpie-persona-weburl", Page: "magpie", Sheet: "magpie-personas", SectionKey: "setCoreSheetMagpiePersonas", TitleKey: "setCoreIdxRowPersonaWebURL", Aliases: []string{"magpie"}, AliasKeys: []string{"setCoreSheetMagpiePersonas", "setCoreAliasAddress"}},
	{ID: "row-magpie-persona-webkey", Page: "magpie", Sheet: "magpie-personas", SectionKey: "setCoreSheetMagpiePersonas", TitleKey: "setCoreIdxRowPersonaWebKey", Aliases: []string{"magpie"}, AliasKeys: []string{"setCoreSheetMagpiePersonas", "setCoreAliasKey"}},
	{ID: "row-magpie-persona-json", Page: "magpie", Sheet: "magpie-personas", SectionKey: "setCoreSheetMagpiePersonas", TitleKey: "setCoreIdxRowPersonaJSON", Aliases: []string{"magpie", "json"}, AliasKeys: []string{"setCoreSheetMagpiePersonas"}},
	{ID: "row-magpie-persona-rules", Page: "magpie", Sheet: "magpie-personas", SectionKey: "setCoreSheetMagpiePersonas", TitleKey: "setCoreIdxRowPersonaRules", Aliases: []string{"magpie"}, AliasKeys: []string{"setCoreSheetMagpiePersonas", "setCoreAliasRules"}},
	{ID: "row-magpie-persona-test", Page: "magpie", Sheet: "magpie-personas", SectionKey: "setCoreSheetMagpiePersonas", TitleKey: "setCoreIdxRowPersonaTest", Aliases: []string{"magpie"}, AliasKeys: []string{"setCoreSheetMagpiePersonas", "setCoreAliasTest"}},

	// ---- 模型与供应商：供应商面板 ----
	{ID: "row-provider-balance", Page: "models", Sheet: "provider", SectionKey: "setCoreSheetProvider", TitleKey: "setCoreIdxRowBalance", AliasKeys: []string{"setCoreSheetProvider", "setCoreAliasQuota"}},
	{ID: "row-provider-tray-quota", Page: "models", Sheet: "provider", SectionKey: "setCoreSheetProvider", TitleKey: "setCoreIdxRowTrayQuota", Aliases: []string{"quota"}, AliasKeys: []string{"setCoreSheetProvider", "setCoreAliasQuota", "setCoreAliasMenubar", "setCoreAliasTray"}},
	{ID: "row-provider-bin", Page: "models", Sheet: "provider", SectionKey: "setCoreSheetProvider", TitleKey: "setCoreIdxRowBinPath", AliasKeys: []string{"setCoreSheetProvider", "setCoreAliasPath"}},
	{ID: "row-agy-channel", Page: "models", Sheet: "provider", SectionKey: "setCoreSheetProvider", TitleKey: "setCoreIdxRowAgyChannel", Aliases: []string{"agy", "ACP", "PrintMode"}, AliasKeys: []string{"setCoreAliasChannel"}},
	{ID: "row-agy-channel-update", Page: "models", Sheet: "provider", SectionKey: "setCoreSheetProvider", TitleKey: "setCoreIdxRowAgyChannelUpdate", Aliases: []string{"agy"}, AliasKeys: []string{"setCoreAliasUpdate"}},
	{ID: "row-provider-pi-cache", Page: "models", Sheet: "provider", SectionKey: "setCoreSheetProvider", TitleKey: "setCoreIdxRowPiCache", Aliases: []string{"pi", "PI_CACHE_RETENTION"}, AliasKeys: []string{"setCoreAliasCache"}},
	{ID: "row-provider-pi-vision", Page: "models", Sheet: "provider", SectionKey: "setCoreSheetProvider", TitleKey: "setCoreIdxRowPiVision", Aliases: []string{"pi"}, AliasKeys: []string{"setCoreAliasImage"}},
	{ID: "row-provider-version", Page: "models", Sheet: "provider", SectionKey: "setCoreSheetProvider", TitleKey: "setCoreIdxRowVersionInfo", AliasKeys: []string{"setCoreSheetProvider", "setCoreAliasVersion"}},
	{ID: "row-provider-auth", Page: "models", Sheet: "provider", SectionKey: "setCoreSheetProvider", TitleKey: "setCoreIdxRowAuthMethod", AliasKeys: []string{"setCoreSheetProvider", "setCoreAliasLogin"}},
	{ID: "row-provider-magpie", Page: "models", Sheet: "provider", SectionKey: "setCoreIdxSecModel", TitleKey: "setCoreIdxRowMagpieIntegration", Aliases: []string{"Magpie"}, AliasKeys: []string{"setCoreSheetProvider", "setCoreAliasRouting"}},
	{ID: "row-provider-balance-breakdown", Page: "models", Sheet: "provider", SectionKey: "setCoreSheetProvider", TitleKey: "setCoreIdxRowBalanceBreakdown", AliasKeys: []string{"setCoreAliasDetails", "setCoreSheetProvider", "setCoreIdxRowBalance", "setCoreAliasQuota"}},
	{ID: "provider-model-", Page: "models", Sheet: "provider", SectionKey: "setCoreSheetProvider", TitleKey: "setCoreIdxRowProviderModel", AliasKeys: []string{"setCoreSheetProvider", "setCoreIdxSecModel"}, Dynamic: true},
	{ID: "provider-models-empty", Page: "models", Sheet: "provider", SectionKey: "setCoreIdxSecModel", TitleKey: "setCoreIdxRowNoModels"},
	// ---- 模型与供应商：添加供应商面板 ----
	{ID: "row-provider-add-type", Page: "models", Sheet: "provider-add", SectionKey: "setCoreSheetProviderAdd", TitleKey: "setCoreIdxRowType", AliasKeys: []string{"setCoreSheetProvider", "setCoreIdxRowType"}},
	{ID: "row-provider-add-apikey", Page: "models", Sheet: "provider-add", SectionKey: "setCoreSheetProviderAdd", TitleKey: "setCoreIdxRowAPIKey", AliasKeys: []string{"setCoreSheetProvider", "setCoreAliasKey"}},
	{ID: "row-provider-add-name", Page: "models", Sheet: "provider-add", SectionKey: "setCoreSheetProviderAdd", TitleKey: "setCoreThemeRowName", AliasKeys: []string{"setCoreSheetProvider", "setCoreThemeRowName"}},
	{ID: "row-provider-add-baseurl", Page: "models", Sheet: "provider-add", SectionKey: "setCoreSheetProviderAdd", TitleKey: "setCoreIdxRowBaseURL", AliasKeys: []string{"setCoreSheetProvider", "setCoreAliasAddress"}},
	{ID: "row-provider-add-model", Page: "models", Sheet: "provider-add", SectionKey: "setCoreSheetProviderAdd", TitleKey: "setCoreIdxRowDefaultModel", AliasKeys: []string{"setCoreSheetProvider", "setCoreIdxSecModel"}},
	{ID: "row-provider-add-cli-", Page: "models", Sheet: "provider-add", SectionKey: "setCoreSheetProviderAdd", TitleKey: "setCoreIdxRowCLIProvider", Aliases: []string{"cli"}, AliasKeys: []string{"setCoreSheetProvider"}, Dynamic: true},
	{ID: "row-provider-add-preset-select", Page: "models", Sheet: "provider-add", SectionKey: "setCoreSheetProviderAdd", TitleKey: "setCoreIdxRowPreset", AliasKeys: []string{"setCoreSheetProvider", "setCoreIdxRowPreset", "setCoreAliasCustomEndpoint", "setCoreAliasCustom", "setCoreAliasEndpoint"}},

	// ---- 模型与供应商：供应商账号（按供应商循环的模板行） ----
	{ID: "row-provider-copilot-account", Page: "models", SectionKey: "setCoreIdxSecProviderAccount", TitleKey: "setCoreIdxRowCopilotLogin", AliasKeys: []string{"setCoreSheetProvider", "setCoreAliasLogin"}},
	{ID: "row-provider-copilot-login", Page: "models", SectionKey: "setCoreIdxSecProviderAccount", TitleKey: "setCoreIdxRowCopilotLogin", AliasKeys: []string{"setCoreSheetProvider", "setCoreAliasLogin"}},
	// ---- 模型与供应商：供应商账号（其他登录方式） ----
	{ID: "row-claude-bin", Page: "models", Sheet: "provider", SectionKey: "setCoreIdxSecCLI", TitleKey: "setCoreIdxRowClaudeBin", AliasKeys: []string{"setCoreIdxRowBinPath", "setCoreSheetProvider"}},
	{ID: "row-codex-bin", Page: "models", Sheet: "provider", SectionKey: "setCoreIdxSecCLI", TitleKey: "setCoreIdxRowCodexBin", AliasKeys: []string{"setCoreIdxRowBinPath", "setCoreSheetProvider"}},
	// ---- 模型与供应商：自定义 Endpoints / 本地网关 ----
	{ID: "row-ep-form-name", Page: "models", Sheet: "provider-add", SectionKey: "setCoreIdxSecCustomEndpoint", TitleKey: "setCoreThemeRowName", Aliases: []string{"endpoint"}, AliasKeys: []string{"setCoreIdxSecMagpieGateway", "setCoreAliasName"}},
	{ID: "row-ep-form-baseurl", Page: "models", Sheet: "provider-add", SectionKey: "setCoreIdxSecCustomEndpoint", TitleKey: "setCoreIdxRowBaseURL", Aliases: []string{"endpoint", "host"}, AliasKeys: []string{"setCoreIdxSecMagpieGateway"}},
	{ID: "row-ep-form-model", Page: "models", Sheet: "provider-add", SectionKey: "setCoreIdxSecCustomEndpoint", TitleKey: "setCoreIdxRowDefaultModel", Aliases: []string{"model"}, AliasKeys: []string{"setCoreIdxSecMagpieGateway", "setCoreAliasPassthrough"}},
	{ID: "row-ep-form-apikey", Page: "models", Sheet: "provider-add", SectionKey: "setCoreIdxSecCustomEndpoint", TitleKey: "setCoreIdxRowAPIKey", AliasKeys: []string{"setCoreIdxSecMagpieGateway", "setCoreAliasKey"}},
	// ---- 模型与供应商：API 供应商 ----
	{ID: "row-preset-form-baseurl", Page: "models", Sheet: "provider", SectionKey: "setCoreIdxSecAPIProvider", TitleKey: "setCoreIdxRowBaseURL", AliasKeys: []string{"setCoreSheetProvider", "setCoreAliasDefaults"}},
	{ID: "row-preset-form-model", Page: "models", Sheet: "provider", SectionKey: "setCoreIdxSecAPIProvider", TitleKey: "setCoreIdxRowDefaultModel", AliasKeys: []string{"setCoreSheetProvider", "setCoreAliasDefaults"}},
	{ID: "row-preset-form-apikey", Page: "models", Sheet: "provider", SectionKey: "setCoreIdxSecAPIProvider", TitleKey: "setCoreIdxRowAPIKey", Aliases: []string{"key"}, AliasKeys: []string{"setCoreSheetProvider", "setCoreAliasKey"}},

	// ---- 快捷键：各功能快捷键（按功能循环的模板行） ----
	{ID: "row-shortcut-", Page: "general", Sheet: "shortcuts", SectionKey: "setCoreIdxSecShortcutsByFeature", TitleKey: "setCoreIdxRowShortcutFeature", AliasKeys: []string{"setCoreSheetShortcuts", "setCoreAliasHotkey", "setCoreAliasKeybind"}, Dynamic: true},

	// ---- 归档：自动休眠 ----
	// ---- 归档：已归档会话（按会话循环的模板行） ----
	{ID: "row-archive-", Page: "conversation", Sheet: "archive", SectionKey: "setCoreSheetArchive", TitleKey: "setCoreSheetArchive", AliasKeys: []string{"setCoreAliasArchive"}, Dynamic: true},
	// ---- 归档：Worktree 清理（列表区） ----
	{ID: "block-archive-worktrees", Page: "sourceControl", Sheet: "worktree", SectionKey: "setCoreIdxSecWorktree", TitleKey: "setCoreSheetWorktree", Aliases: []string{"worktree"}, AliasKeys: []string{"setCoreAliasWorktreeCleanup", "setCoreAliasWorktree", "setCoreAliasCleanup", "setCoreAliasBranch"}, Block: true},

	// ---- 关于 ----
	{ID: "row-about-version", Page: "about", SectionKey: "setCoreIdxSecAboutMCode", TitleKey: "setCoreIdxRowAboutVersion", AliasKeys: []string{"setCoreAliasBuild"}},
	{ID: "row-about-datadir", Page: "about", SectionKey: "setCoreIdxSecAboutMCode", TitleKey: "setCoreIdxRowAboutDataDir", AliasKeys: []string{"setCoreAliasDirectory", "setCoreAliasPath", "setCoreAliasStorage"}},
	{ID: "row-about-update", Page: "about", SectionKey: "setCoreIdxSecAboutMCode", TitleKey: "setCoreIdxRowAboutUpdate", AliasKeys: []string{"setCoreAliasUpdate", "setCoreAliasNewVersion"}},
	{ID: "row-about-auto-update", Page: "about", SectionKey: "setCoreIdxSecAboutMCode", TitleKey: "setCoreIdxRowAboutAutoUpdate", AliasKeys: []string{"setCoreAliasUpdate", "setCoreAliasNewVersion"}},
	{ID: "row-about-diag", Page: "about", SectionKey: "setCoreIdxSecAboutMCode", TitleKey: "setCoreIdxRowAboutDiag", AliasKeys: []string{"setCoreAliasLogs", "setCoreAliasDiagnostics", "setCoreAliasFeedback"}},
	{ID: "row-about-cli", Page: "about", SectionKey: "setCoreIdxSecAboutMCode", TitleKey: "setExtAboutCLI", Aliases: []string{"mcode", "cli", "PATH"}, AliasKeys: []string{"setExtCLI", "setCoreThemeFontTerminal"}},

	// ---- MCP 旧搜索入口 ----
	{ID: "block-mcp-catalog", Page: "extensions", Sheet: "mcp-add", SectionKey: "setCoreIdxSecMCPServices", TitleKey: "setCoreIdxRowMCPPreset", AliasKeys: []string{"setCoreIdxRowPreset", "commonAdd", "setCoreAliasAddServer"}, Block: true},
	// ---- MCP：新会话默认（按服务循环的模板行） ----
	{ID: "row-mcp-newthread-", Page: "extensions", SectionKey: "setCoreIdxSecNewChatDefault", TitleKey: "setCoreIdxRowMCPNewChat", Aliases: []string{"mcp"}, AliasKeys: []string{"setCoreAliasNewChat", "setCoreAliasDefault", "setCoreAliasCreateChat"}, Dynamic: true},
}

// settingsLegacyItems 解析手写索引表里的标题与分节文案，供索引与测试使用。
// settings_index_test.go 会解析源码里的行 key 与本表做双向比对，保证不漏不残。
func settingsLegacyItems() []settingsItem {
	items := make([]settingsItem, len(settingsLegacyItemDefs))
	copy(items, settingsLegacyItemDefs)
	for i := range items {
		if items[i].SectionKey != "" {
			items[i].Section = locale.T(items[i].SectionKey)
		}
		if items[i].TitleKey != "" {
			items[i].Title = locale.T(items[i].TitleKey)
		}
		if items[i].ID == "block-mcp-catalog" {
			items[i].Aliases = mcpCatalogSearchAliases()
		}
	}
	return items
}

func mcpCatalogSearchAliases() []string {
	aliases := []string{"mcp"}
	for _, entry := range cachedMCPCatalog().entries {
		aliases = append(aliases, entry.haystack...)
	}
	return aliases
}

// settingsTreeItemToItem 把页面树派生的条目转成索引条目：Page、Title、Aliases 照抄，
// Section 换成 section 标题（面板行取打开该面板的 link 所在页），list 前缀条目标为动态。
func settingsTreeItemToItem(item settingsTreeItem) settingsItem {
	section, sectionKey, page, dynamic := settingsTreeItemMeta(item)
	if item.ID == "block-mcp-custom" {
		item.Aliases = append(append([]string(nil), item.Aliases...), "Antigravity")
	}
	if item.ID == "row-project-scripts" && item.Title == "" {
		item.TitleKey = "setCoreIdxProjectScripts"
		item.Title = locale.T(item.TitleKey)
	}
	if item.ID == "block-project-skills" && item.Title == "" {
		item.TitleKey = "setCoreIdxProjectSkills"
		item.Title = locale.T(item.TitleKey)
	}
	if item.ID == "block-project-mcp" && item.Title == "" {
		item.TitleKey = "setCoreIdxProjectMCP"
		item.Title = locale.T(item.TitleKey)
	}
	if item.ID == "row-nowledge-project-spaces" && item.Title == "" {
		item.TitleKey = "setCoreIdxProjectMemorySpaces"
		item.Title = locale.T(item.TitleKey)
	}
	if item.ID == "row-nowledge-sync-helper-threads" {
		item.AliasKeys = append(append([]string(nil), item.AliasKeys...), "setCoreAliasIdle")
	}
	return settingsItem{
		ID:         item.ID,
		Page:       page,
		Sheet:      item.Sheet,
		Section:    section,
		SectionKey: sectionKey,
		Title:      item.Title,
		TitleKey:   item.TitleKey,
		Aliases:    item.Aliases,
		AliasKeys:  item.AliasKeys,
		Dynamic:    dynamic,
	}
}

// settingsTreeItemMeta 在页面树里按 section ID 查标题与所属页。
// 面板行取打开该面板的 link 所在页；实在查不到 section 时用面板标题兜底、Page 留空，
// 这样索引里不会出现页面集合之外的 id。
func settingsTreeItemMeta(item settingsTreeItem) (string, string, string, bool) {
	for _, p := range settingsTreePages() {
		for _, sec := range p.Sections {
			if sec.ID != item.Section {
				continue
			}
			return sec.resolvedTitle(), sec.TitleKey, p.ID, settingsTreeSectionHasListPrefix(sec, item.ID)
		}
	}
	for _, sh := range settingsTreeSheets() {
		for _, sec := range sh.Sections {
			if sec.ID != item.Section {
				continue
			}
			page := settingsTreePageOpeningSheet(sh.ID)
			if page == "" {
				page = settingsSheetPageFallback(sh.ID)
			}
			return sec.resolvedTitle(), sec.TitleKey, page, settingsTreeSectionHasListPrefix(sec, item.ID)
		}
	}
	if sh, ok := settingsTreeSheetOf(item.Sheet); ok {
		return sh.resolvedTitle(), sh.TitleKey, settingsSheetPageFallback(sh.ID), false
	}
	return item.Section, "", "", false
}

// settingsTreeSectionHasListPrefix 判断条目是否由 section 里的 list 控件前缀派生。
func settingsTreeSectionHasListPrefix(sec settingsSection, id string) bool {
	for _, s := range sec.Rows {
		if lc, ok := s.Control.(listControl); ok && lc.prefix == id {
			return true
		}
	}
	return false
}

// settingsTreePageOpeningSheet 返回用 link 打开该面板的页；没有入口行时返回空串。
func settingsTreePageOpeningSheet(sheet string) string {
	for _, p := range settingsTreePages() {
		for _, sec := range p.Sections {
			for _, s := range sec.Rows {
				if lc, ok := s.Control.(linkControl); ok && lc.sheet == sheet {
					return p.ID
				}
			}
		}
	}
	return ""
}

// matchSettingsItems 在索引里按标题前缀、标题包含、别名包含的顺序匹配设置项，
// 同分按页顺序、再按表内顺序排列。查询少于 2 个字符（按 rune 计）时返回空。
func matchSettingsItems(query string) []settingsItemHit {
	return matchSettingsItemsIn(query, settingsItems())
}

// settingsItemVisible 保留手写索引，并按声明树检查页面及面板行的当前可见性。
func settingsItemVisible(st *SettingsState, item settingsItem) bool {
	if item.ID == "row-about-cli" {
		return aboutCLIExecutable() != ""
	}
	check := func(sections []settingsSection, inSheet bool) (bool, bool) {
		for _, section := range sections {
			for _, row := range section.Rows {
				id := row.ID
				if lc, ok := row.Control.(listControl); ok {
					id = lc.prefix
				}
				if id != item.ID {
					continue
				}
				if inSheet {
					if _, isLink := row.Control.(linkControl); isLink {
						return true, false
					}
				}
				return true, settingsSectionVisible(st, section) && settingVisible(st, row)
			}
		}
		return false, false
	}
	if item.Sheet != "" {
		if sheet, ok := settingsTreeSheetOf(item.Sheet); ok {
			if found, visible := check(sheet.Sections, true); found {
				return visible
			}
		}
		return true
	}
	if page, ok := settingsTreePageOf(item.Page); ok {
		if found, visible := check(page.Sections, false); found {
			return visible
		}
	}
	return true
}

func matchVisibleSettingsItemsIn(st *SettingsState, query string, items []settingsItem) []settingsItemHit {
	var visible []settingsItem
	for _, item := range items {
		if settingsItemVisible(st, item) {
			visible = append(visible, item)
		}
	}
	return matchSettingsItemsIn(query, visible)
}

func matchSettingsItemsIn(query string, items []settingsItem) []settingsItemHit {
	q := strings.ToLower(strings.TrimSpace(query))
	if utf8.RuneCountInString(q) < 2 {
		return nil
	}

	pageOrder := map[string]int{}
	for i, p := range settingsPages() {
		pageOrder[p.id] = i
	}

	type ranked struct {
		hit   settingsItemHit
		order int
	}
	var rankedHits []ranked
	for i, it := range items {
		rank := matchSettingsItemRank(it, q)
		if rank < 0 {
			continue
		}
		rankedHits = append(rankedHits, ranked{hit: settingsItemHit{Item: it, rank: rank}, order: i})
	}

	sort.SliceStable(rankedHits, func(a, b int) bool {
		x, y := rankedHits[a], rankedHits[b]
		if x.hit.rank != y.hit.rank {
			return x.hit.rank < y.hit.rank
		}
		px, py := pageOrder[x.hit.Item.Page], pageOrder[y.hit.Item.Page]
		if px != py {
			return px < py
		}
		return x.order < y.order
	})

	hits := make([]settingsItemHit, 0, len(rankedHits))
	for _, r := range rankedHits {
		hits = append(hits, r.hit)
	}
	return hits
}

func matchSettingsItemRank(it settingsItem, q string) int {
	title := strings.ToLower(it.Title)
	zhTitle, enTitle := bilingualLower(it.TitleKey)
	switch {
	case strings.HasPrefix(title, q) || (it.TitleKey != "" && (strings.HasPrefix(zhTitle, q) || strings.HasPrefix(enTitle, q))):
		return 0
	case strings.Contains(title, q) || (it.TitleKey != "" && (strings.Contains(zhTitle, q) || strings.Contains(enTitle, q))):
		return 1
	case settingsItemAliasContains(it, q):
		return 2
	default:
		return -1
	}
}

// settingsItemAliasContains 判断查询是否命中某条目的中英文别名。
func settingsItemAliasContains(it settingsItem, q string) bool {
	for _, a := range it.Aliases {
		if strings.Contains(strings.ToLower(a), q) {
			return true
		}
	}
	for _, ak := range it.AliasKeys {
		zh, en := bilingualLower(ak)
		if strings.Contains(zh, q) || strings.Contains(en, q) {
			return true
		}
	}
	return false
}

// settingsSheetPageFallback 补上「用按钮而不是 link 行打开」的面板所属页：这类面板没有
// link 行可查，条目 Page 会留空，命中后切页会落到空页。
func settingsSheetPageFallback(sheet string) string {
	switch sheet {
	case "provider", "provider-add":
		return "models"
	case "mcp-detail", "mcp-add":
		return "extensions"
	case "magpie-gateway":
		return "magpie"
	}
	return ""
}

// settingsItemProviderSheet 返回设置项所属供应商面板的 ID。
func settingsItemProviderSheet(id string) string {
	switch {
	case id == "row-agy-browser-login", id == "row-agy-terminal-login", strings.HasPrefix(id, "sec-agy-routing-"):
		return "agy"
	case id == "row-claude-bin":
		return "claude"
	case id == "row-codex-bin":
		return "codex"
	}
	return ""
}
