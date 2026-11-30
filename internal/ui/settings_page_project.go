package mcodeui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

var pageProject = settingsPage{
	ID:       "project",
	Title:    "项目",
	Icon:     IconFolder(),
	Keywords: []string{"project", "projects", "项目", "格式化", "检查", "命令", "记忆空间", "nowledge", "space", "脚本", "scripts", "技能", "skills", "mcp"},
	Sections: []settingsSection{
		{
			ID:    "project.commands",
			Title: "子代理完成时检查",
			Rows: []setting{
				{
					ID:      "row-swarm-format-command",
					Title:   "合并前格式化",
					Aliases: []string{"合并子代理改动前在其工作副本里运行的格式化命令。留空时 Go 项目会自动格式化改过的 .go 文件，其他项目不格式化。", "格式化", "合并前"},
					Control: swarmProjectCommandControl{spec: formatProjectSpec},
				},
				{
					ID:      "row-swarm-review-check-command",
					Title:   "审查检查命令",
					Lock:    "swarm-review-bees",
					Aliases: []string{"检查命令", "构建检查", "驳回", "工作副本", "合并前在子代理工作副本里运行，失败直接驳回；留空用全局默认，全局也为空时 Go 项目自动跑 go build 和 go vet"},
					Control: swarmProjectCommandControl{spec: reviewCheckProjectSpec},
				},
				{
					ID:      "row-swarm-lead-check-command",
					Title:   "合并后检查",
					Aliases: []string{"主代理在最后一个子代理合并后要跑的命令，例如 bash scripts/check.sh --changed。留空表示保持现在的行为。", "合并后"},
					Control: swarmProjectCommandControl{spec: leadCheckProjectSpec},
				},
			},
		},
		{
			ID:      "project.memory",
			Title:   "记忆空间",
			Visible: memoryBackendNmem,
			Rows: []setting{
				{
					ID:      "row-memory-space",
					Title:   "Nowledge 记忆空间",
					Aliases: []string{"记忆空间", "项目记忆空间", "Nowledge", "自动匹配", "空间", "项目"},
					Control: projectMemorySpaceControl{},
				},
			},
		},
		{
			ID:      "project.scripts",
			Title:   "项目脚本",
			Visible: projectHasThreads,
			Rows: []setting{
				{
					ID:      "row-project-scripts",
					Title:   "项目脚本",
					Aliases: []string{"脚本", "启动脚本", "worktree", "scripts", "编辑脚本"},
					Control: custom(renderProjectScriptsControl),
				},
			},
		},
		{
			ID:    "project.skills",
			Title: "项目技能",
			Rows: []setting{
				{
					ID:      "block-project-skills",
					Aliases: []string{"技能", "skill", "项目技能", "SKILL.md", "启用", "停用", "注入"},
					Control: customFullWidth(renderProjectSkillsBody),
				},
			},
		},
		{
			ID:    "project.mcp",
			Title: "项目 MCP 服务",
			Rows: []setting{
				{
					ID:      "block-project-mcp",
					Aliases: []string{"mcp", "项目 MCP", "服务器", "stdio", "http", "工具"},
					Control: customFullWidth(renderProjectMCPBody),
				},
			},
		},
	},
}

func init() {
	settingsTreePageDefs = append(settingsTreePageDefs, pageProject)
}

func chatCurrentThreadProjectIDLocked(chat *chatState) string {
	if chat == nil || chat.selectedThreadID == "" {
		return ""
	}
	for _, th := range chat.threads {
		if th.ID == chat.selectedThreadID {
			return th.ProjectID
		}
	}
	for pid, list := range chat.threadsByProj {
		for _, th := range list {
			if th.ID == chat.selectedThreadID {
				return pid
			}
		}
	}
	return ""
}

// projectPageSelection 解析项目页当前项目列表、选中项目、当前会话所属项目与客户端。
// 当没有显式选中且当前会话未绑定项目时，回退到首个项目并记录，保证 currentProjectDir() 同步指向它。
func projectPageSelection(st *SettingsState) (projects []Project, selected Project, client Client, ok bool) {
	if st == nil {
		return nil, Project{}, nil, false
	}
	st.mu.Lock()
	chat := st.chat
	selectedID := st.projectPageSelectedID
	st.mu.Unlock()
	if chat == nil {
		return nil, Project{}, nil, false
	}

	chat.mu.Lock()
	projects = append([]Project(nil), chat.projects...)
	client = chat.client
	threadProjID := chatCurrentThreadProjectIDLocked(chat)
	chat.mu.Unlock()

	if len(projects) == 0 {
		return nil, Project{}, client, false
	}

	if selectedID != "" {
		for _, p := range projects {
			if p.ID == selectedID {
				return projects, p, client, true
			}
		}
	}
	if threadProjID != "" {
		for _, p := range projects {
			if p.ID == threadProjID {
				if selectedID != "" {
					st.mu.Lock()
					st.projectPageSelectedID = ""
					st.mu.Unlock()
				}
				return projects, p, client, true
			}
		}
	}

	selected = projects[0]
	st.mu.Lock()
	st.projectPageSelectedID = selected.ID
	st.mu.Unlock()
	return projects, selected, client, true
}

func projectPickerOptions(projects []Project) (labels []string, labelToID map[string]string, idToLabel map[string]string) {
	nameCounts := make(map[string]int, len(projects))
	for _, p := range projects {
		nameCounts[p.Name]++
	}
	labels = make([]string, 0, len(projects))
	labelToID = make(map[string]string, len(projects))
	idToLabel = make(map[string]string, len(projects))
	for _, p := range projects {
		label := p.Name
		if nameCounts[p.Name] > 1 || label == "" {
			label = fmt.Sprintf("%s (%s)", p.Name, p.Path)
		}
		if _, exists := labelToID[label]; exists {
			label = fmt.Sprintf("%s (%s)", label, p.ID)
		}
		labels = append(labels, label)
		labelToID[label] = p.ID
		idToLabel[p.ID] = label
	}
	return labels, labelToID, idToLabel
}

func renderPageProject(c *ui.Context, st *SettingsState) {
	projects, selected, _, hasProjects := projectPageSelection(st)
	if !hasProjects {
		SectionCard(c, "project-empty-card", "", func() {
			EmptyState(c, EmptyStateProps{
				Key:   "project-empty",
				Icon:  IconFolder(),
				Title: "还没有项目",
			}).FillWidth().Padding(Space8, Space5)
		}).Label("设置卡片 project.empty")
		return
	}
	st.ensureAgentConfCurrent()

	ui.Column(c.Key("project-page")).FillWidth().Gap(settingsSectionGap).Children(func() {
		labels, labelToID, idToLabel := projectPickerOptions(projects)
		current := idToLabel[selected.ID]
		initial := current
		ui.Row(c.Key("project-picker-bar")).FillWidth().AlignItems(ui.Center).Justify(ui.Start).Children(func() {
			sel := ui.Select(c.Key("sel-project-picker"), &current, labels).
				Label("选择项目").
				Width(settingsFieldMediumWidth).
				MinWidth(120).
				MaxWidth(settingsFieldMediumWidth).
				Shrink(1)
			if sel.Changed() && current != initial {
				if nextID, found := labelToID[current]; found && nextID != selected.ID {
					// 先把旧项目尚未防抖落盘的命令草稿写回磁盘，避免目录切换时被清掉。
					st.flushTextSave(true)
					st.mu.Lock()
					st.projectPageSelectedID = nextID
					st.projectPageSwitchSeq++
					st.mu.Unlock()
					st.ensureAgentConfCurrent()
					st.invalidate()
				}
			}
		})

		st.mu.Lock()
		switchSeq := st.projectPageSwitchSeq
		st.mu.Unlock()

		content := ui.Column(c.Key("project-page-content")).FillWidth().Gap(settingsSectionGap)
		if switchSeq > 0 {
			if alpha := motionEnter(c, content, fmt.Sprintf("project-switch-%d", switchSeq), 0); alpha < 1 {
				content.Opacity(alpha)
			}
		}
		content.Children(func() {
			renderSettingsTreePage(c, st, pageProject)
		})
	})
}

func chatProjectHasThreadsLocked(chat *chatState, projectID string) bool {
	if chat == nil || projectID == "" {
		return false
	}
	for i := range chat.threadsByProj[projectID] {
		if chat.threadsByProj[projectID][i].ID != "" {
			return true
		}
	}
	for i := range chat.threads {
		th := &chat.threads[i]
		if th.ProjectID == projectID && th.ID != "" {
			return true
		}
	}
	return false
}

func resolveProjectPageID(st *SettingsState) string {
	if st == nil {
		return ""
	}
	st.mu.Lock()
	chat := st.chat
	selectedID := st.projectPageSelectedID
	st.mu.Unlock()
	if chat == nil {
		return ""
	}
	chat.mu.Lock()
	defer chat.mu.Unlock()
	if len(chat.projects) == 0 {
		return ""
	}
	if selectedID != "" {
		for _, p := range chat.projects {
			if p.ID == selectedID {
				return p.ID
			}
		}
	}
	if threadProjID := chatCurrentThreadProjectIDLocked(chat); threadProjID != "" {
		for _, p := range chat.projects {
			if p.ID == threadProjID {
				return p.ID
			}
		}
	}
	return chat.projects[0].ID
}

func projectHasThreads(st *SettingsState) bool {
	projectID := resolveProjectPageID(st)
	if projectID == "" {
		return false
	}
	st.mu.Lock()
	chat := st.chat
	st.mu.Unlock()
	if chat == nil {
		return false
	}
	chat.mu.Lock()
	defer chat.mu.Unlock()
	return chatProjectHasThreadsLocked(chat, projectID)
}

func renderProjectScriptsControl(c *ui.Context, st *SettingsState) {
	_, selected, _, ok := projectPageSelection(st)
	if !ok {
		return
	}
	st.mu.Lock()
	chat := st.chat
	st.mu.Unlock()
	Button(c, ButtonOpts{
		Key:     "btn-project-edit-scripts",
		Text:    "编辑脚本…",
		Label:   "编辑脚本…",
		Variant: ButtonSecondary,
		Size:    ControlSM,
		OnClick: func() {
			openScriptsSheetForProject(chat, selected.ID)
		},
	})
}

type projectMemorySpaceControl struct{}

func (projectMemorySpaceControl) render(c *ui.Context, st *SettingsState, s setting) {
	ps := getNowledgeSpacePageState(st)

	st.mu.Lock()
	overrides := make(map[string]string, len(st.cfg.Memory.SpaceOverrides))
	for path, space := range st.cfg.Memory.SpaceOverrides {
		overrides[path] = space
	}
	st.mu.Unlock()

	projects, selected, client, hasSelected := projectPageSelection(st)
	syncNowledgeSpaceState(st, ps, client, projects, overrides)

	row := ui.Row(c.Key(s.ID)).
		FillWidth().
		Padding(settingsRowPadY, settingsRowPadX).
		MinHeight(settingsRowMinHeight).
		Label(s.ID).
		Gap(Space5).
		AlignItems(ui.Center)

	applySettingsRowFocus(c, row, s.ID).Children(func() {
		if ps.loadErr != "" {
			ui.Text(c, ps.loadErr).FontSize(uiFont(TypeFootnote)).TextColor(ThemeSecondaryText(c)).Grow(1)
			Button(c, ButtonOpts{
				Key:     "btn-nowledge-space-retry",
				Text:    "重试",
				Variant: ButtonGhost,
				Size:    ControlSM,
				OnClick: func() {
					ps.loaded = false
					ps.loadErr = ""
					ps.load = nil
					st.invalidate()
				},
			})
			return
		}
		if !ps.loaded {
			ui.Column(c.Key(s.ID + "-left")).Grow(1).MinWidth(0).Gap(settingsBadgePadY).Children(func() {
				ui.Text(c, s.Title).
					FontSize(uiFont(TypeBody)).
					FontWeight(400).
					TextColor(ThemePrimaryText(c)).
					Tooltip(settingHint(s.ID))
			})
			LoadingIndicator(c, nil, "", IconSM, ThemeSecondaryText(c))
			return
		}
		if !hasSelected {
			ui.Text(c, "还没有项目").FontSize(uiFont(TypeFootnote)).TextColor(ThemeSecondaryText(c))
			return
		}

		override := strings.TrimSpace(overrides[selected.Path])
		res, ok := ps.resolutions[selected.Path]
		if !ok {
			res = MemorySpaceResolution{Space: override, FromOverride: override != ""}
		}
		subtitle := memorySpaceSubtitle(res)
		if msg := ps.resolveErrs[selected.Path]; msg != "" {
			subtitle = "解析失败：" + msg
		}

		current := memorySpaceAutoChoice
		if override != "" {
			current = override
		}
		options := make([]string, 0, len(ps.spaces)+1)
		options = append(options, memorySpaceAutoChoice)
		for _, sp := range ps.spaces {
			options = append(options, sp.Name)
		}
		if override != "" && !containsString(options, override) {
			options = append(options, override)
		}

		ui.Column(c.Key(s.ID + "-left")).
			Grow(1).
			MinWidth(0).
			Gap(settingsBadgePadY).
			Children(func() {
				ui.Text(c, s.Title).
					FontSize(uiFont(TypeBody)).
					FontWeight(400).
					TextColor(ThemePrimaryText(c)).
					Tooltip(settingHint(s.ID))
				ui.Text(c, subtitle).
					FontSize(uiFont(TypeFootnote)).
					TextColor(ThemeSecondaryText(c))
			})
		ui.Row(c.Key(s.ID + "-right")).
			MinWidth(0).
			Shrink(1).
			AlignItems(ui.Center).
			Children(func() {
				initial := current
				sel := ui.Select(c.Key("sel-project-memory-space"), &current, options).
					Label(s.Title).
					Width(settingsFieldMediumWidth).
					MinWidth(96).
					MaxWidth(settingsFieldMediumWidth).
					Shrink(1)
				if sel.Changed() && current != initial {
					st.setProjectSpaceOverride(selected.Path, current)
					ps.loaded = false
					ps.load = nil
					st.invalidate()
				}
			})
	})
}
