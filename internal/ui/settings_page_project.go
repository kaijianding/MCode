package mcodeui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

const (
	projectHeroAvatarSize  float32 = 36
	projectPopoverMinWidth float32 = 240
	projectPopoverMaxWidth float32 = 380
	projectPopoverMaxH     float32 = 320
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
					Control: projectScriptsControl{},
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

func switchProjectPageSelection(st *SettingsState, chat *chatState, currentID, nextID string) {
	if st == nil || nextID == "" || nextID == currentID {
		return
	}
	// 先把旧项目尚未防抖落盘的命令草稿写回磁盘，避免目录切换时被清掉。
	st.flushTextSave(true)
	st.mu.Lock()
	st.projectPageSelectedID = nextID
	st.projectPageSwitchSeq++
	st.mu.Unlock()
	st.ensureAgentConfCurrent()
	ensureProjectScriptsPreview(chat, nextID, true, func() { st.invalidate() })
	st.invalidate()
}

func renderProjectInfoHeader(c *ui.Context, st *SettingsState, chat *chatState, projects []Project, selected Project) {
	monoFont := codeFontFamily(st.cfg.Appearance)
	branch := cachedProjectBranch(chat, selected.ID)
	displayName := strings.TrimSpace(selected.Name)
	if displayName == "" {
		displayName = selected.Path
	}

	openPtr := projectPickerOpenPtr(chat)
	_, _, idToLabel := projectPickerOptions(projects)

	ui.Row(c.Key("project-info-header")).
		FillWidth().
		Padding(Space4, Space5).
		Radius(RadiusLG).
		Background(ThemeSurfaceCard(c)).
		Border(Hairline, ThemeHairline(c)).
		AlignItems(ui.Center).
		Gap(Space3).
		Children(func() {
			ui.Row(c.Key("project-info-avatar")).
				Size(projectHeroAvatarSize, projectHeroAvatarSize).
				Radius(RadiusMD).
				Background(ThemeHover(c)).
				Border(Hairline, ThemeHairline(c)).
				Justify(ui.Center).
				AlignItems(ui.Center).
				Shrink(0).
				Children(func() {
					ui.Icon(c, IconFolder()).Size(IconMD, IconMD).TextColor(ThemeAccent(c))
				})

			ui.Column(c.Key("project-info-meta")).Grow(1).MinWidth(0).Gap(Space1).Children(func() {
				ui.Row(c.Key("project-info-title-row")).
					FillWidth().
					AlignItems(ui.Center).
					Gap(Space2).
					Children(func() {
						ui.Text(c, displayName).
							FontSize(uiFont(TypeTitle)).
							FontWeight(600).
							TextColor(ThemePrimaryText(c)).
							SingleLine().
							Shrink(1)

						pickerBtn := Button(c.Key("btn-project-picker"), ButtonOpts{
							Text:    "切换项目",
							Label:   "切换项目",
							Icon:    IconChevronDown(),
							Variant: ButtonSecondary,
							Size:    ControlSM,
							OnClick: func() {
								togglePopoverOpen(openPtr)
								st.invalidate()
							},
						})

						appPopover(c.Key("project-picker-popover"), pickerBtn, openPtr, func() {
							st.invalidate()
						}, func() {
							popoverCard(c, ui.Column(c.Key("project-picker-menu"))).
								MinWidth(projectPopoverMinWidth).
								MaxWidth(projectPopoverMaxWidth).
								Padding(Space1).
								Gap(Space0).
								FocusGroup(ui.Vertical).
								Children(func() {
									ui.Scroll(c.Key("project-picker-scroll")).
										FillWidth().
										MaxHeight(projectPopoverMaxH).
										Children(func() {
											ui.Column(c.Key("project-picker-list")).FillWidth().Gap(Space0).Children(func() {
												for _, p := range projects {
													proj := p
													isSelected := proj.ID == selected.ID
													optLabel := idToLabel[proj.ID]
													optBranch := cachedProjectBranch(chat, proj.ID)

													opt := ui.ButtonBase(c.Key("project-picker-opt-"+proj.ID)).
														FillWidth().
														Radius(RadiusMD).
														Padding(Space2, Space3).
														Gap(Space2).
														AlignItems(ui.Center).
														Label(optLabel).
														Cursor(ui.CursorPointer)
													if isSelected {
														opt.Background(ThemeSelected(c))
													} else if opt.Hovered() {
														opt.Background(ThemeHover(c))
													}
													focusRing(c, opt)
													opt.OnClick(func() {
														*openPtr = false
														switchProjectPageSelection(st, chat, selected.ID, proj.ID)
													})
													opt.Children(func() {
														ui.Column(c.Key("project-picker-opt-main-" + proj.ID)).
															Grow(1).
															MinWidth(0).
															Gap(Space0).
															Children(func() {
																ui.Row(c.Key("project-picker-opt-top-" + proj.ID)).
																	FillWidth().
																	AlignItems(ui.Center).
																	Gap(Space2).
																	Children(func() {
																		name := strings.TrimSpace(proj.Name)
																		if name == "" {
																			name = proj.Path
																		}
																		ui.Text(c, name).
																			FontSize(uiFont(TypeBody)).
																			FontWeight(500).
																			TextColor(ThemePrimaryText(c)).
																			SingleLine()
																		if optBranch != "" {
																			Badge(c, "project-picker-opt-branch-"+proj.ID, optBranch, ToneNeutral)
																		}
																	})
																ui.Text(c, proj.Path).
																	Font(monoFont).
																	FontSize(uiFont(TypeCaption)).
																	TextColor(ThemeTertiaryText(c)).
																	SingleLine()
															})
														if isSelected {
															ui.Icon(c, IconCheck()).Size(IconSM, IconSM).TextColor(ThemeAccent(c)).Shrink(0)
														}
													})
												}
											})
										})
								})
						})
					})

				ui.Row(c.Key("project-info-sub-row")).
					FillWidth().
					AlignItems(ui.Center).
					Gap(Space2).
					Children(func() {
						if branch != "" {
							ui.Row(c.Key("project-info-branch")).
								AlignItems(ui.Center).
								Gap(Space1).
								Padding(Space0, Space2).
								Radius(RadiusXS).
								Background(ThemeHover(c)).
								Shrink(0).
								Children(func() {
									ui.Icon(c, IconGitBranch()).Size(IconSM, IconSM).TextColor(ThemeTertiaryText(c))
									ui.Text(c, branch).
										Font(monoFont).
										FontSize(uiFont(TypeCaption)).
										TextColor(ThemeSecondaryText(c)).
										SingleLine()
								})
						}
						ui.Text(c, selected.Path).
							Font(monoFont).
							FontSize(uiFont(TypeFootnote)).
							TextColor(ThemeSecondaryText(c)).
							SingleLine().
							Grow(1).
							MinWidth(0)
					})
			})
		})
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

	st.mu.Lock()
	chat := st.chat
	switchSeq := st.projectPageSwitchSeq
	st.mu.Unlock()

	ui.Column(c.Key("project-page")).FillWidth().Gap(settingsSectionGap).Children(func() {
		renderProjectInfoHeader(c, st, chat, projects, selected)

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

type projectScriptsControl struct{}

func (projectScriptsControl) render(c *ui.Context, st *SettingsState, s setting) {
	renderProjectScriptsControl(c, st, s.ID)
}

func renderProjectScriptsControl(c *ui.Context, st *SettingsState, rowID string) {
	_, selected, _, ok := projectPageSelection(st)
	if !ok {
		return
	}
	st.mu.Lock()
	chat := st.chat
	st.mu.Unlock()

	scripts, loading, errText := ensureProjectScriptsPreview(chat, selected.ID, false, func() { st.invalidate() })
	monoFont := codeFontFamily(st.cfg.Appearance)

	openEditor := func() {
		openScriptsSheetForProject(chat, selected.ID)
	}

	col := ui.Column(c.Key(rowID)).FillWidth()
	applySettingsRowFocus(c, col, rowID).Children(func() {
		if loading && len(scripts) == 0 {
			ui.Row(c.Key("project-scripts-loading-row")).
				FillWidth().
				Padding(settingsRowPadY, settingsRowPadX).
				MinHeight(settingsRowMinHeight).
				AlignItems(ui.Center).
				Children(func() {
					LoadingIndicator(c, "project-scripts-loading", "正在读取", IconSM, ThemeSecondaryText(c))
				})
			return
		}
		if errText != "" && len(scripts) == 0 {
			ui.Row(c.Key("project-scripts-error-row")).
				FillWidth().
				Padding(settingsRowPadY, settingsRowPadX).
				MinHeight(settingsRowMinHeight).
				AlignItems(ui.Center).
				Gap(Space3).
				Children(func() {
					ui.Text(c, errText).
						FontSize(uiFont(TypeFootnote)).
						TextColor(ThemeDanger(c)).
						Grow(1).
						MinWidth(0)
					Button(c, ButtonOpts{
						Key:     "btn-project-edit-scripts",
						Text:    "编辑脚本…",
						Label:   "编辑脚本…",
						Variant: ButtonSecondary,
						Size:    ControlSM,
						OnClick: openEditor,
					})
				})
			return
		}
		if len(scripts) == 0 {
			EmptyState(c, EmptyStateProps{
				Key:     "project-scripts-empty",
				Icon:    IconTerminal(),
				Title:   "暂无项目脚本",
				Compact: true,
				Action: func() {
					Button(c, ButtonOpts{
						Key:     "btn-project-edit-scripts",
						Text:    "编辑脚本…",
						Label:   "编辑脚本…",
						Variant: ButtonSecondary,
						Size:    ControlSM,
						OnClick: openEditor,
					})
				},
			}).FillWidth().Padding(Space5, settingsRowPadX)
			return
		}

		for i, sc := range scripts {
			if i > 0 {
				renderSettingsDivider(c, fmt.Sprintf("project-script-divider-%d", i))
			}
			name := strings.TrimSpace(sc.Name)
			if name == "" {
				name = "未命名脚本"
			}
			ui.Column(c.Key(fmt.Sprintf("project-script-row-%d", i))).
				FillWidth().
				Padding(settingsRowPadY, settingsRowPadX).
				MinHeight(settingsRowMinHeight).
				Gap(Space0).
				Children(func() {
					ui.Row(c.Key(fmt.Sprintf("project-script-top-%d", i))).
						FillWidth().
						AlignItems(ui.Center).
						Gap(Space2).
						Children(func() {
							ui.Text(c, name).
								FontSize(uiFont(TypeBody)).
								FontWeight(500).
								TextColor(ThemePrimaryText(c)).
								SingleLine()
							if sc.RunOnWorktreeCreate {
								Badge(c, fmt.Sprintf("project-script-wt-%d", i), "worktree 时运行", ToneAccent)
							}
						})
					ui.Text(c, sc.Command).
						Font(monoFont).
						FontSize(uiFont(TypeCode)).
						TextColor(ThemeSecondaryText(c)).
						SingleLine()
				})
		}

		renderSettingsDivider(c, "project-script-divider-edit")
		ui.Row(c.Key("project-scripts-edit-row")).
			FillWidth().
			Padding(settingsRowPadY, settingsRowPadX).
			MinHeight(settingsRowMinHeight).
			AlignItems(ui.Center).
			Justify(ui.End).
			Children(func() {
				Button(c, ButtonOpts{
					Key:     "btn-project-edit-scripts",
					Text:    "编辑脚本…",
					Label:   "编辑脚本…",
					Variant: ButtonSecondary,
					Size:    ControlSM,
					OnClick: openEditor,
				})
			})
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
			LoadingIndicator(c, nil, "正在读取", IconSM, ThemeSecondaryText(c))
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
