package mcodeui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"mcode/internal/locale"
)

// 脚本编辑弹窗：一份可增删、可手风琴展开、可拖拽排序的脚本列表，
// 逐行编辑名称、命令与「新建 worktree 时运行」开关，保存后刷新标题栏「执行命令」菜单及项目设置预览。
//
// 这里编辑的是 mcode 自己的项目级存储（remote.ProjectScript，按项目 ID 保存在数据目录），
// 不再读写工作区 package.json；package.json 的 scripts 仍在执行命令菜单里只读展示。

const (
	// scriptsSheetDefaultWidth 是脚本弹窗的默认宽度。
	scriptsSheetDefaultWidth float32 = 560
	// scriptsSheetMinHeight 是脚本弹窗贴合内容时的最小高度。
	scriptsSheetMinHeight float32 = 220
	// scriptsSheetMaxHeight 是脚本弹窗随内容增高时的高度上限。
	scriptsSheetMaxHeight float32 = 620
	// scriptsSheetWindowHeightInset 是脚本弹窗高度相对窗口高度保留的边距。
	scriptsSheetWindowHeightInset float32 = 48
	// scriptsSheetEmptyIconBoxSize 是空态图标盒的固定尺寸。
	scriptsSheetEmptyIconBoxSize float32 = 38
	// scriptsSheetDragHandleRestOpacity 是拖动把手平时静止态的透明度。
	scriptsSheetDragHandleRestOpacity float32 = 0.55
	// scriptsSheetRowMinHeight 是收起态脚本行的最小高度。
	scriptsSheetRowMinHeight float32 = 48
	// scriptsSheetAddRowHeight 是列表末尾「添加脚本」行的高度。
	scriptsSheetAddRowHeight float32 = 40
	// scriptsSheetDragHandleWidth 是行首拖拽把手的固定宽度。
	scriptsSheetDragHandleWidth float32 = 18
)

// scriptsSheetRow 是弹窗里的一行脚本；用指针存行，编辑中的输入框绑定不会因增删排序失效。
type scriptsSheetRow struct {
	localID     string
	id          string
	name        string
	command     string
	symbol      string
	runOnCreate bool
}

type scriptsSheetRowErr struct {
	name    string
	command string
}

type projectScriptsPreview struct {
	threadID string
	loading  bool
	loaded   bool
	err      string
	scripts  []ProjectScript
	onUpdate func()
}

// scriptsSheetState 维护脚本编辑弹窗和项目设置页脚本预览/项目选择器的状态，按 chatState 附加。
type scriptsSheetState struct {
	mu                sync.Mutex
	open              bool
	inSettings        bool
	loading           bool
	threadID          string
	projectID         string
	dir               string
	rows              []*scriptsSheetRow
	initial           []scriptsSheetRow
	nextRowSeq        uint64
	expandedLocalID   string
	focusNameLocalID  string
	draggingLocalID   string
	dropBeforeLocalID string
	confirmDiscard    bool
	saving            bool
	err               string

	measuredHeadH    float32
	measuredContentH float32
	measuredFooterH  float32

	projectPickerOpen bool
	previewByProject  map[string]*projectScriptsPreview
}

var (
	scriptsSheetMu     sync.Mutex
	scriptsSheetStates = make(map[*chatState]*scriptsSheetState)
)

// getScriptsSheetState 获取或初始化当前 chatState 的脚本编辑弹窗状态。
func getScriptsSheetState(s *chatState) *scriptsSheetState {
	scriptsSheetMu.Lock()
	defer scriptsSheetMu.Unlock()
	st, ok := scriptsSheetStates[s]
	if !ok {
		st = &scriptsSheetState{}
		scriptsSheetStates[s] = st
	}
	return st
}

func (st *scriptsSheetState) nextLocalIDLocked() string {
	st.nextRowSeq++
	return fmt.Sprintf("script-row-%d", st.nextRowSeq)
}

func ensureScriptsRowLocalIDLocked(st *scriptsSheetState, r *scriptsSheetRow) string {
	if r == nil {
		return ""
	}
	if r.localID == "" {
		r.localID = st.nextLocalIDLocked()
	}
	return r.localID
}

func projectPickerOpenPtr(s *chatState) *bool {
	st := getScriptsSheetState(s)
	return &st.projectPickerOpen
}

func invalidateScriptsSheet(s *chatState, inSettings bool) {
	if s == nil {
		return
	}
	s.invalidate()
	if inSettings {
		if cs := currentSettingsWindowState(); cs != nil {
			invalidateSettingsWindow(cs)
		}
	}
}

// latestProjectThreadID 返回指定项目最近更新的会话 ID；找不到时返回空串。
func latestProjectThreadID(s *chatState, projectID string) string {
	if s == nil || projectID == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var best *Thread
	consider := func(th *Thread) {
		if th == nil || th.ID == "" {
			return
		}
		if best == nil || th.UpdatedAt.After(best.UpdatedAt) {
			best = th
		}
	}
	for i := range s.threadsByProj[projectID] {
		consider(&s.threadsByProj[projectID][i])
	}
	for i := range s.threads {
		th := &s.threads[i]
		if th.ProjectID == projectID {
			consider(th)
		}
	}
	if best == nil {
		return ""
	}
	return best.ID
}

// projectIDForThread 查找给定会话所属的项目 ID。
func projectIDForThread(s *chatState, threadID string) string {
	if s == nil || threadID == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for pid, list := range s.threadsByProj {
		for i := range list {
			if list[i].ID == threadID {
				return pid
			}
		}
	}
	for i := range s.threads {
		if s.threads[i].ID == threadID {
			return s.threads[i].ProjectID
		}
	}
	return ""
}

// cachedProjectBranch 返回 chatState 已缓存的指定项目当前 Git 分支名；不发起 git 调用。
func cachedProjectBranch(s *chatState, projectID string) string {
	if s == nil || projectID == "" {
		return ""
	}
	s.mu.Lock()
	selectedID := s.selectedThreadID
	selectedProjID := chatCurrentThreadProjectIDLocked(s)
	s.mu.Unlock()
	if selectedID != "" && selectedProjID == projectID {
		if branch := strings.TrimSpace(s.headerGitState(selectedID).Branch); branch != "" {
			return branch
		}
	}
	if tid := latestProjectThreadID(s, projectID); tid != "" {
		if branch := strings.TrimSpace(s.headerGitState(tid).Branch); branch != "" {
			return branch
		}
	}
	return ""
}

// ensureProjectScriptsPreview 按项目异步拉取脚本预览并缓存；只在打开、切换或强制刷新时发起一次请求。
func ensureProjectScriptsPreview(s *chatState, projectID string, force bool, onUpdate func()) (scripts []ProjectScript, loading bool, errText string) {
	if s == nil || projectID == "" {
		return nil, false, ""
	}
	threadID := latestProjectThreadID(s, projectID)
	if threadID == "" {
		return nil, false, ""
	}

	st := getScriptsSheetState(s)
	st.mu.Lock()
	if st.previewByProject == nil {
		st.previewByProject = make(map[string]*projectScriptsPreview)
	}
	prev := st.previewByProject[projectID]
	if prev == nil {
		prev = &projectScriptsPreview{}
		st.previewByProject[projectID] = prev
	}
	if onUpdate != nil {
		prev.onUpdate = onUpdate
	}
	needFetch := force || prev.threadID != threadID || (!prev.loaded && !prev.loading)
	if !needFetch || s.client == nil {
		scripts = append([]ProjectScript(nil), prev.scripts...)
		loading = prev.loading
		errText = prev.err
		st.mu.Unlock()
		return scripts, loading, errText
	}
	if prev.loading && prev.threadID == threadID && !force {
		scripts = append([]ProjectScript(nil), prev.scripts...)
		loading = prev.loading
		errText = prev.err
		st.mu.Unlock()
		return scripts, loading, errText
	}
	prev.threadID = threadID
	prev.loading = true
	prev.err = ""
	loading = true
	scripts = append([]ProjectScript(nil), prev.scripts...)
	st.mu.Unlock()

	go func(tid string) {
		fetched, err := s.client.ProjectScripts(context.Background(), tid)
		st.mu.Lock()
		cur := st.previewByProject[projectID]
		var cb func()
		if cur != nil && cur.threadID == tid {
			cur.loading = false
			cur.loaded = true
			if err != nil {
				cur.err = locale.T("sideScriptsLoadFailed", "err", err.Error())
			} else {
				cur.err = ""
				cur.scripts = append([]ProjectScript(nil), fetched...)
			}
			cb = cur.onUpdate
		}
		st.mu.Unlock()
		if cb != nil {
			cb()
		}
		invalidateScriptsSheet(s, true)
	}(threadID)

	return scripts, loading, ""
}

func refreshProjectScriptsPreviewAfterSave(s *chatState, projectID, threadID string) {
	if s == nil {
		return
	}
	if projectID == "" {
		projectID = projectIDForThread(s, threadID)
	}
	if projectID == "" {
		return
	}
	ensureProjectScriptsPreview(s, projectID, true, nil)
}

// openScriptsSheet 打开脚本编辑弹窗，并在后台加载当前会话所属项目的项目级脚本。
func openScriptsSheet(s *chatState, threadID string) {
	openScriptsSheetTarget(s, threadID, projectIDForThread(s, threadID), false)
}

// openScriptsSheetForProject 从设置页按项目打开脚本编辑弹窗；找不到该项目的会话时返回 false。
func openScriptsSheetForProject(s *chatState, projectID string) bool {
	if s == nil || projectID == "" {
		return false
	}
	threadID := latestProjectThreadID(s, projectID)
	if threadID == "" {
		return false
	}
	return openScriptsSheetTarget(s, threadID, projectID, true)
}

func openScriptsSheetTarget(s *chatState, threadID, projectID string, inSettings bool) bool {
	if s == nil || threadID == "" {
		return false
	}
	if s.client == nil {
		s.setToast(locale.T("sideScriptsUnavailable"))
		return false
	}
	dir := s.headerProjectDir(threadID)

	st := getScriptsSheetState(s)
	st.mu.Lock()
	st.open = true
	st.inSettings = inSettings
	st.loading = true
	st.threadID = threadID
	st.projectID = projectID
	st.dir = dir
	st.rows = nil
	st.initial = nil
	st.expandedLocalID = ""
	st.focusNameLocalID = ""
	st.draggingLocalID = ""
	st.dropBeforeLocalID = ""
	st.confirmDiscard = false
	st.saving = false
	st.err = ""
	st.measuredHeadH = 0
	st.measuredContentH = 0
	st.measuredFooterH = 0
	st.mu.Unlock()
	invalidateScriptsSheet(s, inSettings)

	go func() {
		scripts, err := s.client.ProjectScripts(context.Background(), threadID)
		st.mu.Lock()
		// 加载期间可能已关闭弹窗、切换会话或切换了打开入口，此时丢弃结果。
		if !st.open || st.threadID != threadID || st.inSettings != inSettings {
			st.mu.Unlock()
			return
		}
		st.loading = false
		if err != nil {
			st.err = locale.T("sideScriptsLoadFailed", "err", err.Error())
			st.mu.Unlock()
			invalidateScriptsSheet(s, inSettings)
			return
		}
		rows := make([]*scriptsSheetRow, len(scripts))
		for i, p := range scripts {
			rows[i] = &scriptsSheetRow{
				localID:     st.nextLocalIDLocked(),
				id:          p.ID,
				name:        p.Name,
				command:     p.Command,
				symbol:      p.Symbol,
				runOnCreate: p.RunOnWorktreeCreate,
			}
		}
		st.rows = rows
		st.initial = snapshotScriptsSheetRows(rows)
		st.mu.Unlock()
		invalidateScriptsSheet(s, inSettings)
	}()
	return true
}

func snapshotScriptsSheetRows(rows []*scriptsSheetRow) []scriptsSheetRow {
	if len(rows) == 0 {
		return nil
	}
	snap := make([]scriptsSheetRow, len(rows))
	for i, r := range rows {
		if r != nil {
			snap[i] = *r
			snap[i].localID = ""
		}
	}
	return snap
}

func scriptsSheetRowEquals(a, b scriptsSheetRow) bool {
	return a.id == b.id &&
		a.name == b.name &&
		a.command == b.command &&
		a.symbol == b.symbol &&
		a.runOnCreate == b.runOnCreate
}

func scriptsSheetDirtyLocked(st *scriptsSheetState) bool {
	if len(st.rows) != len(st.initial) {
		return true
	}
	for i, r := range st.rows {
		if r == nil || !scriptsSheetRowEquals(*r, st.initial[i]) {
			return true
		}
	}
	return false
}

// forceCloseScriptsSheet 立即关闭脚本编辑弹窗并清空状态。
func forceCloseScriptsSheet(s *chatState) {
	if s == nil {
		return
	}
	st := getScriptsSheetState(s)
	st.mu.Lock()
	inSettings := st.inSettings
	st.open = false
	st.inSettings = false
	st.loading = false
	st.projectID = ""
	st.rows = nil
	st.initial = nil
	st.expandedLocalID = ""
	st.focusNameLocalID = ""
	st.draggingLocalID = ""
	st.dropBeforeLocalID = ""
	st.confirmDiscard = false
	st.saving = false
	st.err = ""
	st.measuredHeadH = 0
	st.measuredContentH = 0
	st.measuredFooterH = 0
	st.mu.Unlock()
	modalDragReset(modalDragScriptsSheet)
	invalidateScriptsSheet(s, inSettings)
}

// closeScriptsSheet 关闭脚本编辑弹窗；若有未保存修改则先弹出确认框。
func closeScriptsSheet(s *chatState) {
	if s == nil {
		return
	}
	st := getScriptsSheetState(s)
	st.mu.Lock()
	if !st.open {
		st.mu.Unlock()
		return
	}
	if scriptsSheetDirtyLocked(st) {
		st.confirmDiscard = true
		inSettings := st.inSettings
		st.mu.Unlock()
		invalidateScriptsSheet(s, inSettings)
		return
	}
	st.mu.Unlock()
	forceCloseScriptsSheet(s)
}

// addScriptsSheetRow 在列表末尾追加一行新脚本并自动展开、聚焦名称输入框。
func addScriptsSheetRow(s *chatState) {
	st := getScriptsSheetState(s)
	st.mu.Lock()
	localID := st.nextLocalIDLocked()
	st.rows = append(st.rows, &scriptsSheetRow{localID: localID, name: locale.T("sideScriptsNew")})
	st.expandedLocalID = localID
	st.focusNameLocalID = localID
	inSettings := st.inSettings
	st.mu.Unlock()
	invalidateScriptsSheet(s, inSettings)
}

// removeScriptsSheetRow 从列表里删掉指定行。
func removeScriptsSheetRow(s *chatState, row *scriptsSheetRow) {
	st := getScriptsSheetState(s)
	st.mu.Lock()
	kept := make([]*scriptsSheetRow, 0, len(st.rows))
	for _, r := range st.rows {
		if r != row {
			kept = append(kept, r)
		}
	}
	st.rows = kept
	if row != nil {
		if st.expandedLocalID == row.localID {
			st.expandedLocalID = ""
		}
		if st.focusNameLocalID == row.localID {
			st.focusNameLocalID = ""
		}
	}
	inSettings := st.inSettings
	st.mu.Unlock()
	invalidateScriptsSheet(s, inSettings)
}

// toggleScriptsSheetRow 切换手风琴展开行：同一时间只展开一行。
func toggleScriptsSheetRow(s *chatState, localID string) {
	if s == nil || localID == "" {
		return
	}
	st := getScriptsSheetState(s)
	st.mu.Lock()
	if st.expandedLocalID == localID {
		st.expandedLocalID = ""
	} else {
		st.expandedLocalID = localID
	}
	inSettings := st.inSettings
	st.mu.Unlock()
	invalidateScriptsSheet(s, inSettings)
}

// moveScriptsSheetRow 把 draggedID 移动到 targetID 所在位置。
func moveScriptsSheetRow(s *chatState, draggedID, targetID string) {
	if s == nil || draggedID == "" || targetID == "" || draggedID == targetID {
		return
	}
	st := getScriptsSheetState(s)
	st.mu.Lock()
	from, to := -1, -1
	for i, r := range st.rows {
		id := ensureScriptsRowLocalIDLocked(st, r)
		if id == draggedID {
			from = i
		}
		if id == targetID {
			to = i
		}
	}
	if from < 0 || to < 0 || from == to {
		st.mu.Unlock()
		return
	}
	moved := st.rows[from]
	without := make([]*scriptsSheetRow, 0, len(st.rows)-1)
	without = append(without, st.rows[:from]...)
	without = append(without, st.rows[from+1:]...)
	next := make([]*scriptsSheetRow, 0, len(st.rows))
	next = append(next, without[:to]...)
	next = append(next, moved)
	next = append(next, without[to:]...)
	st.rows = next
	inSettings := st.inSettings
	st.mu.Unlock()
	invalidateScriptsSheet(s, inSettings)
}

func scriptsSheetRowIndexByLocalIDLocked(st *scriptsSheetState, localID string) int {
	for i, r := range st.rows {
		if r != nil && r.localID == localID {
			return i
		}
	}
	return -1
}

// scriptsSheetRowValidation 返回逐行校验错误和汇总提示。
func scriptsSheetRowValidation(rows []*scriptsSheetRow) ([]scriptsSheetRowErr, string) {
	errs := make([]scriptsSheetRowErr, len(rows))
	seen := make(map[string]bool, len(rows))
	summary := ""
	for i, r := range rows {
		if r == nil {
			continue
		}
		name := strings.TrimSpace(r.name)
		if name == "" {
			errs[i].name = locale.T("sideScriptsNameEmpty")
			if summary == "" {
				summary = locale.T("sideScriptsNameEmpty")
			}
		} else if seen[name] {
			errs[i].name = locale.T("sideScriptsNameDup")
			if summary == "" {
				summary = locale.T("sideScriptsNameDup")
			}
		} else {
			seen[name] = true
		}
		if strings.TrimSpace(r.command) == "" {
			errs[i].command = locale.T("sideScriptsCommandEmpty")
			if summary == "" {
				summary = locale.T("sideScriptsCommandRequired")
			}
		}
	}
	return errs, summary
}

// scriptsSheetValidation 返回不能保存的原因：名称与命令都不能为空、名称不能重复。
func scriptsSheetValidation(rows []*scriptsSheetRow) string {
	_, summary := scriptsSheetRowValidation(rows)
	return summary
}

// saveScriptsSheet 把弹窗里的列表写回 mcode 的项目级存储，并刷新标题栏菜单与项目页脚本预览。
func saveScriptsSheet(s *chatState) {
	st := getScriptsSheetState(s)
	st.mu.Lock()
	if !st.open || st.saving || st.loading {
		st.mu.Unlock()
		return
	}
	inSettings := st.inSettings
	if note := scriptsSheetValidation(st.rows); note != "" {
		st.err = note
		st.mu.Unlock()
		invalidateScriptsSheet(s, inSettings)
		return
	}
	// 拷贝一份值快照，避免保存期间继续输入与写盘并发读写同一批行。
	scripts := make([]ProjectScript, len(st.rows))
	for i, r := range st.rows {
		scripts[i] = ProjectScript{
			ID:                  r.id,
			Name:                strings.TrimSpace(r.name),
			Command:             strings.TrimSpace(r.command),
			Symbol:              r.symbol,
			RunOnWorktreeCreate: r.runOnCreate,
		}
	}
	threadID := st.threadID
	projectID := st.projectID
	st.saving = true
	st.err = ""
	st.mu.Unlock()
	invalidateScriptsSheet(s, inSettings)

	go func() {
		err := s.client.SetProjectScripts(context.Background(), threadID, scripts)
		st.mu.Lock()
		st.saving = false
		curInSettings := st.inSettings
		if err != nil {
			st.err = locale.T("sideFileSaveFailed", "err", err.Error())
			st.mu.Unlock()
			invalidateScriptsSheet(s, curInSettings)
			return
		}
		st.open = false
		st.inSettings = false
		st.projectID = ""
		st.rows = nil
		st.initial = nil
		st.expandedLocalID = ""
		st.focusNameLocalID = ""
		st.draggingLocalID = ""
		st.dropBeforeLocalID = ""
		st.confirmDiscard = false
		st.measuredHeadH = 0
		st.measuredContentH = 0
		st.measuredFooterH = 0
		st.mu.Unlock()
		modalDragReset(modalDragScriptsSheet)
		s.setToast(locale.T("sideScriptsSavedToast", "count", len(scripts)))
		if curInSettings {
			if cs := currentSettingsWindowState(); cs != nil {
				invalidateSettingsWindow(cs)
			}
		}
		// 复用标题栏脚本的加载入口刷新菜单里的脚本列表，并同步刷新设置页脚本预览。
		s.loadHeaderScripts(threadID)
		refreshProjectScriptsPreviewAfterSave(s, projectID, threadID)
	}()
}

// renderScriptsSheet 渲染脚本编辑弹窗，由标题栏执行命令按钮每帧调用（菜单关闭时也渲染）。
func renderScriptsSheet(c *ui.Context, s *chatState) {
	if s == nil {
		return
	}
	st := getScriptsSheetState(s)
	st.mu.Lock()
	inSettings := st.inSettings
	st.mu.Unlock()
	if inSettings {
		return
	}
	renderScriptsSheetBody(c, s, st, false)
}

// renderSettingsScriptsSheet 在设置窗口中渲染按项目打开的脚本编辑弹窗。
func renderSettingsScriptsSheet(c *ui.Context, s *chatState) {
	if s == nil {
		return
	}
	st := getScriptsSheetState(s)
	st.mu.Lock()
	inSettings := st.inSettings
	st.mu.Unlock()
	if !inSettings {
		return
	}
	renderScriptsSheetBody(c, s, st, true)
}

// scriptsSheetInSettingsOpen 返回设置窗口内是否正打开着脚本编辑弹窗。
func scriptsSheetInSettingsOpen(s *chatState) bool {
	if s == nil {
		return false
	}
	st := getScriptsSheetState(s)
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.open && st.inSettings
}

func scriptsSheetHeightDiffers(a, b float32) bool {
	return a-b > 0.5 || b-a > 0.5
}

func scriptsSheetMonoFont(s *chatState) string {
	return branchPopoverMonoFont(s)
}

func scriptsSheetProjectName(s *chatState, projectID, dir string) string {
	if s != nil && projectID != "" {
		s.mu.Lock()
		for _, p := range s.projects {
			if p.ID == projectID {
				name := strings.TrimSpace(p.Name)
				if name == "" && p.Path != "" {
					name = filepath.Base(p.Path)
				}
				s.mu.Unlock()
				return name
			}
		}
		s.mu.Unlock()
	}
	if dir != "" {
		return filepath.Base(dir)
	}
	return ""
}

func renderScriptsSheetBody(c *ui.Context, s *chatState, st *scriptsSheetState, inSettings bool) {
	st.mu.Lock()
	open := st.open
	loading := st.loading
	rows := append([]*scriptsSheetRow(nil), st.rows...)
	for _, r := range rows {
		ensureScriptsRowLocalIDLocked(st, r)
	}
	dirty := scriptsSheetDirtyLocked(st)
	confirmDiscard := st.confirmDiscard
	saving := st.saving
	errText := st.err
	threadID := st.threadID
	projectID := st.projectID
	dir := st.dir
	expandedLocalID := st.expandedLocalID
	prevHeadH, prevContentH, prevFooterH := st.measuredHeadH, st.measuredContentH, st.measuredFooterH
	st.mu.Unlock()

	if !open {
		RenderConfirmDialog(c, ConfirmDialog{Key: "scripts-sheet-discard-confirm", Open: false})
		modalDragReset(modalDragScriptsSheet)
		return
	}
	if !inSettings {
		// 切换会话后弹窗里的行属于旧会话的项目：直接关掉，避免存到错误的项目。
		s.mu.Lock()
		selected := s.selectedThreadID
		s.mu.Unlock()
		if selected != threadID {
			forceCloseScriptsSheet(s)
			return
		}
	}

	winWidth, winHeight := c.Size()
	maxH := min(scriptsSheetMaxHeight, max(scriptsSheetMinHeight, winHeight-scriptsSheetWindowHeightInset))
	width, height := modalResizeSize(modalDragScriptsSheet, scriptsSheetDefaultWidth, min(scriptsSheetMinHeight, maxH), 360, scriptsSheetMinHeight, winWidth, winHeight)
	if !modalResizeUserHeight(modalDragScriptsSheet) && prevHeadH > 0 && prevContentH > 0 && prevFooterH > 0 {
		height = max(scriptsSheetMinHeight, min(prevHeadH+prevContentH+prevFooterH, maxH))
	}

	rowErrs, note := scriptsSheetRowValidation(rows)
	var headHeight, contentHeight, footerHeight float32
	sortableScope := fmt.Sprintf("scripts-sheet-%p", st)
	projectName := scriptsSheetProjectName(s, projectID, dir)

	Sheet(c, SheetProps{Key: modalDragScriptsSheet, PanelKey: "scripts-sheet", PanelLabel: "scripts-sheet", CardKey: "scripts-sheet-card", Label: "scripts-sheet-card", Open: &open, Width: width, Height: height}, func() {
		ui.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
			// 标题行同时是弹窗的拖拽把手。
			head := modalDragHandle(c, modalDragScriptsSheet, ui.Row(c.Key("scripts-sheet-header")).
				FillWidth().
				Padding(Space4, Space5).
				AlignItems(ui.Center).
				Gap(Space3).
				Shrink(0).
				Children(func() {
					ui.Row(c.Key("scripts-sheet-header-left")).
						Grow(1).
						MinWidth(0).
						AlignItems(ui.Center).
						Gap(Space2).
						Children(func() {
							ui.Text(c, locale.T("sideScriptsTitle")).
								FontSize(uiFont(TypeTitle)).
								FontWeight(600).
								TextColor(ThemePrimaryText(c)).
								SingleLine()
							if projectName != "" {
								Badge(c, "scripts-sheet-project-badge", projectName, ToneNeutral)
							}
						})
					IconButton(c, IconButtonProps{
						Key:     "scripts-sheet-close",
						Icon:    IconX(),
						Label:   locale.T("commonClose"),
						Size:    ControlSM,
						Variant: ButtonGhost,
						OnClick: func() {
							closeScriptsSheet(s)
						},
					}).Shrink(0)
				}))
			ui.Box(c.Key("scripts-sheet-head-rule")).Height(Hairline).Background(ThemeHairline(c)).Shrink(0)
			headHeight = head.Bounds().H + Hairline

			ui.Scroll(c.Key("scripts-sheet-scroll")).
				FillWidth().
				Grow(1).
				MinHeight(0).
				Children(func() {
					content := ui.Column(c.Key("scripts-sheet-content")).
						FillWidth().
						Padding(Space4, Space5).
						Gap(Space3)
					content.Children(func() {
						if loading {
							ui.Row(c.Key("scripts-sheet-loading-wrap")).
								FillWidth().
								Padding(Space4, 0).
								AlignItems(ui.Center).
								Children(func() {
									LoadingIndicator(c, "scripts-sheet-loading", locale.T("sideScriptsLoading"), IconSM, ThemeSecondaryText(c))
								})
							return
						}
						if len(rows) == 0 {
							ui.Column(c.Key("scripts-sheet-empty-card")).
								FillWidth().
								Padding(Space7, Space5).
								Radius(RadiusMD).
								Border(Hairline, ThemeBorder(c)).
								BorderStyle(ui.BorderDashed).
								AlignItems(ui.Center).
								Gap(Space3).
								Children(func() {
									ui.Row(c.Key("scripts-sheet-empty-icon")).
										Size(scriptsSheetEmptyIconBoxSize, scriptsSheetEmptyIconBoxSize).
										Radius(RadiusMD).
										Background(ThemeHover(c)).
										Justify(ui.Center).
										AlignItems(ui.Center).
										Children(func() {
											ui.Icon(c, IconTerminal()).Size(IconLG, IconLG).TextColor(ThemeTertiaryText(c))
										})
									ui.Text(c, locale.T("sideScriptsEmpty")).
										FontSize(uiFont(TypeBody)).
										FontWeight(500).
										TextColor(ThemeSecondaryText(c))
									Button(c.Key("scripts-sheet-add"), ButtonOpts{
										Icon:    IconPlus(),
										Text:    locale.T("sideScriptsAdd"),
										Label:   locale.T("sideScriptsAdd"),
										Variant: ButtonSecondary,
										Size:    ControlSM,
										OnClick: func() {
											addScriptsSheetRow(s)
										},
									})
								})
							return
						}

						listBox := ui.Column(c.Key("scripts-sheet-list")).
							FillWidth().
							Radius(RadiusMD).
							Background(ThemeSurface(c)).
							Border(Hairline, ThemeHairline(c)).
							Clip()
						if _, draggedID := SortableTarget(listBox, sortableScope, ""); draggedID != "" {
							st.mu.Lock()
							before := st.dropBeforeLocalID
							st.dropBeforeLocalID = ""
							st.draggingLocalID = ""
							st.mu.Unlock()
							if before != "" && before != draggedID {
								moveScriptsSheetRow(s, draggedID, before)
							}
						}
						listBox.Children(func() {
							for i, row := range rows {
								if i > 0 {
									ui.Box(c.Key("scripts-sheet-divider-" + row.localID)).
										Height(Hairline).
										FillWidth().
										Background(ThemeHairline(c))
								}
								renderScriptsSheetRow(c, s, st, sortableScope, row, rowErrs[i], row.localID == expandedLocalID)
							}
							ui.Box(c.Key("scripts-sheet-add-divider")).
								Height(Hairline).
								FillWidth().
								Background(ThemeHairline(c))
							addRow := ui.ButtonBase(c.Key("scripts-sheet-add")).
								FillWidth().
								Height(scriptsSheetAddRowHeight).
								Padding(0, Space4).
								Gap(Space2).
								AlignItems(ui.Center).
								Justify(ui.Start).
								Label(locale.T("sideScriptsAdd")).
								Cursor(ui.CursorPointer)
							addFg := ThemeSecondaryText(c)
							if addRow.Hovered() {
								addRow.Background(ThemeHover(c))
								addFg = ThemeAccent(c)
							}
							focusRing(c, addRow)
							addRow.OnClick(func() {
								addScriptsSheetRow(s)
							})
							addRow.Children(func() {
								ui.Icon(c, IconPlus()).Size(IconSM, IconSM).TextColor(addFg)
								ui.Text(c, locale.T("sideScriptsAdd")).FontSize(uiFont(TypeFootnote)).FontWeight(500).TextColor(addFg)
							})
						})
					})
					contentHeight = content.Bounds().H
				})

			ui.Box(c.Key("scripts-sheet-footer-rule")).Height(Hairline).Background(ThemeHairline(c)).Shrink(0)
			footer := ui.Row(c.Key("scripts-sheet-footer")).
				FillWidth().
				Padding(Space3, Space5).
				AlignItems(ui.Center).
				Gap(Space3).
				Shrink(0)
			footer.Children(func() {
				statusText := locale.T("sideScriptsCount", "count", len(rows))
				statusColor := ThemeTertiaryText(c)
				switch {
				case errText != "":
					statusText = errText
					statusColor = ThemeDanger(c)
				case note != "":
					statusText = note
					statusColor = ThemeDanger(c)
				case dirty:
					statusText = locale.T("sideScriptsUnsaved")
					statusColor = ThemeWarning(c)
				}
				ui.Text(c, statusText).
					FontSize(uiFont(TypeFootnote)).
					TextColor(statusColor).
					Grow(1).
					MinWidth(0).
					SingleLine()

				Button(c.Key("scripts-sheet-cancel"), ButtonOpts{
					Text:    locale.T("commonCancel"),
					Label:   locale.T("sideScriptsCancelEdit"),
					Variant: ButtonSecondary,
					OnClick: func() {
						closeScriptsSheet(s)
					},
				})
				saveText := locale.T("commonSave")
				if saving {
					saveText = locale.T("sideScriptsSaving")
				}
				Button(c.Key("scripts-sheet-save"), ButtonOpts{
					Text:     saveText,
					Label:    locale.T("sideScriptsSaveLabel"),
					Disabled: saving || loading || (len(rows) > 0 && note != ""),
					Variant:  ButtonPrimary,
					OnClick: func() {
						saveScriptsSheet(s)
					},
				})
			})
			footerHeight = Hairline + footer.Bounds().H
		})
		modalResizeGripsMin(c, modalDragScriptsSheet, width, height, 360, scriptsSheetMinHeight)
	})

	st.mu.Lock()
	stillOpen := st.open
	measureChanged := stillOpen && (scriptsSheetHeightDiffers(st.measuredHeadH, headHeight) ||
		scriptsSheetHeightDiffers(st.measuredContentH, contentHeight) ||
		scriptsSheetHeightDiffers(st.measuredFooterH, footerHeight))
	if stillOpen {
		st.measuredHeadH = headHeight
		st.measuredContentH = contentHeight
		st.measuredFooterH = footerHeight
	}
	st.mu.Unlock()
	if measureChanged && !modalResizeUserHeight(modalDragScriptsSheet) {
		c.Invalidate()
	}

	if !open && !confirmDiscard {
		closeScriptsSheet(s)
	}
	RenderConfirmDialog(c, ConfirmDialog{
		Key:             "scripts-sheet-discard-confirm",
		Open:            confirmDiscard,
		Tone:            ConfirmDanger,
		Title:           locale.T("sideScriptsDiscardTitle"),
		Body:            locale.T("sideScriptsDiscardBody"),
		ConfirmLabel:    locale.T("sideScriptsDiscardConfirm"),
		CancelLabel:     locale.T("sideScriptsContinueEdit"),
		CancelAutoFocus: true,
		OnConfirm: func() {
			forceCloseScriptsSheet(s)
		},
		OnCancel: func() {
			st.mu.Lock()
			st.confirmDiscard = false
			curInSettings := st.inSettings
			st.mu.Unlock()
			invalidateScriptsSheet(s, curInSettings)
		},
	})
}

func renderScriptsDropIndicator(c *ui.Context, key string) {
	ui.Box(c.Key(key)).
		FillWidth().
		Height(Space0).
		Background(ThemeAccent(c))
}

func renderScriptsSheetTextInput(c *ui.Context, key string, value *string, label, placeholder, monoFont string, autoFocus bool) {
	row := ui.Row(c.Key(key+"-wrap")).
		FillWidth().
		Height(ControlMD).
		Radius(RadiusMD).
		Padding(0, Space3).
		AlignItems(ui.Center).
		Background(ThemeSurfaceRaised(c))

	var inputEl ui.Element
	row.Children(func() {
		in := ui.TextInput(c.Key(key), value).
			Placeholder(placeholder).
			PlaceholderColor(ThemeTertiaryText(c)).
			TextColor(ThemePrimaryText(c)).
			BorderWidth(0).
			Background(ui.Transparent).
			Padding(0).
			Grow(1)
		if monoFont != "" {
			in.Font(monoFont).FontSize(uiFont(TypeCode))
		} else {
			in.FontSize(uiFont(TypeBody))
		}
		if label != "" {
			in.Label(label)
		}
		if row.Clicked() || autoFocus {
			in.Focus()
		}
		if autoFocus {
			in.AutoFocus()
		}
		inputEl = in
	})
	row.Border(Hairline, inputBorderColor(inputEl.Focused(), row.Hovered(), false, windowActiveFor(c), inputColors{
		border: ThemeBorder(c),
		strong: ThemeOverlay(c, 0.22),
		accent: ThemeAccent(c),
	}))
}

// renderScriptsSheetRow 渲染脚本弹窗里的一行：收起态为把手 + 名称/等宽命令 + hover 删除按钮，点击展开手风琴编辑。
func renderScriptsSheetRow(c *ui.Context, s *chatState, st *scriptsSheetState, sortableScope string, row *scriptsSheetRow, rowErr scriptsSheetRowErr, expanded bool) {
	if row == nil {
		return
	}
	localID := row.localID
	monoFont := scriptsSheetMonoFont(s)
	hasErr := rowErr.name != "" || rowErr.command != ""

	item := ui.Column(c.Key("scripts-sheet-row-" + localID)).FillWidth()
	draggedID, droppedID := SortableTarget(item, sortableScope, localID)
	dropTarget := draggedID != "" && draggedID != localID
	if dropTarget {
		st.mu.Lock()
		st.dropBeforeLocalID = localID
		st.mu.Unlock()
	}
	if droppedID != "" {
		st.mu.Lock()
		st.dropBeforeLocalID = ""
		st.draggingLocalID = ""
		st.mu.Unlock()
		moveScriptsSheetRow(s, droppedID, localID)
	}
	st.mu.Lock()
	wasDragging := st.draggingLocalID == localID
	st.mu.Unlock()

	item.Children(func() {
		if dropTarget {
			renderScriptsDropIndicator(c, "scripts-sheet-drop-top-"+localID)
		}

		summary := ui.Row(c.Key("scripts-sheet-row-summary-"+localID)).
			FillWidth().
			MinHeight(scriptsSheetRowMinHeight).
			Padding(Space3, Space4).
			Gap(Space3).
			AlignItems(ui.Center).
			Cursor(ui.CursorPointer)
		if expanded || summary.Hovered() {
			summary.Background(ThemeHover(c))
		}

		var childHandledClick bool
		var gripHovered, gripDragging bool
		summary.Children(func() {
			gripLabel := locale.T("sideScriptsReorder")
			if strings.TrimSpace(row.name) != "" {
				gripLabel = locale.T("sideScriptsReorderNamed", "name", strings.TrimSpace(row.name))
			}
			grip := ui.Row(c.Key("scripts-sheet-grip-" + localID)).
				Width(scriptsSheetDragHandleWidth).
				Height(ControlSM).
				Justify(ui.Center).
				AlignItems(ui.Center).
				Cursor(ui.CursorGrab).
				Label(gripLabel).
				Tooltip(locale.T("sideScriptsReorder")).
				Shrink(0)
			SortableSource(grip, sortableScope, localID)
			gripHovered = grip.Hovered()
			gripDragging = grip.Dragging()
			if gripDragging {
				st.mu.Lock()
				st.draggingLocalID = localID
				st.mu.Unlock()
			} else if wasDragging {
				st.mu.Lock()
				if st.draggingLocalID == localID {
					st.draggingLocalID = ""
				}
				st.mu.Unlock()
			}
			gripColor := ThemeTertiaryText(c)
			if gripHovered || expanded || summary.Hovered() {
				gripColor = ThemeSecondaryText(c)
			} else {
				grip.Opacity(scriptsSheetDragHandleRestOpacity)
			}
			grip.Children(func() {
				ui.Icon(c, iconQueueGrip).Size(IconSM, IconSM).TextColor(gripColor)
			})

			ui.Column(c.Key("scripts-sheet-row-main-" + localID)).
				Grow(1).
				MinWidth(0).
				Gap(Space0).
				Children(func() {
					ui.Row(c.Key("scripts-sheet-row-top-" + localID)).
						FillWidth().
						AlignItems(ui.Center).
						Gap(Space2).
						Children(func() {
							displayName := strings.TrimSpace(row.name)
							if displayName == "" {
								displayName = locale.T("sideScriptsUnnamed")
							}
							ui.Text(c, displayName).
								FontSize(uiFont(TypeBody)).
								FontWeight(500).
								TextColor(ThemePrimaryText(c)).
								SingleLine()
							if row.runOnCreate {
								Badge(c, "scripts-sheet-wt-"+localID, locale.T("sideScriptsRunOnWorktreeBadge"), ToneAccent)
							}
							if hasErr {
								Badge(c, "scripts-sheet-err-badge-"+localID, locale.T("sideScriptsIncompleteBadge"), ToneDanger)
							}
						})
					displayCmd := strings.TrimSpace(row.command)
					cmdColor := ThemeSecondaryText(c)
					if displayCmd == "" {
						displayCmd = locale.T("sideScriptsNoCommand")
						cmdColor = ThemeTertiaryText(c)
					}
					ui.Text(c, displayCmd).
						Font(monoFont).
						FontSize(uiFont(TypeCode)).
						TextColor(cmdColor).
						SingleLine()
				})

			ui.Row(c.Key("scripts-sheet-row-actions-" + localID)).
				AlignItems(ui.Center).
				Gap(Space1).
				Shrink(0).
				Children(func() {
					showDelete := summary.Hovered() || summary.FocusWithin() || expanded
					delWrap := ui.Box(c.Key("scripts-sheet-remove-wrap-"+localID)).
						Size(ControlSM, ControlSM).
						Shrink(0)
					if !showDelete {
						delWrap.Opacity(0)
					}
					delWrap.Children(func() {
						delBtn := ui.ButtonBase(c.Key("scripts-sheet-remove-"+localID)).
							Size(ControlSM, ControlSM).
							Radius(RadiusSM).
							Center().
							Label(locale.T("sideScriptsDelete")).
							Tooltip(locale.T("sideScriptsDelete")).
							Cursor(ui.CursorPointer)
						fg := ThemeSecondaryText(c)
						bg := ui.Transparent
						switch {
						case delBtn.Pressed():
							bg = ThemeDanger(c).Alpha(dangerPressAlpha)
							fg = ThemeDanger(c)
						case delBtn.Hovered():
							bg = ThemeDanger(c).Alpha(dangerHoverAlpha)
							fg = ThemeDanger(c)
						}
						delBtn.Background(bg)
						focusRing(c, delBtn)
						delBtn.OnClick(func() {
							childHandledClick = true
							removeScriptsSheetRow(s, row)
						})
						delBtn.Children(func() {
							ui.Icon(c, IconTrash2()).Size(IconSM, IconSM).TextColor(fg)
						})
						if delBtn.Hovered() || delBtn.Pressed() {
							childHandledClick = true
						}
					})
					chevIcon := IconChevronRight()
					if expanded {
						chevIcon = IconChevronDown()
					}
					ui.Icon(c, chevIcon).Size(IconSM, IconSM).TextColor(ThemeTertiaryText(c))
				})
		})

		if gripDragging {
			item.Opacity(KanbanDragSourceOpacity)
		}

		if summary.Clicked() && !childHandledClick && !gripHovered && !gripDragging {
			toggleScriptsSheetRow(s, localID)
		}

		if expanded {
			st.mu.Lock()
			focusName := st.focusNameLocalID == localID
			if focusName {
				st.focusNameLocalID = ""
			}
			inSettings := st.inSettings
			st.mu.Unlock()

			ui.Column(c.Key("scripts-sheet-editor-"+localID)).
				FillWidth().
				Padding(Space3, Space4, Space4, Space4).
				Gap(Space3).
				Background(ThemeSurfaceCanvas(c)).
				BorderWidth(Hairline, 0, 0, 0).
				BorderColor(ThemeHairline(c)).
				Transition(motionCollapse(c)).
				Children(func() {
					ui.Column(c.Key("scripts-sheet-name-group-" + localID)).FillWidth().Gap(Space1).Children(func() {
						ui.Text(c, locale.T("sideScriptsNameLabel")).FontSize(uiFont(TypeFootnote)).FontWeight(500).TextColor(ThemeSecondaryText(c))
						renderScriptsSheetTextInput(c, "scripts-sheet-name-"+localID, &row.name, locale.T("sideScriptsNameLabel"), locale.T("sideScriptsNamePlaceholder"), "", focusName)
						if rowErr.name != "" {
							ui.Text(c, rowErr.name).FontSize(uiFont(TypeCaption)).TextColor(ThemeDanger(c))
						}
					})
					ui.Column(c.Key("scripts-sheet-cmd-group-" + localID)).FillWidth().Gap(Space1).Children(func() {
						ui.Text(c, locale.T("sideScriptsCommandLabel")).FontSize(uiFont(TypeFootnote)).FontWeight(500).TextColor(ThemeSecondaryText(c))
						renderScriptsSheetTextInput(c, "scripts-sheet-command-"+localID, &row.command, locale.T("sideScriptsCommandA11y"), locale.T("sideScriptsCommandPlaceholder"), monoFont, false)
						if rowErr.command != "" {
							ui.Text(c, rowErr.command).FontSize(uiFont(TypeCaption)).TextColor(ThemeDanger(c))
						}
					})
					ui.Row(c.Key("scripts-sheet-row-flags-"+localID)).
						FillWidth().
						Padding(Space1, 0, 0, 0).
						AlignItems(ui.Center).
						Justify(ui.SpaceBetween).
						Gap(Space3).
						Children(func() {
							ui.Text(c, locale.T("sideScriptsRunOnCreate")).FontSize(uiFont(TypeBody)).TextColor(ThemePrimaryText(c))
							Switch(c, "scripts-sheet-run-on-create-"+localID, &row.runOnCreate, locale.T("sideScriptsRunOnCreateToggle"), func(bool) {
								invalidateScriptsSheet(s, inSettings)
							})
						})
				})
		}
	})
}
