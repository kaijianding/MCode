package mcodeui

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
	"mcode/internal/locale"
)

// fileManagerTabSnapshot 是渲染用的 tab 只读快照：渲染时不再读面板的活状态。
type fileManagerTabSnapshot struct {
	path         string
	temporary    bool
	kind         string
	binaryLocal  bool
	fileLoading  bool
	fileErr      string
	content      string
	totalSize    int64
	modTime      time.Time
	lineCount    int
	hasMore      bool
	limitReached bool
	dirty        bool
	saving       bool
	imageBmp     *ui.Bitmap
	mdPreview    bool
	svg          *ui.SVG
	svgPreview   bool
	hlFirst      int
	hlLast       int
	reveal       bool
	revealSeq    int
	git          GitChangedFile
	hasGit       bool
}

// fileManagerPanelSnapshot 是渲染用的面板快照：tab 列表、当前 tab 与拆分状态。
type fileManagerPanelSnapshot struct {
	tabs          []fileManagerTabSnapshot
	active        string
	showList      bool
	splitAnchor   string
	splitSide     string
	splitVertical bool
}

// fileManagerSnapshotLocked 在 fileManagerMu 下复制面板的 tab 与拆分状态。调用方持锁。
func fileManagerSnapshotLocked(st *fileManagerState) fileManagerPanelSnapshot {
	snap := fileManagerPanelSnapshot{
		active:        st.active,
		showList:      st.showList,
		splitAnchor:   st.splitAnchor,
		splitSide:     st.splitSide,
		splitVertical: st.splitVertical,
	}
	snap.tabs = make([]fileManagerTabSnapshot, 0, len(st.tabs))
	for _, tab := range st.tabs {
		modTime := fileManagerTabModTimeLocked(st.tree, tab.path)
		git, hasGit := fileTreeStatusLocked(st.tree, tab.path, false)
		snap.tabs = append(snap.tabs, fileManagerTabSnapshot{
			path:         tab.path,
			temporary:    tab.temporary,
			kind:         tab.kind,
			binaryLocal:  tab.binaryLocal,
			fileLoading:  tab.fileLoading,
			fileErr:      tab.fileErr,
			content:      tab.content,
			totalSize:    tab.totalSize,
			modTime:      modTime,
			lineCount:    tab.lineCount,
			hasMore:      tab.hasMore,
			limitReached: tab.limitReached,
			dirty:        tab.dirty,
			saving:       tab.saving,
			imageBmp:     tab.imageBmp,
			mdPreview:    tab.mdPreview,
			svg:          tab.svg,
			svgPreview:   tab.svgPreview,
			hlFirst:      tab.hlFirst,
			hlLast:       tab.hlLast,
			reveal:       tab.reveal,
			revealSeq:    tab.revealSeq,
			git:          git,
			hasGit:       hasGit,
		})
	}
	return snap
}

// fileManagerTabModTimeLocked 从文件树已加载的父目录子列表与条目映射中查找修改时间。
// 调用方持 fileManagerMu。
func fileManagerTabModTimeLocked(tree *fileTreeState, filePath string) time.Time {
	if tree == nil || filePath == "" {
		return time.Time{}
	}
	parent := fileManagerParentPath(filePath)
	for _, childPath := range tree.children[parent] {
		if childPath == filePath {
			return tree.entries[filePath].ModTime
		}
	}
	if entry, ok := tree.entries[filePath]; ok && !entry.IsDir {
		return entry.ModTime
	}
	return time.Time{}
}

// tabByPath 按路径取快照里的 tab。
func (snap fileManagerPanelSnapshot) tabByPath(path string) (fileManagerTabSnapshot, bool) {
	for _, tab := range snap.tabs {
		if tab.path == path {
			return tab, true
		}
	}
	return fileManagerTabSnapshot{}, false
}

// activeTab 返回当前 tab 的快照。
func (snap fileManagerPanelSnapshot) activeTab() (fileManagerTabSnapshot, bool) {
	if snap.active == "" {
		return fileManagerTabSnapshot{}, false
	}
	return snap.tabByPath(snap.active)
}

// fileManagerTabMaxWidth 是单个 tab 名的最大宽度。
const fileManagerTabMaxWidth float32 = 140

const (
	fileManagerTabDragOpacity    float32 = 0.4
	fileManagerTabDragEdgeScroll float32 = 32
	fileManagerTabInsertLineW    float32 = 2
)

type fileManagerTabDragPayload struct {
	owner *chatState
	path  string
}

func fileManagerTabMoveTransition(c *ui.Context) ui.ElementTransition {
	list := motionListItem(c)
	if reduceMotion(c) {
		return list
	}
	return motionTransition(c, ui.ElementTransition{
		Duration: list.Duration,
		Ease:     list.Ease,
		Position: true,
	})
}

func fileManagerTabInsertIndex(wrappers []ui.Element, pointerX float32) int {
	for i, w := range wrappers {
		r := w.LayoutBounds()
		if r.W <= 0 {
			continue
		}
		if pointerX < r.X+r.W/2 {
			return i
		}
	}
	return len(wrappers)
}

func fileManagerTabInsertLineX(wrappers []ui.Element, insertIdx int, scrollRect ui.Rect) float32 {
	if len(wrappers) == 0 {
		return scrollRect.X + fileManagerTabInsertLineW/2
	}
	var x float32
	switch {
	case insertIdx <= 0:
		x = wrappers[0].LayoutBounds().X
	case insertIdx >= len(wrappers):
		last := wrappers[len(wrappers)-1].LayoutBounds()
		x = last.X + last.W
	default:
		prev := wrappers[insertIdx-1].LayoutBounds()
		next := wrappers[insertIdx].LayoutBounds()
		x = (prev.X + prev.W + next.X) / 2
	}
	half := fileManagerTabInsertLineW / 2
	return min(max(x, scrollRect.X+half), scrollRect.X+scrollRect.W-half)
}

// renderFileManagerContent 渲染内容区：tab 栏与预览。窄栏导航由返回按钮切换。
func renderFileManagerContent(c *ui.Context, s *chatState, snap fileManagerPanelSnapshot, narrow, navOpen bool) {
	ui.Column(c.Key("file-manager-content")).
		FillWidth().
		FillHeight().
		MinWidth(0).
		Children(func() {
			renderFileManagerTabBar(c, s, snap, narrow, navOpen)
			renderFileManagerPanes(c, s, snap, !narrow)
		})
}

// renderFileManagerNavToggle 渲染内容头部的导航按钮：窄栏是返回文件树，
// 宽栏是展开或收起并排导航。只有图标，无障碍名称说明动作。
func renderFileManagerNavToggle(c *ui.Context, s *chatState, narrow, navOpen bool) {
	label := locale.T("sideFileBackToTree")
	icon := IconArrowLeft()
	action := func() { s.showFileManagerList() }
	if !narrow {
		if navOpen {
			label = locale.T("sideFileHideNav")
		} else {
			label = locale.T("sideFileShowNav")
		}
		icon = IconPanelLeft()
		action = func() {
			st := getFileManagerState(s)
			if st == nil {
				return
			}
			fileManagerMu.Lock()
			st.treeNavOpen = !st.treeNavOpen
			fileManagerMu.Unlock()
			s.invalidate()
		}
	}
	btn := ui.ButtonBase(c.Key("file-manager-nav-toggle")).
		Label(label).
		Tooltip(label).
		Size(ControlSM, ControlSM).
		Radius(RadiusSM).
		Center().
		Shrink(0)
	btnScale := motionPressScale(c, btn, "button-press-scale", btn.Pressed())
	btn.Scale(btnScale, btnScale)
	if btn.Hovered() {
		btn.Background(ThemeHover(c))
	}
	if btn.Clicked() {
		action()
	}
	focusRing(c, btn)
	btn.Children(func() {
		ui.Icon(c, icon).Size(IconSM, IconSM).TextColor(ThemeSecondaryText(c))
	})
}

// renderFileManagerTabBar 渲染标签栏：导航切换、可横滚标签、右侧图标动作与分栏按钮。
func renderFileManagerTabBar(c *ui.Context, s *chatState, snap fileManagerPanelSnapshot, narrow, navOpen bool) {
	st := getFileManagerState(s)
	activeTab, hasActive := snap.activeTab()
	ui.Row(c.Key("file-manager-tab-bar")).
		FillWidth().
		Height(fileManagerHeaderHeight).
		Padding(Space1, Space3).
		BorderWidth(0, 0, Hairline, 0).
		BorderColor(ThemeBorder(c)).
		AlignItems(ui.Center).
		Gap(Space1).
		Children(func() {
			renderFileManagerNavToggle(c, s, narrow, navOpen)

			// tab 多了就整行左右滑动，而不是把每个 tab 压扁。
			tabsScroll := ui.ScrollHorizontal(c.Key("file-manager-tabs-scroll")).
				Grow(1).
				Height(RowHeightCompact).
				MinWidth(0).
				ClipX()
			wrappers := make([]ui.Element, 0, len(snap.tabs))
			tabsScroll.Children(func() {
				ui.Row(c.Key("file-manager-tabs")).
					Gap(Space0).
					AlignItems(ui.Center).
					Children(func() {
						for _, tab := range snap.tabs {
							wrappers = append(wrappers, renderFileManagerTabItem(c, s, snap, tab))
						}
					})
			})
			overPayload, isOver := ui.DragOver[fileManagerTabDragPayload](tabsScroll)
			dropPayload, isDrop := ui.Drop[fileManagerTabDragPayload](tabsScroll)
			overValid := isOver && overPayload.owner == s
			dropValid := isDrop && dropPayload.owner == s
			if (overValid || dropValid) && len(wrappers) > 0 {
				localX, _, _ := tabsScroll.PointerPosition()
				pointerX, _ := tabsScroll.LocalToWindow(localX, 0)
				insertIdx := fileManagerTabInsertIndex(wrappers, pointerX)
				dragPath := overPayload.path
				if dropValid {
					dragPath = dropPayload.path
				}
				fromIdx := -1
				for i, tab := range snap.tabs {
					if tab.path == dragPath {
						fromIdx = i
						break
					}
				}
				if dropValid && fromIdx >= 0 {
					toIdx := insertIdx
					if insertIdx > fromIdx {
						toIdx = insertIdx - 1
					}
					s.moveFileManagerTab(fromIdx, toIdx)
				} else if overValid {
					if st != nil && st.tabsScroll.MaxX > 0 {
						scrollRect := tabsScroll.LayoutBounds()
						if scrollRect.W > 0 {
							edge := min(fileManagerTabDragEdgeScroll, scrollRect.W/4)
							var dx float32
							switch {
							case localX < edge && st.tabsScroll.X > 0:
								dx = -(edge - localX) / 2
							case scrollRect.W-localX < edge && st.tabsScroll.X < st.tabsScroll.MaxX:
								dx = (edge - (scrollRect.W - localX)) / 2
							}
							if dx != 0 {
								nextX := min(max(st.tabsScroll.X+dx, 0), st.tabsScroll.MaxX)
								if nextX != st.tabsScroll.X {
									st.tabsScroll.X = nextX
									c.Invalidate()
								}
							}
						}
					}
					if fromIdx >= 0 && insertIdx != fromIdx && insertIdx != fromIdx+1 {
						accent := ThemeAccent(c)
						tabsScroll.DrawOver(func(p *ui.Painter, r ui.Rect) {
							lineX := fileManagerTabInsertLineX(wrappers, insertIdx, r)
							y := r.Y + Space0
							h := max(r.H-Space0*2, 0)
							p.Fill(ui.Rect{X: lineX - fileManagerTabInsertLineW/2, Y: y, W: fileManagerTabInsertLineW, H: h}, accent, fileManagerTabInsertLineW/2)
						})
					}
				}
			}
			if st != nil {
				tabsScroll.TrackScroll(&st.tabsScroll)
			}

			if hasActive {
				renderFileManagerHeaderActions(c, s, snap, activeTab, narrow)
			}
		})
}

// fileManagerModifiedPaneKeyPrefix 返回包含未保存修改的栏位前缀，
// 确保头部保存按钮在拆分视图下定位到实际被编辑的缓冲区；都未修改时回退到第 0 栏。
func fileManagerModifiedPaneKeyPrefix(st *fileManagerState, path string) string {
	if st == nil || st.codeViews == nil {
		return "file-manager-pane-0-"
	}
	for _, prefix := range []string{"file-manager-pane-0-", "file-manager-pane-1-"} {
		if preview := st.codeViews[prefix+path]; preview != nil && preview.state != nil && preview.state.Buffer != nil && preview.state.Buffer.Modified() {
			return prefix
		}
	}
	return "file-manager-pane-0-"
}

// fileManagerActivePaneKeyPrefix 返回头部动作区应当作用于哪一栏：未拆分或窄栏固定第 0 栏，
// 拆分且两栏不同文件时按 active 对应栏位，两栏同一文件时取最近交互栏位。
func fileManagerActivePaneKeyPrefix(snap fileManagerPanelSnapshot, st *fileManagerState, narrow bool) (fileManagerTabSnapshot, string, bool) {
	if !narrow && snap.splitAnchor != "" {
		if anchor, hasAnchor := snap.tabByPath(snap.splitAnchor); hasAnchor {
			side, hasSide := snap.tabByPath(snap.splitSide)
			if hasSide && snap.splitAnchor != snap.splitSide {
				if snap.active == snap.splitSide {
					return side, "file-manager-pane-1-", true
				}
				return anchor, "file-manager-pane-0-", true
			}
			focusedPane := 0
			if st != nil {
				fileManagerMu.Lock()
				focusedPane = st.focusedPane
				fileManagerMu.Unlock()
			}
			if focusedPane == 1 {
				if hasSide {
					return side, "file-manager-pane-1-", true
				}
				return anchor, "file-manager-pane-1-", true
			}
			return anchor, "file-manager-pane-0-", true
		}
	}
	tab, ok := snap.activeTab()
	if !ok {
		return fileManagerTabSnapshot{}, "", false
	}
	return tab, "file-manager-pane-0-", true
}

// renderFileManagerHeaderActions 渲染内容头部右侧动作组，作用于当前激活标签。
func renderFileManagerHeaderActions(c *ui.Context, s *chatState, snap fileManagerPanelSnapshot, activeTab fileManagerTabSnapshot, narrow bool) {
	threadID := fileManagerThreadID(s)
	abs := fileManagerWorkspacePath(s, threadID, activeTab.path)
	ref := inspectorFileReference(s, threadID, activeTab.path, activeTab.hlFirst, activeTab.hlLast)

	ui.Row(c.Key("file-manager-header-actions")).
		Shrink(0).
		AlignItems(ui.Center).
		Gap(Space0).
		Transition(motionFeedback(c)).
		Children(func() {
			hasKindAction := isMarkdownPath(activeTab.path) ||
				(isInspectorSVGPath(activeTab.path) && activeTab.svg != nil) ||
				(isInspectorHTMLPath(activeTab.path) && inspectorPreviewAvailable(s))
			if hasKindAction {
				ui.Row(c.Key("file-manager-header-kind-actions")).
					Shrink(0).
					AlignItems(ui.Center).
					Gap(Space0).
					Transition(motionFeedback(c)).
					Children(func() {
						if isMarkdownPath(activeTab.path) {
							renderFileManagerMarkdownToggle(c, s, activeTab, "file-manager-header-")
						}
						if isInspectorSVGPath(activeTab.path) && activeTab.svg != nil {
							renderFileManagerSVGToggle(c, s, activeTab, "file-manager-header-")
						}
						if isInspectorHTMLPath(activeTab.path) && inspectorPreviewAvailable(s) {
							renderFileManagerBrowserOpenButton(c, s, activeTab, "file-manager-header-")
						}
					})
			}

			if activeTab.dirty {
				IconButton(c, IconButtonProps{
					Key:      "file-manager-header-save",
					Icon:     IconCheck(),
					Label:    locale.T("commonSave"),
					Tooltip:  locale.T("commonSave"),
					Size:     ControlSM,
					Variant:  ButtonGhost,
					Disabled: activeTab.saving,
					OnClick: func() {
						prefix := fileManagerModifiedPaneKeyPrefix(getFileManagerState(s), activeTab.path)
						s.saveFileManagerTab(activeTab.path, prefix)
					},
				}).Transition(motionCapsule(c))
			}

			if targetTab, targetPrefix, hasTarget := fileManagerActivePaneKeyPrefix(snap, getFileManagerState(s), narrow); hasTarget && fileManagerTabSearchable(targetTab) {
				IconButton(c, IconButtonProps{
					Key:     "file-manager-header-find",
					Icon:    IconSearch(),
					Label:   locale.T("commonSearch"),
					Tooltip: locale.T("commonSearch"),
					Size:    ControlSM,
					Variant: ButtonGhost,
					OnClick: func() {
						s.openFileManagerTabFind(targetTab, targetPrefix)
					},
				})
			}

			IconButton(c, IconButtonProps{
				Key:     "file-manager-open-external",
				Icon:    IconSquareArrowOutUpRight(),
				Label:   locale.T("sideFileOpenInExternalEditor"),
				Tooltip: locale.T("sideFileOpenInExternalEditor"),
				Size:    ControlSM,
				Variant: ButtonGhost,
				OnClick: func() {
					s.openFileAtLocation(fileJumpRequest{
						Path:     abs,
						ThreadID: threadID,
						Target:   fileJumpExternal,
					})
				},
			})

			IconButton(c, IconButtonProps{
				Key:     "file-manager-header-mention",
				Icon:    IconPaperclip(),
				Label:   locale.T("sideFileReferenceToInput"),
				Tooltip: locale.T("sideFileReferenceToInput"),
				Size:    ControlSM,
				Variant: ButtonGhost,
				OnClick: func() {
					s.addInspectorFileRefs([]inspectorFileRef{ref})
				},
			})

			ui.Box(c.Key("file-manager-header-sep")).
				Width(Hairline).
				Height(IconSM).
				Margin(0, Space1).
				Background(ThemeBorder(c)).
				Shrink(0)

			splitLabel := locale.T("sideFileSplit")
			if snap.splitAnchor != "" {
				splitLabel = locale.T("sideFileUnsplit")
			}
			IconButton(c, IconButtonProps{
				Key:     "file-manager-split-btn",
				Icon:    IconPanelRight(),
				Label:   splitLabel,
				Tooltip: splitLabel,
				Size:    ControlSM,
				Variant: ButtonGhost,
				Active:  snap.splitAnchor != "",
				OnClick: func() {
					if snap.splitAnchor != "" {
						s.unsplitFileManager()
						return
					}
					s.splitFileManager()
				},
			})

			if snap.splitAnchor != "" && !narrow {
				directionLabel := locale.T("sideFileSplitVertical")
				directionIcon := IconFoldVertical()
				if snap.splitVertical {
					directionLabel = locale.T("sideFileSplitHorizontal")
					directionIcon = IconColumns3()
				}
				IconButton(c, IconButtonProps{
					Key:     "file-manager-split-direction-btn",
					Icon:    directionIcon,
					Label:   directionLabel,
					Tooltip: directionLabel,
					Size:    ControlSM,
					Variant: ButtonGhost,
					OnClick: func() {
						s.toggleFileManagerSplitDirection()
					},
				}).Transition(motionFeedback(c))
			}
		})
}

// renderFileManagerTabItem 渲染单个 tab：单击激活，双击固定，× 关闭，左右拖动重排。
// 临时 tab 的文字更淡；拆分时另一栏可见的 tab 用悬停底色标出来。
func renderFileManagerTabItem(c *ui.Context, s *chatState, snap fileManagerPanelSnapshot, tab fileManagerTabSnapshot) ui.Element {
	name := fileManagerTabName(tab.path)
	tooltip := tab.path
	if tab.temporary {
		tooltip += locale.T("sideFilePreviewPinHint")
	}
	active := snap.active == tab.path
	inOtherPane := snap.splitAnchor != "" && !active &&
		(tab.path == snap.splitAnchor || tab.path == snap.splitSide)

	// 关闭 ×：当前 tab 一直显示，其他 tab 只在悬停时显示；
	// 隐藏时仍然占位（Invisible），避免悬停时 tab 宽度跳动。
	wrapper := ui.Row(c.Key("file-manager-tab-wrapper-" + tab.path)).Shrink(0)
	wrapper.Drag(fileManagerTabDragPayload{owner: s, path: tab.path})
	wrapper.Transition(fileManagerTabMoveTransition(c))
	if wrapper.Dragging() {
		wrapper.Opacity(fileManagerTabDragOpacity)
	}
	wrapper.Children(func() {
		showClose := active || wrapper.Hovered()
		closeClicked := false
		btn := TabButton(c, TabButtonProps{
			Key: "file-manager-tab-" + tab.path, Label: name, Tooltip: tooltip, Active: active,
		}, func() {
			ui.Row(c.Key("file-manager-tab-inner-" + tab.path)).
				Gap(Space0).
				AlignItems(ui.Center).
				Children(func() {
					color := ThemeSecondaryText(c)
					if active {
						color = ThemePrimaryText(c)
					}
					if tab.temporary {
						color = color.Alpha(0.75)
					}
					text := ui.Text(c, name).
						FontSize(uiFont(TypeFootnote)).
						SingleLine().
						MaxWidth(fileManagerTabMaxWidth).
						TextColor(color)
					if tab.temporary {
						text.Italic()
					}
					if tab.dirty {
						ui.Box(c.Key("file-manager-tab-dirty-"+tab.path)).
							Size(6, 6).
							Radius(RadiusPill).
							Background(ThemeSecondaryText(c)).
							Shrink(0).
							Label(locale.T("sideFileUnsaved"))
					}

					closeBtn := ui.ButtonBase(c.Key("file-manager-tab-close-"+tab.path)).
						Size(IconSM, IconSM).
						Radius(RadiusSM).
						Center().
						Label(locale.T("sideFileCloseTab", "name", name)).
						Tooltip(locale.T("sideFileCloseTab", "name", name)).
						Cursor(ui.CursorPointer)
					closeBtnScale := motionPressScale(c, closeBtn, "button-press-scale", closeBtn.Pressed())
					closeBtn.Scale(closeBtnScale, closeBtnScale)
					if showClose {
						if closeBtn.Hovered() {
							closeBtn.Background(ThemeOverlay(c, 0.20))
						}
						if closeBtn.Clicked() {
							// 关闭按钮先于外层 tab 评估点击，用标记拦下外层的激活。
							closeClicked = true
						}
					} else {
						closeBtn.Invisible()
					}
					closeBtn.Children(func() {
						ui.Icon(c, IconX()).
							Size(fileManagerIconTiny, fileManagerIconTiny).
							TextColor(ThemeSecondaryText(c))
					})
				})
		})
		if inOtherPane {
			btn.Background(ThemeHover(c))
		}
		btn.ContextMenu(fileManagerTabMenu(c, s, snap, tab))
		if closeClicked {
			s.closeFileManagerTab(tab.path)
			return
		}
		if btn.DoubleClicked() {
			s.pinFileManagerTab(tab.path)
			return
		}
		if btn.Clicked() {
			s.activateFileManagerTab(tab.path)
		}
	})
	return wrapper
}

// renderFileManagerPanes 渲染预览内容区：未拆分或宽度不足时只有活动文件一栏，
// 拆分可用时两栏各占一半。拆分偏好不因窄栏而清除。
func renderFileManagerPanes(c *ui.Context, s *chatState, snap fileManagerPanelSnapshot, splitVisible bool) {
	// 代码预览的状态按「窗口 + 栏位前缀 + 路径」缓存，保存在各自窗口的 fileManagerState 里：
	// 本帧所有 tab 与两个栏位的组合都算存活，其余（已关闭的 tab）在渲染前清掉，
	// 避免缓存随打开过的文件一直增长。
	live := make(map[string]bool, len(snap.tabs)*2)
	for _, prefix := range []string{"file-manager-pane-0-", "file-manager-pane-1-"} {
		for _, tab := range snap.tabs {
			live[prefix+tab.path] = true
		}
	}
	st := getFileManagerState(s)
	pruneFileManagerCodeViews(st, live)

	setPreviewFocus := func(tab fileManagerTabSnapshot, prefix string) {
		if st == nil {
			return
		}
		path := ""
		if tab.path != "" && fileManagerTabSearchable(tab) {
			path = tab.path
		} else {
			prefix = ""
		}
		fileManagerMu.Lock()
		st.previewFocusPath = path
		st.previewFocusPrefix = prefix
		fileManagerMu.Unlock()
	}

	anchor, hasAnchor := snap.tabByPath(snap.splitAnchor)
	if !splitVisible || snap.splitAnchor == "" || !hasAnchor {
		tab, ok := snap.activeTab()
		if !ok {
			setPreviewFocus(fileManagerTabSnapshot{}, "")
			return
		}
		pane0 := renderFileManagerPane(c, s, snap, tab, 0, false)
		if pane0.Valid() && pane0.FocusWithin() {
			setPreviewFocus(tab, "file-manager-pane-0-")
		} else {
			setPreviewFocus(fileManagerTabSnapshot{}, "")
		}
		return
	}

	side, hasSide := snap.tabByPath(snap.splitSide)
	pane1Tab := anchor
	if hasSide {
		pane1Tab = side
	}
	var pane0, pane1 ui.Element
	var container func(*ui.Context) ui.Element = ui.Row
	if snap.splitVertical {
		container = ui.Column
	}
	container(c.Key("file-manager-split")).
		Grow(1).
		FillWidth().
		Children(func() {
			pane0 = renderFileManagerPane(c, s, snap, anchor, 0, true)

			// 中间用 1px 边框分隔两栏。
			if snap.splitVertical {
				ui.Row(c.Key("file-manager-split-divider")).
					FillWidth().
					Height(Hairline).
					Shrink(0).
					Background(ThemeBorder(c))
			} else {
				ui.Column(c.Key("file-manager-split-divider")).
					FillHeight().
					Width(Hairline).
					Shrink(0).
					Background(ThemeBorder(c))
			}

			pane1 = renderFileManagerPane(c, s, snap, pane1Tab, 1, true)
		})
	switch {
	case pane0.Valid() && pane0.FocusWithin():
		setPreviewFocus(anchor, "file-manager-pane-0-")
	case pane1.Valid() && pane1.FocusWithin():
		setPreviewFocus(pane1Tab, "file-manager-pane-1-")
	default:
		setPreviewFocus(fileManagerTabSnapshot{}, "")
	}
}

// renderFileManagerSplitPathBar 渲染拆分双栏时每栏顶部的极简路径条。
func renderFileManagerSplitPathBar(c *ui.Context, snap fileManagerPanelSnapshot, tab fileManagerTabSnapshot, keyPrefix string, index int) {
	activePane := tab.path == snap.active && !(index == 1 && snap.splitAnchor == snap.splitSide)
	color := ThemeSecondaryText(c)
	if activePane {
		color = ThemePrimaryText(c)
	}
	ui.Row(c.Key(keyPrefix+"split-path-bar")).
		FillWidth().
		Height(RowHeight).
		Padding(0, Space3).
		BorderWidth(0, 0, Hairline, 0).
		BorderColor(ThemeBorder(c)).
		AlignItems(ui.Center).
		Shrink(0).
		Transition(motionFeedback(c)).
		Children(func() {
			ui.Text(c, tab.path).
				FontSize(uiFont(TypeFootnote)).
				TextColor(color).
				SingleLine().
				TruncateMiddle().
				Grow(1).
				MinWidth(0).
				Tooltip(tab.path)
		})
}

// renderFileManagerPane 渲染一栏：拆分时顶部有 28px 路径条，不拆分时正文直贴标签栏。
// keyPrefix 按栏区分（file-manager-pane-0- / file-manager-pane-1-），两栏同时渲染时键不冲突。
func renderFileManagerPane(c *ui.Context, s *chatState, snap fileManagerPanelSnapshot, tab fileManagerTabSnapshot, index int, split bool) ui.Element {
	prefix := fmt.Sprintf("file-manager-pane-%d-", index)
	pane := ui.Column(c.Key(prefix + "pane")).
		Grow(1).
		MinWidth(0).
		MinHeight(0)
	switch {
	case !split:
		pane.FillWidth()
	case snap.splitVertical:
		pane.FillWidth()
	default:
		pane.FillHeight()
	}
	if split {
		pane.ObserveInput(func(ev ui.InputEvent) {
			if ev.Kind == ui.InputPointerDown {
				s.focusFileManagerPane(tab.path, index)
			}
		})
	}
	if fileManagerTabSearchable(tab) && pane.Shortcut(ui.Cmd, ui.KeyF) {
		s.openFileManagerTabFind(tab, prefix)
	}
	pane.Children(func() {
		if split {
			renderFileManagerSplitPathBar(c, snap, tab, prefix, index)
		}
		renderFileManagerMetaBar(c, tab, prefix)

		// 代码预览自带滚动与选区，直接占满剩余空间；再套 ui.Scroll 会出现两层滚动。
		if fileManagerCodePreviewTab(tab) {
			ui.Column(c.Key(prefix+"code-body")).
				Grow(1).
				FillWidth().
				MinHeight(0).
				Padding(Space2, Space3).
				Children(func() {
					renderFileManagerFileBody(c, s, tab, prefix)
				})
			return
		}

		scroll := ui.Scroll(c.Key(prefix+"scroll")).
			Grow(1).
			FillWidth().
			Padding(Space3, Space3)
		if tab.mdPreview && isMarkdownPath(tab.path) && tab.fileErr == "" && tab.kind != "image" && tab.kind != "binary" {
			scroll.Focusable().FocusRing(false)
		}
		scroll.Children(func() {
			renderFileManagerFileBody(c, s, tab, prefix)
		})
	})
	return pane
}
