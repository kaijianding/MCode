package mcodeui

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"mcode/internal/locale"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

const (
	memoryModalPadding float32 = Space5
	// panelHeaderHeight 是记忆与上下文面板标题行共用的高度。
	panelHeaderHeight float32 = 56
	// memoryEditTextAreaHeight 是编辑记忆正文输入框的高度。
	memoryEditTextAreaHeight float32 = 240
	// memoryNewTextAreaHeight 是新建记忆正文输入框的高度。
	memoryNewTextAreaHeight float32 = 140
	memoryTabHeight         float32 = ControlMD
)

// memoryPanelSnapshot 复制渲染需要的状态，避免渲染过程长时间持锁。
type memoryPanelSnapshot struct {
	backend     string
	open        bool
	tab         int
	projectPath string
	loading     bool
	distilling  bool
	hasThread   bool
	err         string
	busyID      string
	expanded    string

	proposals []MemoryProposal

	editTitle      string
	editContent    string
	editUnitType   string
	editImportance string

	similarFor     string
	similarItems   []MemoryItem
	similarLoading bool
	similarErr     string

	condensing  bool
	condenseErr string

	creating    bool
	newTitle    string
	newContent  string
	newUnitType string

	searchQuery   string
	searchResults []MemoryItem
	searchLoading bool
	searchErr     string
	searched      bool

	allMemories []MemoryItem
	allLoading  bool
	allErr      string
	allLoaded   bool

	// 忘掉：forgetConfirmID 是已进入确认态的记忆 ID，forgettingID 是正在请求的那一条。
	forgetConfirmID string
	forgettingID    string
	// searchNotice 是搜索页的操作结果提示（已删除 / 已标记废弃 / 已导出到某路径）。
	searchNotice string
	exporting    bool

	wmText    string
	wmLoading bool
	wmErr     string
	wmLoaded  bool

	pendingCount int
}

func snapshotMemoryPanel(s *chatState) memoryPanelSnapshot {
	st := getMemoryPanelState(s)
	if st == nil {
		return memoryPanelSnapshot{}
	}
	hasThread := selectedThreadIDSnapshot(s) != ""
	backend := "nmem"
	if s.client != nil {
		backend = s.client.MemoryBackend()
	}
	memoryPanelMu.Lock()
	defer memoryPanelMu.Unlock()
	if backend == "local" && st.tab == memoryTabWorking {
		st.tab = memoryTabPending
	}
	return memoryPanelSnapshot{
		backend:         backend,
		open:            st.open,
		tab:             st.tab,
		projectPath:     st.projectPath,
		loading:         st.loading,
		distilling:      st.distilling,
		hasThread:       hasThread,
		err:             st.err,
		busyID:          st.busyID,
		expanded:        st.expanded,
		proposals:       append([]MemoryProposal(nil), st.proposals...),
		editTitle:       st.editTitle,
		editContent:     st.editContent,
		editUnitType:    st.editUnitType,
		editImportance:  st.editImportance,
		similarFor:      st.similarFor,
		similarItems:    append([]MemoryItem(nil), st.similarItems...),
		similarLoading:  st.similarLoading,
		similarErr:      st.similarErr,
		condensing:      st.condensing,
		condenseErr:     st.condenseErr,
		creating:        st.creating,
		newTitle:        st.newTitle,
		newContent:      st.newContent,
		newUnitType:     st.newUnitType,
		searchQuery:     st.searchQuery,
		searchResults:   append([]MemoryItem(nil), st.searchResults...),
		searchLoading:   st.searchLoading,
		searchErr:       st.searchErr,
		searched:        st.searched,
		allMemories:     append([]MemoryItem(nil), st.allMemories...),
		allLoading:      st.allLoading,
		allErr:          st.allErr,
		allLoaded:       st.allLoaded,
		forgetConfirmID: st.forgetConfirmID,
		forgettingID:    st.forgettingID,
		searchNotice:    st.searchNotice,
		exporting:       st.exporting,
		wmText:          st.wmText,
		wmLoading:       st.wmLoading,
		wmErr:           st.wmErr,
		wmLoaded:        st.wmLoaded,
		pendingCount:    st.pendingCount,
	}
}

// renderMemoryModal 在根层挂载记忆面板（680×600，居中卡片）。外层用 DialogBase，避免卡片外多一圈黑边。
func renderMemoryModal(c *ui.Context, s *chatState) {
	st := getMemoryPanelState(s)
	if st == nil {
		return
	}
	memoryPanelMu.Lock()
	open := st.open
	loadedPath := st.projectPath
	tab := st.tab
	emptyQuery := strings.TrimSpace(st.searchQuery) == ""
	memoryPanelMu.Unlock()
	if !open {
		modalDragReset(modalDragMemoryPanel)
		return
	}
	// 面板可能在项目列表异步加载完成前打开：路径就绪后补一次加载，避免一直停在空态。
	if loadedPath == "" {
		if path := s.getSelectedProjectPath(); path != "" {
			s.reloadMemoryProposals()
			if tab == memoryTabSearch && emptyQuery {
				s.reloadAllMemories()
			}
		}
	}

	windowWidth, windowHeight := c.Size()
	width, height := modalResizeSize(modalDragMemoryPanel, min(MemoryPanelWidth, windowWidth-80), min(MemoryPanelHeight, windowHeight-80), min(360, max(0, windowWidth-modalDragPanelInset)), min(240, max(0, windowHeight-modalDragPanelInset)), windowWidth, windowHeight)

	Sheet(c, SheetProps{Key: modalDragMemoryPanel, CardKey: "memory-modal-card", Label: "memory-modal-card", Open: &open, Width: width, Height: height}, func() {
		renderMemoryHeader(c, s)
		renderMemoryTabs(c, s)
		renderMemoryBody(c, s)
		modalResizeGrips(c, modalDragMemoryPanel, width, height)
	}).Clip()
	if !open {
		modalDragReset(modalDragMemoryPanel)
		s.closeMemoryPanel()
	}
}

// renderMemoryHeader 渲染头部（56 高）：图标块、标题与副标题、「完成」。
func renderMemoryHeader(c *ui.Context, s *chatState) {
	snap := snapshotMemoryPanel(s)
	modalDragHandle(c, modalDragMemoryPanel, ui.Row(c.Key("memory-modal-header")).
		Height(panelHeaderHeight).
		FillWidth().
		Padding(0, memoryModalPadding).
		Gap(Space4).
		AlignItems(ui.Center).
		BorderWidth(0, 0, Hairline, 0).
		BorderColor(ThemeBorder(c)).
		Children(func() {
			ui.Row(c.Key("memory-header-icon")).
				Size(ControlLG, ControlLG).
				Radius(RadiusMD).
				Center().
				Background(ThemeAccent(c).Alpha(0.18)).
				Children(func() {
					ui.Icon(c, IconBrain()).Size(IconMD, IconMD).TextColor(ThemeAccent(c))
				})

			ui.Column(c.Key("memory-header-titles")).
				Justify(ui.Center).
				Children(func() {
					ui.Text(c, locale.T("sideMemoryTitle")).
						FontSize(uiFont(TypeProse)).
						FontWeight(600).
						TextColor(ThemePrimaryText(c))
				})

			ui.Spacer(c)

			Button(c.Key("memory-refresh-btn"), ButtonOpts{
				Icon: IconRefreshCw(),
				Text: locale.T("sideFileRefresh"),
				OnClick: func() {
					s.reloadMemoryProposals()
					s.refreshPendingMemoryCount(true)
					if snap.tab == memoryTabSearch {
						if strings.TrimSpace(snap.searchQuery) != "" {
							s.searchMemories()
						} else {
							s.reloadAllMemories()
						}
					} else if snap.tab == memoryTabWorking {
						s.reloadWorkingMemory()
					}
				},
				Variant: ButtonSecondary,
			})

			Button(c.Key("memory-done-btn"), ButtonOpts{
				Text:    locale.T("commonDone"),
				Variant: ButtonPrimary,
				OnClick: func() { s.closeMemoryPanel() },
			})
		}))
}

// renderMemoryTabs 渲染三个标签页：待审、全部记忆、Working Memory。
func renderMemoryTabs(c *ui.Context, s *chatState) {
	snap := snapshotMemoryPanel(s)
	allCount := 0
	if snap.allLoaded && !snap.allLoading {
		allCount = len(snap.allMemories)
	}
	ui.Row(c.Key("memory-modal-tabs")).
		FillWidth().
		Padding(Space3, memoryModalPadding).
		Gap(Space2).
		AlignItems(ui.Center).
		BorderWidth(0, 0, Hairline, 0).
		BorderColor(ThemeBorder(c)).
		Children(func() {
			renderMemoryTabButton(c, s, memoryTabPending, locale.T("sideMemoryTabPending"), snap.tab == memoryTabPending, snap.pendingCount)
			renderMemoryTabButton(c, s, memoryTabSearch, locale.T("sideMemoryTabAll"), snap.tab == memoryTabSearch, allCount)
			if snap.backend != "local" {
				renderMemoryTabButton(c, s, memoryTabWorking, "Working Memory", snap.tab == memoryTabWorking, 0)
			}
			ui.Spacer(c)
			ui.Text(c, snap.projectPath).
				FontSize(uiFont(TypeCaption)).
				Font("monospace").
				SingleLine().
				Shrink(1).
				MinWidth(0).
				TextColor(ThemeSecondaryText(c))
		})
}

// renderMemoryTabButton 渲染单个标签页按钮，count>0 时显示数量徽标。
func renderMemoryTabButton(c *ui.Context, s *chatState, tab int, label string, active bool, count int) {
	TabButton(c, TabButtonProps{Key: "memory-tab-" + strconv.Itoa(tab), Label: label, Active: active}, func() {
		ui.Text(c, label).FontSize(uiFont(TypeFootnote)).SingleLine().TextColor(ThemePrimaryText(c))
		if count > 0 {
			tone := ToneNeutral
			if active {
				tone = ToneAccent
			}
			badgeKey := "memory-tab-count-" + strconv.Itoa(tab)
			if tab == memoryTabPending {
				badgeKey = "memory-pending-count"
			}
			Badge(c, badgeKey, strconv.Itoa(count), tone)
		}
	}).Height(memoryTabHeight).Gap(Space2).AlignItems(ui.Center).OnClick(func() { s.switchMemoryTab(tab) })
}

// renderMemoryBody 渲染当前标签页内容。
func renderMemoryBody(c *ui.Context, s *chatState) {
	snap := snapshotMemoryPanel(s)
	switch snap.tab {
	case memoryTabSearch:
		renderMemorySearchTab(c, s, snap)
	case memoryTabWorking:
		renderMemoryWorkingTab(c, s, snap)
	default:
		renderMemoryPendingTab(c, s, snap)
	}
}

// renderMemoryErrorBanner 渲染红色错误条，带「忽略」。
func renderMemoryErrorBanner(c *ui.Context, s *chatState, key, msg string) {
	Banner(c, BannerProps{
		Key:      "memory-error-banner-" + key,
		Tone:     ToneDanger,
		Text:     msg,
		Action:   locale.T("sideMemoryDismiss"),
		OnAction: func() { s.dismissMemoryPanelError() },
	})
}

// renderMemoryPendingTab 渲染待审页：提议列表与底部「新建记忆」。
func renderMemoryPendingTab(c *ui.Context, s *chatState, snap memoryPanelSnapshot) {
	ms := getMemoryPanelState(s)
	if ms != nil && takeMemoryListReset(ms, false) {
		ms.pendingList = ui.ListState{}
	}
	ui.Column(c.Key("memory-pending-view")).Grow(1).MinHeight(0).FillWidth().Children(func() {
		if snap.err != "" && !snap.creating {
			renderMemoryErrorBanner(c, s, "panel", snap.err)
		}

		if len(snap.proposals) == 0 {
			ui.Column(c.Key("memory-pending-empty")).
				Grow(1).
				FillWidth().
				Justify(ui.Center).
				AlignItems(ui.Center).
				Gap(Space3).
				Children(func() {
					if snap.loading {
						LoadingIndicator(c, "memory-pending-loading", "", IconMD)
						return
					}
					EmptyState(c, EmptyStateProps{Icon: IconBrain(), Title: locale.T("sideMemoryNoPendingTitle"), Description: locale.T("sideMemoryNoPendingDesc")})
				})
		} else if ms != nil {
			ms.pendingList.Key = func(i int) any { return snap.proposals[i].ID }
			ui.List(c.Key("memory-pending-list"), &ms.pendingList, len(snap.proposals), func(i int) {
				renderMemoryProposalCard(c, s, snap, snap.proposals[i])
			}).
				Grow(1).
				MinHeight(0).
				FillWidth().
				Gap(Space3).
				Padding(memoryModalPadding)
		}

		ui.Row(c.Key("memory-pending-footer")).
			FillWidth().
			Padding(Space3, memoryModalPadding).
			Gap(Space3).
			AlignItems(ui.Center).
			BorderWidth(Hairline, 0, 0, 0).
			BorderColor(ThemeBorder(c)).
			Children(func() {
				ui.Text(c, locale.T("sideMemoryPendingCount", "count", len(snap.proposals))).
					FontSize(uiFont(TypeCaption)).
					TextColor(ThemeSecondaryText(c))
				ui.Spacer(c)
				if snap.backend != "local" {
					distillText := locale.T("sideMemoryDistillThread")
					if snap.distilling {
						distillText = locale.T("sideMemoryDistilling")
					}
					Button(c.Key("memory-distill-btn"), ButtonOpts{
						Icon:     IconSparkles(),
						Text:     distillText,
						Disabled: !snap.hasThread || snap.distilling,
						OnClick:  func() { s.distillCurrentThread() },
						Variant:  ButtonSecondary,
					})
				}
				Button(c.Key("memory-new-btn"), ButtonOpts{
					Icon:    IconPlus(),
					Text:    locale.T("sideMemoryNew"),
					Variant: ButtonPrimary,
					OnClick: func() { s.requestCreateMemoryProposal() },
				})
			})
	})

	if snap.creating {
		renderMemoryCreateDialog(c, s, snap)
	}
}

// memoryUnitTypeOptions 是编辑区可选的固定记忆类型，顺序即展示顺序。
var memoryUnitTypeOptions = []string{"fact", "preference", "decision", "plan", "procedure", "learning", "context", "event"}

// renderMemoryProposalCard 渲染一张提议卡片：标题、类型、重要度、来源、线程、
// 内容摘要（展开后编辑标题/内容/类型/重要度）、错误条，以及写入空间与「接受并写入」「拒绝」。
func renderMemoryProposalCard(c *ui.Context, s *chatState, snap memoryPanelSnapshot, p MemoryProposal) {
	expanded := snap.expanded == p.ID
	busy := snap.busyID == p.ID
	ui.Column(c.Key("memory-proposal-card-" + p.ID)).
		FillWidth().
		Padding(Space4).
		Gap(Space3).
		Radius(RadiusMD).
		Background(ThemeOverlay(c, 0.22)).
		Children(func() {
			// 标题独占一行，点击展开编辑；长标题最多两行，不与元信息、按钮抢宽度。
			ui.Row(c.Key("memory-proposal-header-" + p.ID)).
				FillWidth().
				Gap(Space3).
				AlignItems(ui.Start).
				Children(func() {
					contextBaseButton(c, "memory-proposal-toggle-"+p.ID, p.Title).
						FillWidth().
						Grow(1).
						Shrink(1).
						MinWidth(0).
						OnClick(func() { s.toggleMemoryProposalExpand(p.ID) }).
						Children(func() {
							ui.Icon(c, IconBrain()).Size(IconSM, IconSM).Shrink(0).TextColor(ThemeAccent(c))
							ui.Text(c, p.Title).
								FontSize(uiFont(TypeFootnote)).
								FontWeight(600).
								MaxLines(2).
								Grow(1).
								Shrink(1).
								MinWidth(0).
								TextColor(ThemePrimaryText(c))
						})
				})

			// 元信息允许换行，窄面板下收缩为多行而不是溢出卡片。
			ui.Row(c.Key("memory-proposal-meta-" + p.ID)).
				FillWidth().
				Wrap().
				Gap(Space2).
				GapY(Space1).
				AlignItems(ui.Center).
				Children(func() {
					memoryChip(c, memoryUnitTypeLabel(p.UnitType))
					memoryChip(c, locale.T("sideMemoryImportanceValue", "value", formatImportance(p.Importance)))
					memoryChip(c, memorySourceLabel(p.Source))
					threadText, threadLabel := memoryThreadChip(p.ThreadID)
					memoryChipLabel(c, threadText, threadLabel)
					if p.TargetMemoryID != "" {
						memoryChip(c, locale.T("sideMemoryOverwriteBadge"))
					}
				})

			if p.Error != "" {
				Banner(c, BannerProps{
					Key:  "memory-proposal-error-" + p.ID,
					Tone: ToneDanger,
					Text: p.Error,
				})
			}

			motionUnfoldBody(c, "memory-proposal-editor-unfold-"+p.ID, expanded, func() {
				ui.Column(c.Key("memory-proposal-editor-wrap-" + p.ID)).FillWidth().Gap(Space3).Children(func() {
					title := snap.editTitle
					content := snap.editContent
					unit := strings.TrimSpace(snap.editUnitType)
					importance := snap.editImportance
					contentRunes := utf8.RuneCountInString(content)
					ui.Column(c.Key("memory-proposal-editor-" + p.ID)).FillWidth().Gap(Space3).Children(func() {
						// 已选合并目标时提醒：接受会用当前草稿覆盖已有记忆。
						if p.TargetMemoryID != "" {
							Banner(c, BannerProps{
								Key:  "memory-edit-target-hint-" + p.ID,
								Tone: ToneWarning,
								Text: locale.T("sideMemoryOverwriteHint"),
							})
						}
						ui.TextInput(c.Key("memory-edit-title-"+p.ID), &title).
							Label(locale.T("sideMemoryFieldTitle")).
							FillWidth().
							OnChange(func() { s.setMemoryEdit("title", title) })
						ui.TextArea(c.Key("memory-edit-content-"+p.ID), &content).
							Label(locale.T("sideMemoryFieldContent")).
							Height(memoryEditTextAreaHeight).
							FillWidth().
							FontSize(uiFont(TypeFootnote)).
							Font("monospace").
							LineHeight(1.4).
							TextColor(ThemePrimaryText(c)).
							OnChange(func() { s.setMemoryEdit("content", content) })
						ui.Row(c.Key("memory-edit-count-" + p.ID)).
							FillWidth().
							Wrap().
							Gap(Space3).
							GapY(Space1).
							AlignItems(ui.Center).
							Children(func() {
								countColor := ThemeSecondaryText(c)
								if contentRunes > 600 {
									countColor = ThemeWarning(c)
								}
								ui.Text(c, locale.T("sideMemoryCharCount", "count", contentRunes)).
									FontSize(uiFont(TypeCaption)).
									TextColor(countColor)
								if contentRunes > 600 {
									ui.Text(c, locale.T("sideMemoryCharLimitHint")).
										FontSize(uiFont(TypeCaption)).
										TextColor(ThemeWarning(c))
								}
								ui.Spacer(c).Grow(1).Shrink(1).MinWidth(0)
								if snap.condensing {
									LoadingIndicator(c, nil, "", IconSM)
								}
								condenseText := locale.T("sideMemoryAICondense")
								if p.TargetMemoryID != "" {
									condenseText = locale.T("sideMemoryAIMergeCondense")
								}
								Button(c.Key("memory-edit-condense-"+p.ID), ButtonOpts{
									Text:     condenseText,
									Size:     ControlXS,
									Disabled: snap.condensing || busy,
									OnClick:  func() { s.condenseMemoryDraft() },
									Variant:  ButtonSecondary,
								}).Shrink(0)
								if snap.condenseErr != "" {
									ui.Text(c, snap.condenseErr).FontSize(uiFont(TypeCaption)).TextColor(ThemeDanger(c))
								}
							})
						ui.Column(c.Key("memory-edit-unit-" + p.ID)).FillWidth().Gap(Space2).Children(func() {
							ui.Text(c, locale.T("sideMemoryFieldType")).FontSize(uiFont(TypeCaption)).TextColor(ThemeSecondaryText(c))
							ui.Row(c.Key("memory-edit-unit-options-" + p.ID)).
								FillWidth().
								Wrap().
								Gap(Space2).
								GapY(Space2).
								AlignItems(ui.Center).
								Children(func() {
									for _, option := range memoryUnitTypeOptions {
										unitOption := option
										variant := ButtonSecondary
										if unitOption == unit {
											variant = ButtonPrimary
										}
										Button(c.Key("memory-edit-unit-"+p.ID+"-"+unitOption), ButtonOpts{
											Text:     memoryUnitTypeLabel(unitOption),
											Variant:  variant,
											Size:     ControlXS,
											Disabled: busy,
											OnClick: func() {
												s.setMemoryEdit("unit", unitOption)
												s.invalidate()
											},
										}).Shrink(0)
									}
								})
						})
						if len(p.Labels) > 0 {
							ui.Row(c.Key("memory-edit-labels-" + p.ID)).
								FillWidth().
								Wrap().
								Gap(Space2).
								GapY(Space1).
								AlignItems(ui.Center).
								Children(func() {
									ui.Text(c, locale.T("sideMemoryFieldTags")).FontSize(uiFont(TypeCaption)).TextColor(ThemeSecondaryText(c))
									for _, label := range p.Labels {
										memoryChip(c, label)
									}
								})
						}
						ui.Row(c.Key("memory-edit-actions-" + p.ID)).
							FillWidth().
							Wrap().
							Gap(Space3).
							GapY(Space2).
							AlignItems(ui.Center).
							Children(func() {
								ui.TextInput(c.Key("memory-edit-importance-"+p.ID), &importance).
									Label(locale.T("sideMemoryImportanceLabel")).
									Placeholder("0.5").
									Width(140).
									Shrink(0).
									OnChange(func() { s.setMemoryEdit("importance", importance) })
								ui.Spacer(c).Grow(1).Shrink(1).MinWidth(0)
								Button(c.Key("memory-edit-save-"+p.ID), ButtonOpts{
									Text:     locale.T("sideMemorySaveEdits"),
									Variant:  ButtonPrimary,
									Disabled: busy,
									OnClick:  func() { s.saveMemoryProposalEdits() },
								}).Shrink(0)
								Button(c.Key("memory-edit-collapse-"+p.ID), ButtonOpts{
									Text:    locale.T("sideSidebarCollapse"),
									OnClick: func() { s.toggleMemoryProposalExpand(p.ID) },
									Variant: ButtonSecondary,
								}).Shrink(0)
							})
					})
					// 相似记忆区块放在编辑区下方，供一键设为合并目标。
					renderMemorySimilarBlock(c, s, snap, p, busy)
				})
			})
			if !expanded {
				contextBaseButton(c, "memory-proposal-summary-"+p.ID, locale.T("sideMemoryExpandEdit", "title", p.Title)).
					FillWidth().
					AlignItems(ui.Start).
					OnClick(func() { s.toggleMemoryProposalExpand(p.ID) }).
					Children(func() {
						ui.Text(c, p.Content).
							FontSize(uiFont(TypeCaption)).
							Font("monospace").
							MaxLines(2).
							FillWidth().
							TextColor(ThemeSecondaryText(c))
					})
			}

			// 写入空间与操作按钮单独一行：左侧两个选项始终可见，右侧按钮不收缩。
			ui.Row(c.Key("memory-proposal-actions-" + p.ID)).
				FillWidth().
				Wrap().
				Gap(Space2).
				GapY(Space2).
				AlignItems(ui.Center).
				Children(func() {
					if p.TargetMemoryID == "" {
						ui.Text(c, locale.T("sideMemoryWriteTo")).FontSize(uiFont(TypeCaption)).Shrink(0).TextColor(ThemeSecondaryText(c))
						renderMemoryScopeOption(c, s, p, memoryScopeProject, locale.T("sideMemoryScopeProject"), busy)
						renderMemoryScopeOption(c, s, p, memoryScopeGlobal, locale.T("sideMemoryScopeGlobal"), busy)
					}
					ui.Spacer(c).Grow(1).Shrink(1).MinWidth(0)

					editText := locale.T("sideMemoryViewEdit")
					if expanded {
						editText = locale.T("sideSidebarCollapse")
					}
					Button(c.Key("memory-proposal-edit-"+p.ID), ButtonOpts{
						Text:    editText,
						OnClick: func() { s.toggleMemoryProposalExpand(p.ID) },
						Variant: ButtonSecondary,
					}).Shrink(0)
					if busy {
						LoadingIndicator(c, nil, "", IconSM)
					}
					Button(c.Key("memory-proposal-reject-"+p.ID), ButtonOpts{
						Icon:     IconX(),
						Text:     locale.T("sideMemoryReject"),
						Variant:  ButtonDanger,
						Disabled: busy,
						OnClick:  func() { s.rejectMemoryProposal(p.ID) },
					}).Shrink(0)
					Button(c.Key("memory-proposal-accept-"+p.ID), ButtonOpts{
						Icon:     IconCheck(),
						Text:     locale.T("sideMemoryAcceptWrite"),
						Variant:  ButtonPrimary,
						Disabled: busy,
						OnClick:  func() { s.acceptMemoryProposal(p.ID) },
					}).Shrink(0)
				})
		})
}

// renderMemorySimilarBlock 渲染「相似的已有记忆」：加载中显示 spinner，无结果显示空态，
// 否则逐条列出标题、内容前两行与类型，并在右侧提供设为/取消合并目标的按钮。
func renderMemorySimilarBlock(c *ui.Context, s *chatState, snap memoryPanelSnapshot, p MemoryProposal, busy bool) {
	if snap.similarFor != p.ID {
		return
	}
	ui.Column(c.Key("memory-similar-" + p.ID)).FillWidth().Gap(Space2).Children(func() {
		ui.Text(c, locale.T("sideMemorySimilarTitle")).FontSize(uiFont(TypeCaption)).FontWeight(600).TextColor(ThemeSecondaryText(c))
		switch {
		case snap.similarLoading:
			ui.Row(c.Key("memory-similar-loading-" + p.ID)).
				FillWidth().
				Gap(Space2).
				AlignItems(ui.Center).
				Children(func() {
					LoadingIndicator(c, nil, locale.T("sideMemorySearchingSimilar"), IconSM).Grow(1).Shrink(1).MinWidth(0)
				})
		case snap.similarErr != "":
			ui.Text(c, snap.similarErr).FontSize(uiFont(TypeCaption)).FillWidth().TextColor(ThemeDanger(c))
		case len(snap.similarItems) == 0:
			ui.Text(c, locale.T("sideMemoryNoSimilar")).FontSize(uiFont(TypeCaption)).FillWidth().TextColor(ThemeSecondaryText(c))
		default:
			for _, item := range snap.similarItems {
				renderMemorySimilarItem(c, s, p, item, busy)
			}
		}
	})
}

// renderMemorySimilarItem 渲染一条相似记忆；已选为合并目标时改为 accent 文字加「取消合并」。
func renderMemorySimilarItem(c *ui.Context, s *chatState, p MemoryProposal, item MemoryItem, busy bool) {
	selected := p.TargetMemoryID != "" && p.TargetMemoryID == item.ID
	ui.Row(c.Key("memory-similar-item-"+p.ID+"-"+item.ID)).
		FillWidth().
		Padding(Space2, Space3).
		Gap(Space3).
		AlignItems(ui.Start).
		Radius(RadiusSM).
		Background(ThemeOverlay(c, 0.16)).
		Children(func() {
			ui.Column(c.Key("memory-similar-body-" + p.ID + "-" + item.ID)).
				Grow(1).
				Shrink(1).
				MinWidth(0).
				Gap(Space1).
				Children(func() {
					ui.Text(c, item.Title).
						FontSize(uiFont(TypeCaption)).
						FontWeight(600).
						SingleLine().
						FillWidth().
						Shrink(1).
						MinWidth(0).
						TextColor(ThemePrimaryText(c))
					ui.Text(c, item.Content).
						FontSize(uiFont(TypeCaption)).
						Font("monospace").
						MaxLines(2).
						FillWidth().
						Shrink(1).
						MinWidth(0).
						TextColor(ThemeSecondaryText(c))
					ui.Row(c.Key("memory-similar-meta-" + p.ID + "-" + item.ID)).
						FillWidth().
						Wrap().
						Gap(Space2).
						GapY(Space1).
						AlignItems(ui.Center).
						Children(func() {
							memoryChip(c, memoryUnitTypeLabel(item.UnitType))
						})
				})
			ui.Column(c.Key("memory-similar-action-" + p.ID + "-" + item.ID)).
				Shrink(0).
				Gap(Space1).
				AlignItems(ui.End).
				Children(func() {
					if selected {
						ui.Text(c, locale.T("sideMemorySelectedMergeTarget")).
							FontSize(uiFont(TypeCaption)).
							SingleLine().
							Shrink(0).
							TextColor(ThemeAccent(c))
						Button(c.Key("memory-similar-clear-"+p.ID+"-"+item.ID), ButtonOpts{
							Text:     locale.T("sideMemoryCancelMerge"),
							Size:     ControlSM,
							Disabled: busy,
							OnClick:  func() { s.setMemoryProposalTarget(p.ID, "") },
							Variant:  ButtonSecondary,
						}).Shrink(0)
						return
					}
					Button(c.Key("memory-similar-target-"+p.ID+"-"+item.ID), ButtonOpts{
						Text:     locale.T("sideMemoryMergeIntoThis"),
						Size:     ControlSM,
						Disabled: busy,
						OnClick:  func() { s.setMemoryProposalTarget(p.ID, item.ID) },
						Variant:  ButtonSecondary,
					}).Shrink(0)
				})
		})
}

// renderMemoryScopeOption 渲染写入空间的单个选项：选中项用主色高亮，点击未选中项才切换。
func renderMemoryScopeOption(c *ui.Context, s *chatState, p MemoryProposal, scope, text string, busy bool) {
	selected := (p.Scope == memoryScopeGlobal) == (scope == memoryScopeGlobal)
	variant := ButtonSecondary
	if selected {
		variant = ButtonPrimary
	}
	props := ButtonOpts{
		Text:     text,
		Label:    text,
		Variant:  variant,
		Size:     ControlSM,
		Disabled: busy,
	}
	if !selected {
		props.OnClick = func() { s.toggleMemoryProposalScope(p.ID) }
	}
	Button(c.Key("memory-proposal-scope-"+scope+"-"+p.ID), props).Shrink(0)
}

// memoryChip 渲染一枚只读元信息徽标。
func memoryChip(c *ui.Context, text string) {
	memoryChipLabel(c, text, text)
}

// memoryChipLabel 渲染徽标，并单独指定悬停/无障碍名称（用于完整线程 ID 等）。
func memoryChipLabel(c *ui.Context, text, label string) {
	chip := Badge(c, nil, text, ToneNeutral)
	if label != "" {
		chip.Label(label)
	}
}

// memoryUnitTypeLabel 把记忆类型转成中文标签（未识别的类型原样显示）。
func memoryUnitTypeLabel(unit string) string {
	switch strings.TrimSpace(unit) {
	case "fact":
		return locale.T("sideMemoryUnitFact")
	case "insight":
		return locale.T("sideMemoryUnitInsight")
	case "preference":
		return locale.T("sideMemoryUnitPreference")
	case "decision":
		return locale.T("sideMemoryUnitDecision")
	case "plan":
		return locale.T("sideMemoryUnitPlan")
	case "procedure":
		return locale.T("sideMemoryUnitProcedure")
	case "learning":
		return locale.T("sideMemoryUnitLearning")
	case "context":
		return locale.T("sideMemoryUnitContext")
	case "event":
		return locale.T("sideMemoryUnitEvent")
	case "digest":
		return locale.T("sideMemoryUnitSummary")
	case "":
		return locale.T("sideMemoryUnitUncategorized")
	default:
		return unit
	}
}

// memorySourceLabel 把提议来源转成中文标签。
func memorySourceLabel(source string) string {
	switch strings.TrimSpace(source) {
	case "agent":
		return locale.T("sideMemorySourceAgent")
	case "user":
		return locale.T("sideMemorySourceUser")
	case "distill":
		return locale.T("sideMemorySourceDistill")
	case "inbox-migration":
		return locale.T("sideMemorySourceMigration")
	case "":
		return locale.T("sideMemorySourceUnknown")
	default:
		return source
	}
}

// memoryThreadChip 返回线程徽标的短文案与完整名称：列表只显示 ID 前 8 位，完整 ID 放进 Label。
func memoryThreadChip(threadID string) (text, label string) {
	id := strings.TrimSpace(threadID)
	if id == "" {
		msg := locale.T("sideMemoryNoThread")
		return msg, msg
	}
	runes := []rune(id)
	if len(runes) <= 8 {
		msg := locale.T("sideMemoryThreadID", "id", id)
		return msg, msg
	}
	return locale.T("sideMemoryThreadID", "id", string(runes[:8])), locale.T("sideMemoryThreadID", "id", id)
}

// renderMemoryCreateDialog 渲染「新建记忆」表单（来源记为用户，仍需接受后才写入）。
func renderMemoryCreateDialog(c *ui.Context, s *chatState, snap memoryPanelSnapshot) {
	title := snap.newTitle
	content := snap.newContent
	unit := snap.newUnitType
	winW, winH := c.Size()
	width, height := modalResizeSize(modalDragMemoryCreate, 480, 450, min(360, max(0, winW-modalDragPanelInset)), min(240, max(0, winH-modalDragPanelInset)), winW, winH)
	open := true
	Sheet(c, SheetProps{Key: modalDragMemoryCreate, CardKey: "memory-create-card", Label: "memory-create-card", Open: &open, Width: width, Height: height}, func() {
		ui.Column(c).
			FillWidth().Grow(1).
			Padding(Space5).
			Gap(Space4).
			Children(func() {
				modalDragHandle(c, modalDragMemoryCreate, ui.Row(c.Key("memory-create-title-row")).FillWidth().Children(func() {
					ui.Text(c, locale.T("sideMemoryNew")).FontSize(uiFont(TypeTitle)).FontWeight(600).TextColor(ThemePrimaryText(c))
				}))
				TextField(c, TextFieldProps{Key: "memory-new-title", Value: &title, Label: locale.T("sideMemoryFieldTitle"), Placeholder: locale.T("sideMemoryNewTitlePlaceholder"), FillWidth: true, AutoFocus: true, OnChange: func(value string) { s.setMemoryNewField("title", value) }})
				ui.TextArea(c.Key("memory-new-content"), &content).
					Label(locale.T("sideMemoryFieldContent")).
					Height(max(40, height-330)).
					FillWidth().
					FontSize(uiFont(TypeFootnote)).
					Font("monospace").
					LineHeight(1.4).
					TextColor(ThemePrimaryText(c)).
					OnChange(func() { s.setMemoryNewField("content", content) })
				TextField(c, TextFieldProps{Key: "memory-new-unit", Value: &unit, Label: locale.T("sideMemoryFieldType"), Placeholder: "fact / insight / preference", FillWidth: true, OnChange: func(value string) { s.setMemoryNewField("unit", value) }})
				if snap.err != "" {
					ui.Text(c, snap.err).FontSize(uiFont(TypeFootnote)).TextColor(ThemeDanger(c)).FillWidth()
				}
				FormActions(c, "memory-create-actions", func() {
					Button(c.Key("memory-create-cancel-btn"), ButtonOpts{
						Text: locale.T("commonCancel"),
						OnClick: func() {
							modalDragReset(modalDragMemoryCreate)
							s.cancelCreateMemoryProposal()
						},
						Variant: ButtonSecondary,
					})
					Button(c.Key("memory-create-confirm-btn"), ButtonOpts{
						Text:    locale.T("sideMemoryAddToPending"),
						Variant: ButtonPrimary,
						OnClick: func() {
							modalDragReset(modalDragMemoryCreate)
							s.createMemoryProposal()
						},
					})
				})
				modalResizeGrips(c, modalDragMemoryCreate, width, height)
			})
	})
	if !open {
		modalDragReset(modalDragMemoryCreate)
		s.cancelCreateMemoryProposal()
	}
}

// renderMemorySearchTab 渲染全部记忆/搜索页：搜索框、导出按钮与列表（查询为空时按创建时间倒序列出全部记忆）。
func renderMemorySearchTab(c *ui.Context, s *chatState, snap memoryPanelSnapshot) {
	ms := getMemoryPanelState(s)
	if ms != nil && takeMemoryListReset(ms, true) {
		ms.searchList = ui.ListState{}
	}
	query := snap.searchQuery
	ui.Column(c.Key("memory-search-view")).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Row(c.Key("memory-search-bar")).
			FillWidth().
			Padding(Space3, memoryModalPadding).
			Gap(Space3).
			AlignItems(ui.Center).
			Children(func() {
				SearchField(c, TextFieldProps{
					Key:         "memory-search-input",
					Value:       &query,
					Label:       locale.T("sideMemorySearchLabel"),
					Placeholder: locale.T("sideMemorySearchPlaceholder"),
					Clearable:   true,
					ClearLabel:  locale.T("sideFileClearShort"),
					Grow:        true,
					OnChange:    func(value string) { s.editMemorySearchQuery(value) },
					OnSubmit:    func(string) { s.searchMemories() },
				})
				Button(c.Key("memory-search-btn"), ButtonOpts{
					Icon:    IconSearch(),
					Text:    locale.T("commonSearch"),
					Label:   locale.T("sideMemoryRunSearch"),
					Variant: ButtonSecondary,
					OnClick: func() { s.searchMemories() },
				})
				exportText := locale.T("sideMemoryExport")
				if snap.exporting {
					exportText = locale.T("sideMemoryExporting")
				}
				Button(c.Key("memory-search-export-btn"), ButtonOpts{
					Icon:     IconFile(),
					Text:     exportText,
					Label:    locale.T("sideMemoryExportTitle"),
					Disabled: snap.exporting,
					OnClick:  func() { s.exportMemories() },
					Variant:  ButtonSecondary,
				}).Shrink(0)
			})

		errMsg := snap.allErr
		if snap.searched {
			errMsg = snap.searchErr
		}
		if errMsg != "" {
			renderMemoryErrorBanner(c, s, "search", errMsg)
		}

		if snap.searchNotice != "" {
			ui.Row(c.Key("memory-search-notice")).
				FillWidth().
				Padding(Space2, memoryModalPadding).
				Gap(Space3).
				AlignItems(ui.Center).
				Children(func() {
					ui.Icon(c, IconCheck()).Size(IconSM, IconSM).Shrink(0).TextColor(ThemeAccent(c))
					ui.Text(c, snap.searchNotice).
						FontSize(uiFont(TypeCaption)).
						Grow(1).
						Shrink(1).
						MinWidth(0).
						TextColor(ThemeSecondaryText(c))
				})
		}

		isLoading := snap.allLoading
		loadingText := locale.T("sideMemoryLoadingList")
		if snap.searched {
			isLoading = snap.searchLoading
			loadingText = locale.T("sideMemorySearchingList")
		}
		if isLoading {
			ui.Column(c.Key("memory-search-loading")).
				Grow(1).
				FillWidth().
				Justify(ui.Center).
				AlignItems(ui.Center).
				Gap(Space3).
				Children(func() {
					LoadingIndicator(c, "memory-search-spinner", loadingText, IconMD)
				})
			return
		}

		items := snap.allMemories
		if snap.searched {
			items = snap.searchResults
		}

		if len(items) == 0 {
			ui.Column(c.Key("memory-search-empty")).
				Grow(1).
				FillWidth().
				Justify(ui.Center).
				AlignItems(ui.Center).
				Gap(Space3).
				Children(func() {
					EmptyState(c, EmptyStateProps{Icon: IconSearch(), Title: memorySearchEmptyTitle(snap), Description: memorySearchEmptyDesc(snap)})
				})
			return
		}

		if ms == nil {
			return
		}
		countText := locale.T("sideMemoryTotalCount", "count", len(items))
		if snap.searched {
			countText = locale.T("sideMemoryMatchedCount", "count", len(items))
		}
		ui.Row(c.Key("memory-search-count")).
			FillWidth().
			Padding(Space2, memoryModalPadding, 0, memoryModalPadding).
			Children(func() {
				ui.Text(c, countText).FontSize(uiFont(TypeCaption)).TextColor(ThemeSecondaryText(c))
			})
		ms.searchList.Key = func(i int) any { return items[i].ID }
		ui.List(c.Key("memory-search-list"), &ms.searchList, len(items), func(i int) {
			renderMemoryItemCard(c, s, snap, items[i])
		}).
			Grow(1).
			MinHeight(0).
			FillWidth().
			Gap(Space3).
			Padding(memoryModalPadding)
	})
}

// memorySearchEmptyTitle 按是否已搜索给出空态标题。
func memorySearchEmptyTitle(snap memoryPanelSnapshot) string {
	if snap.searched {
		return locale.T("sideMemorySearchEmptyTitle")
	}
	return locale.T("sideMemoryProjectEmptyTitle")
}

// memorySearchEmptyDesc 按是否已搜索与后端类型给出空态说明。
func memorySearchEmptyDesc(snap memoryPanelSnapshot) string {
	if snap.searched {
		return locale.T("sideMemorySearchEmptyDesc")
	}
	if snap.backend == "local" {
		return locale.T("sideMemoryLocalEmptyDesc")
	}
	return locale.T("sideMemoryRemoteEmptyDesc")
}

// renderMemoryItemCard 渲染一条记忆卡片：标题、元信息与两行正文预览，支持两步确认「忘掉」。
func renderMemoryItemCard(c *ui.Context, s *chatState, snap memoryPanelSnapshot, item MemoryItem) {
	confirming := snap.forgetConfirmID == item.ID
	forgetting := snap.forgettingID == item.ID
	forgetText := locale.T("sideMemoryForget")
	if confirming {
		forgetText = locale.T("sideMemoryConfirmForget")
	}
	ui.Column(c.Key("memory-item-card-" + item.ID)).
		FillWidth().
		Padding(Space4).
		Gap(Space2).
		Radius(RadiusMD).
		Background(ThemeOverlay(c, 0.22)).
		Children(func() {
			ui.Row(c.Key("memory-item-header-" + item.ID)).
				FillWidth().
				Gap(Space3).
				AlignItems(ui.Center).
				Children(func() {
					ui.Icon(c, IconNote()).Size(IconSM, IconSM).Shrink(0).TextColor(ThemeAccent(c))
					ui.Text(c, item.Title).
						FontSize(uiFont(TypeFootnote)).
						FontWeight(600).
						SingleLine().
						Grow(1).
						Shrink(1).
						MinWidth(0).
						TextColor(ThemePrimaryText(c))
					if forgetting {
						LoadingIndicator(c, nil, "", IconSM)
					}
					if confirming {
						Button(c.Key("memory-item-forget-cancel-"+item.ID), ButtonOpts{
							Text:     locale.T("commonCancel"),
							Label:    locale.T("sideMemoryCancelForgetLabel", "title", item.Title),
							Size:     ControlSM,
							Disabled: forgetting || snap.forgettingID != "",
							OnClick:  func() { s.cancelForgetMemory() },
							Variant:  ButtonSecondary,
						}).Shrink(0)
					}
					Button(c.Key("memory-item-forget-"+item.ID), ButtonOpts{
						Icon:     IconTrash2(),
						Text:     forgetText,
						Label:    locale.T("sideMemoryForgetLabel", "title", item.Title),
						Variant:  ButtonDanger,
						Size:     ControlSM,
						Disabled: forgetting || snap.forgettingID != "",
						OnClick:  func() { s.requestForgetMemory(item.ID) },
					}).Shrink(0)
				})
			ui.Row(c.Key("memory-item-meta-" + item.ID)).
				FillWidth().
				Wrap().
				Gap(Space2).
				GapY(Space1).
				AlignItems(ui.Center).
				Children(func() {
					memoryChip(c, memoryUnitTypeLabel(item.UnitType))
					memoryChip(c, locale.T("sideMemoryImportanceValue", "value", formatImportance(item.Importance)))
					if !item.CreatedAt.IsZero() {
						ui.Text(c, item.CreatedAt.Format("2006-01-02 15:04")).
							FontSize(uiFont(TypeCaption)).
							Shrink(0).
							TextColor(ThemeSecondaryText(c))
					}
				})
			ui.Text(c, item.Content).
				FontSize(uiFont(TypeCaption)).
				Font("monospace").
				MaxLines(2).
				FillWidth().
				TextColor(ThemeSecondaryText(c))
		})
}

// renderMemoryWorkingTab 渲染 Working Memory 只读页。
func renderMemoryWorkingTab(c *ui.Context, s *chatState, snap memoryPanelSnapshot) {
	ui.Column(c.Key("memory-working-view")).Grow(1).FillWidth().Children(func() {
		ui.Row(c.Key("memory-working-hint")).
			FillWidth().
			Padding(Space3, memoryModalPadding).
			Gap(Space3).
			AlignItems(ui.Center).
			Children(func() {
				ui.Icon(c, IconSparkles()).Size(IconSM, IconSM).TextColor(ThemeAccent(c))
				ui.Text(c, locale.T("sideMemoryWorkingReadOnly")).
					FontSize(uiFont(TypeCaption)).
					TextColor(ThemeSecondaryText(c))
				ui.Spacer(c)
				Button(c.Key("memory-working-refresh-btn"), ButtonOpts{
					Icon:    IconRefreshCw(),
					Text:    locale.T("sideFileRefresh"),
					OnClick: func() { s.reloadWorkingMemory() },
					Variant: ButtonSecondary,
				})
			})

		if snap.wmErr != "" {
			renderMemoryErrorBanner(c, s, "working", snap.wmErr)
		}

		if snap.wmLoading {
			ui.Column(c.Key("memory-working-loading")).
				Grow(1).
				FillWidth().
				Justify(ui.Center).
				AlignItems(ui.Center).
				Children(func() {
					LoadingIndicator(c, nil, "", IconMD)
				})
			return
		}

		if strings.TrimSpace(snap.wmText) == "" {
			EmptyState(c, EmptyStateProps{
				Key:   "memory-working-empty",
				Icon:  IconNotebook(),
				Title: locale.T("sideMemoryWorkingEmpty"),
			}).Grow(1).FillWidth().Justify(ui.Center)
			return
		}

		ui.Scroll(c.Key("memory-working-scroll")).Grow(1).FillWidth().Padding(memoryModalPadding).Children(func() {
			markdown.View(c.Key("memory-working-markdown"), snap.wmText, &s.mdStaticOpts)
		})
	})
}
