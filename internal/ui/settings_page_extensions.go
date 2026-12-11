package mcodeui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mcode/internal/locale"
)

type extensionsTab int

const (
	extensionsTabSkills extensionsTab = iota
	extensionsTabMCP
	extensionsTabMemory
	extensionsTabArtifact
)

var pageExtensions = settingsPage{
	ID:       "extensions",
	Title:    "扩展与记忆",
	TitleKey: "setCoreNavExtensions",
	Icon:     IconSparkles(),
	Keywords: []string{
		"skills", "skill.md", "prompts", "rules", "instructions", "custom skills", "workflows", "技能",
		"mcp", "model context protocol", "servers", "tools", "connect", "integrations", "github", "playwright", "notion", "linear", "slack", "figma", "supabase", "stripe", "resend", "email", "context7", "sentry", "postgres", "browser", "netlify", "deploy", "hosting",
		"nowledge", "nmem", "memory", "working memory", "threads", "sync", "记忆", "上下文",
		"artifact", "open-artifact", "node", "prewarm", "白板", "幻灯片", "交付物",
	},
}

func init() {
	pageExtensions.Sections = append(pageExtensions.Sections, sectionSkills)
	pageExtensions.Sections = append(pageExtensions.Sections, mcpSections...)
	pageExtensions.Sections = append(pageExtensions.Sections, nowledgeSections...)
	pageExtensions.Sections = append(pageExtensions.Sections, advancedMemory)
	pageExtensions.Sections = append(pageExtensions.Sections, artifactSections...)
	pageExtensions.Sections = append(pageExtensions.Sections, advancedArtifact)
	settingsTreePageDefs = append(settingsTreePageDefs, pageExtensions)
}

func extensionsTabValid(tab extensionsTab) extensionsTab {
	if tab < extensionsTabSkills || tab > extensionsTabArtifact {
		return extensionsTabSkills
	}
	return tab
}

func extensionsTabValidFor(st *SettingsState, tab extensionsTab) extensionsTab {
	tab = extensionsTabValid(tab)
	if tab == extensionsTabArtifact && !openArtifactSectionVisible(st) {
		return extensionsTabSkills
	}
	return tab
}

func extensionsTabSections(tab extensionsTab) []settingsSection {
	switch tab {
	case extensionsTabMCP:
		return mcpSections
	case extensionsTabMemory:
		sections := make([]settingsSection, 0, len(nowledgeSections)+1)
		sections = append(sections, nowledgeSections...)
		sections = append(sections, advancedMemory)
		return sections
	case extensionsTabArtifact:
		sections := make([]settingsSection, 0, len(artifactSections)+1)
		sections = append(sections, artifactSections...)
		sections = append(sections, advancedArtifact)
		return sections
	default:
		return []settingsSection{sectionSkills}
	}
}

func extensionsTabForLegacyPage(id string) (extensionsTab, bool) {
	switch id {
	case "skills":
		return extensionsTabSkills, true
	case "mcp":
		return extensionsTabMCP, true
	case "nowledge":
		return extensionsTabMemory, true
	case "artifact":
		return extensionsTabArtifact, true
	}
	return 0, false
}

// extensionsTabForRowID 按行 ID 判断它归属扩展页的哪一段，供搜索直达与旧深链自动切段。
func extensionsTabForRowID(id string) (extensionsTab, bool) {
	if id == "" {
		return 0, false
	}
	for _, row := range sectionSkills.Rows {
		if row.ID == id {
			return extensionsTabSkills, true
		}
	}
	for _, sec := range mcpSections {
		for _, row := range sec.Rows {
			if row.ID == id {
				return extensionsTabMCP, true
			}
		}
	}
	for _, sec := range nowledgeSections {
		for _, row := range sec.Rows {
			if row.ID == id {
				return extensionsTabMemory, true
			}
		}
	}
	for _, row := range advancedMemory.Rows {
		if row.ID == id {
			return extensionsTabMemory, true
		}
	}
	for _, sec := range artifactSections {
		for _, row := range sec.Rows {
			if row.ID == id {
				return extensionsTabArtifact, true
			}
		}
	}
	for _, row := range advancedArtifact.Rows {
		if row.ID == id {
			return extensionsTabArtifact, true
		}
	}
	switch {
	case strings.HasPrefix(id, "row-mcp-"), strings.HasPrefix(id, "block-mcp-"):
		return extensionsTabMCP, true
	case strings.HasPrefix(id, "row-nowledge-"), id == "row-memory-backend":
		return extensionsTabMemory, true
	case strings.HasPrefix(id, "row-skills-"), strings.HasPrefix(id, "block-skills"):
		return extensionsTabSkills, true
	case strings.HasPrefix(id, "row-artifact-"):
		return extensionsTabArtifact, true
	}
	return 0, false
}

func extensionsTabForTarget(id, sheet string) (extensionsTab, bool) {
	if tab, ok := extensionsTabForRowID(id); ok {
		return tab, true
	}
	switch sheet {
	case "mcp-add", "mcp-detail":
		return extensionsTabMCP, true
	}
	return 0, false
}

// syncExtensionsTab 在渲染前读取当前段；若待跳转或高亮的行属于扩展页内某一段，先切过去保证该行会渲染。
func syncExtensionsTab(st *SettingsState) extensionsTab {
	if st == nil {
		return extensionsTabSkills
	}
	// openArtifactSectionVisible 内部会取 st.mu，必须在加锁前调用，否则自死锁。
	artifactVisible := openArtifactSectionVisible(st)
	st.mu.Lock()
	defer st.mu.Unlock()
	if tab, ok := extensionsTabForRowID(st.jumpToItemID); ok {
		st.extensionsTab = tab
	} else if tab, ok := extensionsTabForRowID(st.highlightItemID); ok {
		st.extensionsTab = tab
	}
	st.extensionsTab = extensionsTabValid(st.extensionsTab)
	if st.extensionsTab == extensionsTabArtifact && !artifactVisible {
		st.extensionsTab = extensionsTabSkills
	}
	return st.extensionsTab
}

func setExtensionsTab(st *SettingsState, tab extensionsTab) {
	if st == nil {
		return
	}
	tab = extensionsTabValidFor(st, tab)
	st.mu.Lock()
	changed := st.extensionsTab != tab
	st.extensionsTab = tab
	st.extensionsJumpHighlightProjectID = ""
	if targetTab, ok := extensionsTabForRowID(st.jumpToItemID); ok && targetTab != tab {
		st.jumpToItemID = ""
	}
	if targetTab, ok := extensionsTabForRowID(st.highlightItemID); ok && targetTab != tab {
		st.highlightItemID = ""
	}
	st.mu.Unlock()
	if changed {
		st.publish(settingsDomainPage)
	}
}

func renderExtensionsArtifactTab(st *SettingsState) {
	ui.Column().Key("extensions-artifact-tab").Style(s.Width(s.Fill), s.Gap(settingsSectionGap)).Children(func() {
		for _, section := range extensionsTabSections(extensionsTabArtifact) {
			renderSettingsTreeSectionItem(st, section, false)
		}
	})
}

func renderPageExtensions(st *SettingsState) {
	st.bindUI(ui.Current())
	tab := syncExtensionsTab(st)
	selected := ui.NewSignal(int(tab))
	ui.Watch(func() int {
		st.domainSignal(settingsDomainPage).Get()
		return int(syncExtensionsTab(st))
	}, func(v, _ int) {
		selected.Set(v)
	})
	ui.Column().Key("extensions-page").Style(s.Width(s.Fill), s.Gap(settingsSectionGap)).Children(func() {
		tabs := []Segment{
			{Label: locale.T("setExtTabSkills")},
			{Label: locale.T("setExtTabMCP")},
			{Label: locale.T("setExtTabMemory")},
		}
		if openArtifactSectionVisible(st) {
			tabs = append(tabs, Segment{Label: locale.T("setExtTabArtifact")})
		}
		SegmentedFill("extensions-tab", selected, tabs, func(next int) {
			if int(syncExtensionsTab(st)) != next {
				setExtensionsTab(st, extensionsTab(next))
			}
		})

		ui.Dynamic(func() {
			switch extensionsTab(selected.Get()) {
			case extensionsTabMCP:
				renderExtensionsMCPTab(st)
			case extensionsTabMemory:
				renderExtensionsMemoryTab(st)
			case extensionsTabArtifact:
				renderExtensionsArtifactTab(st)
			default:
				renderSkillsContent(st)
			}
		})
	})
}
