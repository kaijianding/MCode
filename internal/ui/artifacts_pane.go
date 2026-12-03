package mcodeui

import (
	"context"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"

	"mcode/internal/locale"
	"mcode/internal/openartifact"
)

const (
	// artifactsLoadTimeout 是读取作品列表的等待上限。
	artifactsLoadTimeout = 5 * time.Second
	// artifactsRefetchGap 是两次读取之间的最短间隔：daemon 写文件时 artifacts/changed 会连发，合并成一次重拉。
	artifactsRefetchGap = time.Second
	// artifactsWideWidth 以上显示行内类型胶囊；窄于它（inspectorMinWidth 附近）只留图标、标题、时间。
	artifactsWideWidth   float32 = 400
	artifactsRowHeight           = ControlLG
	artifactsGroupHeight         = RowHeightCompact
)

// artifactsPaneState 是「作品」面板在一个窗口里的状态：列表只在后台读取，渲染期只读缓存。
type artifactsPaneState struct {
	mu sync.Mutex
	// items 是最近一次读取结果，已按 UpdatedAt 倒序。
	items []openartifact.ArtifactSummary
	// loaded 表示至少成功读取过一次；stale 表示数据已过期、下次显示或事件到达时重拉。
	loaded, loading, stale bool
	err                    string
	// seq 在每次读取开始或缓存被清空时递增，过期的读取结果不写入。
	seq       uint64
	lastFetch time.Time
	timer     bool
	// opening 记录正在新开标签的作品，避免连点开出多个标签。
	opening map[string]bool

	query            string
	selected         string
	sessionCollapsed bool
	allCollapsed     bool
	focusSearch      bool
	autoFocused      bool
	focusWithin      bool
}

// openArtifactEnabled 返回 OpenArtifact 是否启用；只读内存，渲染时可调用。
func (s *chatState) openArtifactEnabled() bool {
	if s == nil {
		return false
	}
	oa, ok := s.client.(OpenArtifactClient)
	return ok && oa.OpenArtifactEnabled()
}

func toggleArtifactsPane(s *chatState) {
	if s == nil || !s.openArtifactEnabled() {
		return
	}
	inspectorSelect(s, sidePaneArtifactsID, true)
}

// NotifyOpenArtifactsChanged 在 daemon 推送作品变化时由 app 层调用（任意 goroutine，须立即返回）：
// 各窗口的缓存标记为过期；面板正显示时立刻重绘，由渲染触发后台重拉。
func NotifyOpenArtifactsChanged() {
	for _, s := range allChatStates() {
		s.artifactsMarkStale()
	}
}

// NotifyOpenArtifactEnabledChanged 在设置页改变 OpenArtifact 启用状态后调用：
// 丢弃各窗口的缓存、刷新原生菜单，并重绘（页签栏随之增减「作品」）。
func NotifyOpenArtifactEnabledChanged() {
	for _, s := range allChatStates() {
		syncOpenArtifactPaneEnabled(s)
		s.artifactsReset()
		s.invalidate()
	}
}

func allChatStates() []*chatState {
	chatWindowsMu.RLock()
	defer chatWindowsMu.RUnlock()
	out := make([]*chatState, 0, len(chatWindows))
	for _, s := range chatWindows {
		if s != nil {
			out = append(out, s)
		}
	}
	return out
}

// openArtifactPaneEnabled 镜像「OpenArtifact 是否启用」，供不属于任何窗口的原生菜单读取。
var openArtifactPaneEnabled atomic.Bool

// syncOpenArtifactPaneEnabled 把窗口里的启用状态同步到全局镜像；变化时重建原生菜单。
func syncOpenArtifactPaneEnabled(s *chatState) {
	if s == nil {
		return
	}
	if enabled := s.openArtifactEnabled(); openArtifactPaneEnabled.Swap(enabled) != enabled {
		refreshAppMenu()
	}
}

func (s *chatState) artifactsMarkStale() {
	a := &s.artifacts
	a.mu.Lock()
	a.stale = true
	a.err = ""
	a.mu.Unlock()
	if inspectorPaneOpen(s, sidePaneArtifactsID) {
		s.invalidate()
	}
}

func (s *chatState) artifactsReset() {
	a := &s.artifacts
	a.mu.Lock()
	a.seq++
	a.items, a.loaded, a.loading, a.stale, a.err = nil, false, false, false, ""
	a.mu.Unlock()
}

// artifactsEnsureLoaded 在面板可见时按需启动后台读取：首次显示、数据过期时各一次，
// 读取失败后不自动重试（由「重试」按钮或下一次 artifacts/changed 触发）。
func (s *chatState) artifactsEnsureLoaded(c *ui.Context, oa OpenArtifactClient) {
	a := &s.artifacts
	a.mu.Lock()
	need := !a.loading && a.err == "" && (!a.loaded || a.stale)
	if need && a.loaded && !a.lastFetch.IsZero() {
		if wait := artifactsRefetchGap - time.Since(a.lastFetch); wait > 0 {
			need = false
			if !a.timer {
				a.timer = true
				time.AfterFunc(wait, func() {
					a.mu.Lock()
					a.timer = false
					a.mu.Unlock()
					s.invalidate()
				})
			}
		}
	}
	if need {
		a.loading, a.stale = true, false
		a.seq++
		a.lastFetch = time.Now()
	}
	seq := a.seq
	a.mu.Unlock()
	if need {
		go s.artifactsFetch(oa, seq)
	}
}

func (s *chatState) artifactsFetch(oa OpenArtifactClient, seq uint64) {
	ctx, cancel := context.WithTimeout(context.Background(), artifactsLoadTimeout)
	items, err := oa.OpenArtifactList(ctx, "")
	cancel()
	items = append([]openartifact.ArtifactSummary(nil), items...)
	sort.SliceStable(items, func(i, j int) bool { return items[i].UpdatedAt.After(items[j].UpdatedAt) })

	if s.isClosed() {
		return
	}
	a := &s.artifacts
	a.mu.Lock()
	if a.seq != seq {
		a.mu.Unlock()
		return
	}
	a.loading = false
	if err != nil {
		// 已有数据时保留旧列表，只有首次读取失败才进入失败状态。
		if !a.loaded {
			a.err = err.Error()
		}
	} else {
		a.items, a.loaded, a.err = items, true, ""
	}
	a.mu.Unlock()
	s.invalidate()
}

func (s *chatState) artifactsRetry() {
	a := &s.artifacts
	a.mu.Lock()
	a.err = ""
	a.mu.Unlock()
	s.invalidate()
}

// openArtifactsSearchIfFocused 在「作品」面板里有焦点时让 ⌘F 聚焦搜索框，返回是否已处理。
func openArtifactsSearchIfFocused(s *chatState) bool {
	if s == nil || !inspectorPaneOpen(s, sidePaneArtifactsID) {
		return false
	}
	a := &s.artifacts
	a.mu.Lock()
	ok := a.focusWithin
	if ok {
		a.focusSearch = true
	}
	a.mu.Unlock()
	if ok {
		s.invalidate()
	}
	return ok
}

// artifactIDFromURL 从浏览器标签的 URL 取作品 id（路径为 /a/<id>）；不是作品页返回空串。
func artifactIDFromURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	rest, ok := strings.CutPrefix(u.Path, "/a/")
	if !ok {
		return ""
	}
	id, _, _ := strings.Cut(rest, "/")
	return id
}

// artifactOpenTabs 返回当前会话浏览器里已打开的作品（id -> 标签 id）与当前激活标签对应的作品 id。
func artifactOpenTabs(s *chatState) (opened map[string]uint64, active string) {
	st := inspectorSession(s)
	if st == nil {
		return nil, ""
	}
	opened = make(map[string]uint64)
	previewMu.Lock()
	defer previewMu.Unlock()
	for _, tab := range st.Browser.tabs {
		id := artifactIDFromURL(tab.url)
		if id == "" {
			continue
		}
		if _, dup := opened[id]; !dup {
			opened[id] = tab.tabID
		}
		if tab.tabID == st.Browser.activeTabID {
			active = id
		}
	}
	return opened, active
}

// artifactTypeLabel 返回作品类型的本地化名称（复用 /open-artifact 类型网格的映射），未知类型原样返回。
func artifactTypeLabel(typeID string) string {
	typeID = strings.TrimSpace(typeID)
	key := strings.ToLower(typeID)
	switch key {
	case "data":
		return locale.T("miscArtifactTypeData")
	case "design":
		return locale.T("miscArtifactTypeDesign")
	case "design-system":
		return locale.T("miscArtifactTypeDesignSystem")
	case "docs":
		return locale.T("miscArtifactTypeDocs")
	case "motion":
		return locale.T("miscArtifactTypeMotion")
	case "page":
		return locale.T("miscArtifactTypePage")
	case "sheets":
		return locale.T("miscArtifactTypeSheets")
	case "slides":
		return locale.T("miscArtifactTypeSlides")
	case "whiteboard":
		return locale.T("miscArtifactTypeWhiteboard")
	}
	if label := artifactTypeLabels[key]; label != "" {
		return label
	}
	return typeID
}

func artifactTitle(it openartifact.ArtifactSummary) string {
	if title := strings.TrimSpace(it.Title); title != "" {
		return title
	}
	return it.ID
}

// artifactsFilter 按标题和类型中文名过滤（不区分大小写）。
func artifactsFilter(items []openartifact.ArtifactSummary, query string) []openartifact.ArtifactSummary {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return items
	}
	out := make([]openartifact.ArtifactSummary, 0, len(items))
	for _, it := range items {
		if strings.Contains(strings.ToLower(artifactTitle(it)), q) ||
			strings.Contains(strings.ToLower(artifactTypeLabel(it.Type)), q) ||
			strings.Contains(strings.ToLower(it.Type), q) {
			out = append(out, it)
		}
	}
	return out
}

// artifactsGroups 把过滤后的列表分成「本会话」（owner.session 等于当前线程）与「全部」其余项，保持输入顺序。
func artifactsGroups(items []openartifact.ArtifactSummary, threadID string) (session, others []openartifact.ArtifactSummary) {
	for _, it := range items {
		if threadID != "" && it.OwnerSession == threadID {
			session = append(session, it)
		} else {
			others = append(others, it)
		}
	}
	return session, others
}

// openArtifactFromPane 打开作品：浏览器里已有 /a/<id> 标签就切过去，否则新开标签；都会切到浏览器页签。
func (s *chatState) openArtifactFromPane(id string) {
	st := inspectorSession(s)
	if st == nil || id == "" {
		return
	}
	opened, _ := artifactOpenTabs(s)
	if tabID, ok := opened[id]; ok {
		browserActivateTab(s, st.Browser, tabID)
		inspectorSelect(s, sidePanePreviewID, false)
		return
	}
	oa, ok := s.client.(OpenArtifactClient)
	if !ok {
		return
	}
	a := &s.artifacts
	a.mu.Lock()
	if a.opening[id] {
		a.mu.Unlock()
		return
	}
	if a.opening == nil {
		a.opening = make(map[string]bool)
	}
	a.opening[id] = true
	a.mu.Unlock()
	threadID := s.chatSelectedThreadID()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := oa.OpenArtifactOpen(ctx, threadID, id)
		cancel()
		a.mu.Lock()
		delete(a.opening, id)
		a.mu.Unlock()
		if err != nil {
			s.setToast(locale.T("miscArtifactOpenErr", "err", err.Error()))
		}
	}()
}

// artifactsMoveSelection 在可见行顺序里移动选中项；还没有选中项时 ↓ 选第一项、↑ 也选第一项。
func (s *chatState) artifactsMoveSelection(order []string, delta int) {
	if len(order) == 0 {
		return
	}
	a := &s.artifacts
	a.mu.Lock()
	idx := -1
	for i, id := range order {
		if id == a.selected {
			idx = i
			break
		}
	}
	idx = min(max(idx+delta, 0), len(order)-1)
	a.selected = order[idx]
	a.mu.Unlock()
	s.invalidate()
}

// artifactsHandleKey 处理搜索框与列表共用的键盘：↑/↓ 选择、Enter 打开、Esc 清空搜索。返回是否已处理。
func (s *chatState) artifactsHandleKey(key ui.Key, mods ui.Modifiers, order []string) bool {
	if mods != 0 {
		return false
	}
	switch key {
	case ui.KeyDown:
		s.artifactsMoveSelection(order, 1)
		return len(order) > 0
	case ui.KeyUp:
		s.artifactsMoveSelection(order, -1)
		return len(order) > 0
	case ui.KeyEnter:
		a := &s.artifacts
		a.mu.Lock()
		id := a.selected
		a.mu.Unlock()
		if !containsString(order, id) {
			if len(order) == 0 {
				return false
			}
			id = order[0]
		}
		s.openArtifactFromPane(id)
		return true
	case ui.KeyEscape:
		a := &s.artifacts
		a.mu.Lock()
		had := a.query != ""
		a.query = ""
		a.mu.Unlock()
		if had {
			s.invalidate()
		}
		return had
	}
	return false
}

func (s *chatState) artifactsSetQuery(q string) {
	a := &s.artifacts
	a.mu.Lock()
	a.query = q
	a.mu.Unlock()
	s.invalidate()
}

// artifactsExternalURL 返回可交给系统浏览器的作品页地址；daemon 没给或不是 http(s) 时返回空串。
func artifactsExternalURL(it openartifact.ArtifactSummary) string {
	if !isPreviewHTTPURL(it.ViewURL) {
		return ""
	}
	return it.ViewURL
}

func artifactsRowMenu(c *ui.Context, s *chatState, it openartifact.ArtifactSummary) func(*ui.Menu) {
	return func(m *ui.Menu) {
		target := artifactsExternalURL(it)
		if m.Item(locale.T("miscArtifactOpenInBrowser")).Disabled(target == "").Chosen() {
			openExternalURL(target)
		}
		if m.Item(locale.T("miscArtifactCopyURL")).Disabled(target == "").Chosen() {
			c.WriteClipboard(target)
			s.setToast(locale.T("miscArtifactCopiedURL"))
		}
		m.Separator()
		if m.Item(revealInFileManagerLabel()).Disabled(it.Root == "").Chosen() {
			openItemInFinder(it.Root)
		}
	}
}

// renderArtifactsPane 渲染右栏「作品」面板：顶部搜索框，下面按「本会话」「全部」分组的作品列表。
func renderArtifactsPane(c *ui.Context, s *chatState) {
	oa, _ := s.client.(OpenArtifactClient)
	a := &s.artifacts
	root := ui.Column(c.Key("artifacts-pane")).Fill().MinWidth(0)
	wide := root.Bounds().W >= artifactsWideWidth
	if root.Bounds().W <= 0 {
		c.After(time.Nanosecond)
	}
	if oa != nil {
		s.artifactsEnsureLoaded(c, oa)
	}

	a.mu.Lock()
	items, loaded, loading, errMsg := a.items, a.loaded, a.loading, a.err
	query, selected := a.query, a.selected
	sessionCollapsed, allCollapsed := a.sessionCollapsed, a.allCollapsed
	focusSearch := a.focusSearch
	a.focusSearch = false
	autoFocus := !a.autoFocused
	a.autoFocused = true
	a.mu.Unlock()

	threadID := s.chatSelectedThreadID()
	filtered := artifactsFilter(items, query)
	sessionItems, otherItems := artifactsGroups(filtered, threadID)
	var order []string
	if !sessionCollapsed {
		for _, it := range sessionItems {
			order = append(order, it.ID)
		}
	}
	if !allCollapsed {
		for _, it := range otherItems {
			order = append(order, it.ID)
		}
	}
	opened, activeID := artifactOpenTabs(s)

	root.Children(func() {
		ui.Row(c.Key("artifacts-toolbar")).
			FillWidth().Height(fileManagerHeaderHeight).Shrink(0).
			Padding(Space2, Space3).
			BorderWidth(0, 0, Hairline, 0).BorderColor(ThemeBorder(c)).
			AlignItems(ui.Center).Gap(Space1).
			Children(func() {
				q := query
				SearchField(c, TextFieldProps{
					Key: "artifacts-search", Value: &q, Label: locale.T("miscArtifactSearchLabel"), Placeholder: locale.T("miscArtifactSearchPlaceholder"),
					Grow: true, Clearable: true, ClearLabel: locale.T("miscClearSearch"),
					Focused: focusSearch, AutoFocus: autoFocus,
					OnChange: s.artifactsSetQuery,
					OnKeyDown: func(k ui.TextKey) bool {
						return s.artifactsHandleKey(k.Key, k.Mods, order)
					},
				}).MinWidth(0)
			})

		switch {
		case oa == nil:
			EmptyState(c, EmptyStateProps{Icon: IconPackage(), Title: locale.T("miscArtifactUnavailable"), Compact: true}).Margin(ui.Auto)
		case !loaded && errMsg != "":
			renderArtifactsError(c, s, errMsg)
		case !loaded || (loading && len(items) == 0 && !loaded):
			ui.Column(c.Key("artifacts-loading")).Margin(ui.Auto).AlignItems(ui.Center).Gap(Space3).Children(func() {
				renderRunningGlyph(c, "artifacts-loading-glyph", IconMD, ThemeSecondaryText(c))
				ui.Text(c, locale.T("miscArtifactLoading")).FontSize(uiFont(TypeBody)).TextColor(ThemeSecondaryText(c))
			})
		case len(items) == 0:
			EmptyState(c, EmptyStateProps{
				Icon: IconPackage(), Title: locale.T("miscArtifactEmptyTitle"),
				Description: locale.T("miscArtifactEmptyDesc"),
			}).Margin(ui.Auto)
		case len(filtered) == 0:
			EmptyState(c, EmptyStateProps{
				Icon: IconSearch(), Title: locale.T("miscArtifactNoMatchTitle"),
				Description: locale.T("miscArtifactNoMatchDesc", "query", strings.TrimSpace(query)),
				Action: func() {
					Button(c, ButtonOpts{
						Key: "artifacts-clear-search", Text: locale.T("miscClearSearch"), Variant: ButtonSecondary,
						OnClick: func() { s.artifactsSetQuery("") },
					})
				},
			}).Margin(ui.Auto)
		default:
			renderArtifactsList(c, s, artifactsListProps{
				sessionItems: sessionItems, otherItems: otherItems, order: order,
				selected: selected, opened: opened, activeID: activeID, wide: wide,
				sessionCollapsed: sessionCollapsed, allCollapsed: allCollapsed,
			})
		}
	})
	if root.FocusWithin() != a.focusWithinSnapshot() {
		a.mu.Lock()
		a.focusWithin = root.FocusWithin()
		a.mu.Unlock()
	}
}

func (a *artifactsPaneState) focusWithinSnapshot() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.focusWithin
}

func renderArtifactsError(c *ui.Context, s *chatState, errMsg string) {
	ui.Column(c.Key("artifacts-error")).Margin(ui.Auto).Center().Gap(Space3).Children(func() {
		ui.Icon(c, IconOctagonAlert()).Size(fileManagerIconAlert, fileManagerIconAlert).TextColor(ThemeDanger(c).Alpha(0.6))
		ui.Text(c, locale.T("miscArtifactLoadErr")).FontSize(uiFont(TypeBody)).FontWeight(500).TextColor(ThemePrimaryText(c))
		ui.Text(c, errMsg).FontSize(uiFont(TypeFootnote)).MaxWidth(fileManagerErrorMaxWidth).TextAlign(ui.Center).Wrap().TextColor(ThemeSecondaryText(c))
		Button(c, ButtonOpts{Key: "artifacts-error-retry", Text: locale.T("commonRetry"), Variant: ButtonSecondary, OnClick: s.artifactsRetry})
	})
}

type artifactsListProps struct {
	sessionItems, otherItems       []openartifact.ArtifactSummary
	order                          []string
	selected                       string
	opened                         map[string]uint64
	activeID                       string
	wide                           bool
	sessionCollapsed, allCollapsed bool
}

func renderArtifactsList(c *ui.Context, s *chatState, p artifactsListProps) {
	list := ui.Scroll(c.Key("artifacts-scroll")).
		Grow(1).FillWidth().MinHeight(0).
		Padding(Space2).
		Focusable().Label(locale.T("miscArtifactListLabel")).
		HandleInput(func(ev ui.InputEvent) bool {
			switch ev.Kind {
			case ui.InputKeyDown:
				return s.artifactsHandleKey(ev.Key, ev.Mods, p.order)
			case ui.InputText:
				// 直接打字：转进搜索框。
				if ev.Mods&(ui.Cmd|ui.Ctrl) != 0 || strings.TrimSpace(ev.Text) == "" {
					return false
				}
				a := &s.artifacts
				a.mu.Lock()
				a.query += ev.Text
				a.focusSearch = true
				a.mu.Unlock()
				s.invalidate()
				return true
			}
			return false
		})
	list.Children(func() {
		ui.Column(c.Key("artifacts-groups")).FillWidth().Gap(Space1).Children(func() {
			if len(p.sessionItems) > 0 {
				renderArtifactsGroup(c, s, "session", locale.T("miscArtifactThisChat"), p.sessionItems, p.sessionCollapsed, p)
			}
			if len(p.otherItems) > 0 {
				renderArtifactsGroup(c, s, "all", locale.T("miscArtifactAll"), p.otherItems, p.allCollapsed, p)
			}
		})
	})
}

func renderArtifactsGroup(c *ui.Context, s *chatState, id, label string, items []openartifact.ArtifactSummary, collapsed bool, p artifactsListProps) {
	head := ui.Row(c.Key("artifacts-group-"+id)).
		Label(label).
		FillWidth().Height(artifactsGroupHeight).Shrink(0).
		Padding(0, Space2).Radius(RadiusXS).Gap(Space1).AlignItems(ui.Center).
		Cursor(ui.CursorPointer).Transition(motionFeedback(c)).
		OnClick(func() {
			a := &s.artifacts
			a.mu.Lock()
			if id == "session" {
				a.sessionCollapsed = !a.sessionCollapsed
			} else {
				a.allCollapsed = !a.allCollapsed
			}
			a.mu.Unlock()
			s.invalidate()
		})
	if head.Hovered() {
		head.Background(ThemeHover(c))
	}
	head.Children(func() {
		chevron := ui.Icon(c.Key("artifacts-group-chevron-"+id), IconChevronDown()).Size(IconSM, IconSM).TextColor(ThemeTertiaryText(c)).Shrink(0)
		angle := float32(0)
		if collapsed {
			angle = -90
		}
		if reduceMotion(c) {
			chevron.Jump("artifacts-chevron", angle)
			chevron.Rotate(angle)
		} else {
			chevron.Rotate(chevron.AnimateTo("artifacts-chevron", angle, ui.Animation{Duration: DurSnap, Ease: EaseSnap}))
		}
		ui.Text(c, label).FontSize(uiFont(TypeCaption)).FontWeight(weightFor(c, 600)).TextColor(ThemeTertiaryText(c)).SingleLine()
		ui.Text(c, strconv.Itoa(len(items))).FontSize(uiFont(TypeCaption)).TextColor(ThemeTertiaryText(c)).SingleLine()
	})
	motionUnfoldBody(c, "artifacts-group-body-"+id, !collapsed, func() {
		ui.Column(c.Key("artifacts-group-rows-" + id)).FillWidth().Gap(Space0).Children(func() {
			for _, it := range items {
				renderArtifactRow(c, s, it, p)
			}
		})
	})
}

func renderArtifactRow(c *ui.Context, s *chatState, it openartifact.ArtifactSummary, p artifactsListProps) {
	title := artifactTitle(it)
	_, isOpened := p.opened[it.ID]
	isActive := isOpened && p.activeID == it.ID
	isSelected := p.selected == it.ID
	typeLabel := artifactTypeLabel(it.Type)

	row := ui.Row(c.Key("artifacts-row-"+it.ID)).
		Label(title).
		FillWidth().Height(artifactsRowHeight).Shrink(0).
		Padding(0, Space2).Radius(RadiusSM).Gap(Space2).AlignItems(ui.Center).
		Cursor(ui.CursorPointer).
		Transition(motionListItem(c)).
		OnClick(func() {
			a := &s.artifacts
			a.mu.Lock()
			a.selected = it.ID
			a.mu.Unlock()
			s.openArtifactFromPane(it.ID)
		}).
		ContextMenu(artifactsRowMenu(c, s, it))
	hovered := row.Hovered()
	switch {
	case isSelected:
		row.Background(ThemeOverlaySelected(c))
	case hovered:
		row.Background(ThemeHover(c))
	}
	if isSelected {
		row.ScrollIntoView()
	}
	row.Children(func() {
		iconColor := ThemeSecondaryText(c)
		if isSelected || isActive {
			iconColor = ThemeAccent(c)
		}
		ui.Icon(c, artifactTypeIcon(strings.ToLower(strings.TrimSpace(it.Type)))).Size(IconSM, IconSM).TextColor(iconColor).Shrink(0)
		weight := 400
		if isActive {
			weight = 500
		}
		ui.Text(c, title).
			FontSize(uiFont(TypeBody)).FontWeight(weightFor(c, weight)).TextColor(ThemePrimaryText(c)).
			SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
		if p.wide && typeLabel != "" {
			ui.Row(c.Key("artifacts-type-"+it.ID)).
				Height(ControlXS).Padding(0, Space2).Radius(RadiusXS).AlignItems(ui.Center).
				Background(ThemeHover(c)).Shrink(0).
				Children(func() {
					ui.Text(c, typeLabel).FontSize(uiFont(TypeCaption)).TextColor(ThemeSecondaryText(c)).SingleLine()
				})
		}
		ui.Row(c.Key("artifacts-tail-" + it.ID)).AlignItems(ui.Center).Gap(Space1).Shrink(0).Children(func() {
			if it.Working {
				renderRunningGlyph(c, "artifacts-working-"+it.ID, Space4, ThemeAccent(c))
			}
			if isOpened {
				renderArtifactOpenDot(c, it.ID, isActive)
			}
			if hovered {
				moreText := locale.T("miscMoreActions")
				IconButton(c, IconButtonProps{
					Key: "artifacts-more-" + it.ID, Icon: IconMoreHorizontal(), Size: ControlXS,
					Variant: ButtonGhost, Label: moreText, Tooltip: moreText,
				}).Menu(artifactsRowMenu(c, s, it))
			} else if rel := formatRelativeTime(it.UpdatedAt); rel != "" {
				ui.Text(c, rel).FontSize(uiFont(TypeCaption)).TextColor(ThemeTertiaryText(c)).SingleLine()
			}
		})
	})
}

// renderArtifactOpenDot 标出已在浏览器里打开的作品：当前激活的标签是实心带光圈，后台标签是空心圈。
func renderArtifactOpenDot(c *ui.Context, id string, active bool) {
	if active {
		activeTip := locale.T("miscArtifactDotActive")
		ui.Box(c.Key("artifacts-dot-"+id)).Size(Space4, Space4).Radius(RadiusPill).Shrink(0).
			Label(activeTip).Tooltip(activeTip).
			Background(ThemeAccentSubtle(c)).Center().Transition(motionFeedback(c)).
			Children(func() { ui.Box(c).Size(Space2, Space2).Radius(RadiusPill).Background(ThemeAccent(c)) })
		return
	}
	bgTip := locale.T("miscArtifactDotBg")
	ui.Box(c.Key("artifacts-dot-"+id)).Size(Space4, Space4).Radius(RadiusPill).Shrink(0).
		Label(bgTip).Tooltip(bgTip).
		Center().Transition(motionFeedback(c)).
		Children(func() {
			ui.Box(c).Size(Space2, Space2).Radius(RadiusPill).BorderWidth(Hairline).BorderColor(ThemeAccent(c))
		})
}
