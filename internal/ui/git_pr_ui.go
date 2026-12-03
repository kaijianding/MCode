package mcodeui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"mcode/internal/git"
	"mcode/internal/locale"
)

// PR 只读查看弹窗：左列是当前仓库开放的 PR/MR 列表，右侧是选中项的详情。
// 浏览之外支持批准、要求修改和合并。

const (
	// gitPRListLimit 是一次读取的 PR/MR 条数上限。
	gitPRListLimit = 30
	// gitPRDialogWidth 是弹窗卡片的宽度；窗口更窄时按窗口宽度收缩。
	gitPRDialogWidth float32 = 1040
	// gitPRListPaneWidth 是左侧列表列宽度。
	gitPRListPaneWidth float32 = 280
	// gitPRConflictFilesShown 是详情里最多展开的冲突文件数，其余折叠成一行。
	gitPRConflictFilesShown = 8
)

// gitPRClient 是 PR 只读弹窗需要的后端能力，由 app.Client 实现。
// 这里用小接口加类型断言接入，不往 ui/client.go 的大接口上加方法。
type gitPRClient interface {
	// GitPRList 按查询条件列出会话所在仓库的 PR/MR。
	GitPRList(ctx context.Context, threadID string, q git.PRListQuery) ([]git.PRSummary, error)
	// GitPRDetail 读取单条 PR/MR 的详情。
	GitPRDetail(ctx context.Context, threadID string, number int) (git.PRDetail, error)
}

type gitPRActionClient interface {
	GitPRMerge(ctx context.Context, threadID string, number int, method string) error
}

// gitPRConflictClient 是预演冲突文件与创建冲突解决 worktree 需要的后端能力。
type gitPRConflictClient interface {
	GitPRConflicts(ctx context.Context, threadID string, number int, base string) ([]string, error)
	GitPRResolveWorktree(ctx context.Context, threadID string, number int, head, base string) (string, error)
	GitPRCleanupWorktree(ctx context.Context, threadID string, number int) (string, error)
}

// gitPRCheckoutClient 检出 PR 分支到独立 worktree。
type gitPRCheckoutClient interface {
	GitPRCheckoutWorktree(ctx context.Context, threadID string, number int, head string, crossRepo bool) (string, error)
}

// gitPRDefaultViewClient 按当前账号在仓库中的角色返回 PR 列表默认视图。
type gitPRDefaultViewClient interface {
	GitPRDefaultView(ctx context.Context, threadID string) string
}

// gitPRDialogState 是 PR 弹窗的状态，按 chatState 附加（与 chatFindStates 的做法一致）。
type gitPRDialogState struct {
	mu sync.Mutex

	open     bool
	threadID string // 列表所属会话，切换会话后弹窗作废

	listLoading  bool
	listErr      string
	prs          []git.PRSummary
	query        string
	view         string // 空值表示还没决定，拉取列表前由默认视图接口决定
	prState      string // 空值或 "open" 表示开放，另有 "merged" / "closed"
	filterAuthor string
	filterLabel  string
	filterBase   string
	hideDraft    bool
	filterOpen   bool
	authorOpts   []string
	labelOpts    []string
	baseOpts     []string

	selected          int    // 选中项编号，0 表示还没选
	tab               string // "" 表示概览，"changes" 表示改动
	detailLoading     bool
	detailErr         string
	detail            *git.PRDetail
	actionBusy        string
	actionErr         string
	mergeConfirm      string
	mergeMethod       string
	mergeMenuOpen     bool
	moreMenuOpen      bool
	statusDetailsOpen bool
	checksOpen        bool

	conflictNumber  int // 冲突结果对应的 PR 编号，0 表示没有结果
	conflictFiles   []string
	conflictLoading bool
	conflictErr     string

	listSeq     uint64 // 递增序号，丢弃过期的异步结果
	detailSeq   uint64
	conflictSeq uint64
}

func (st *gitPRDialogState) resetActions() {
	st.actionBusy, st.actionErr, st.mergeConfirm = "", "", ""
	st.mergeMenuOpen = false
	st.moreMenuOpen = false
}

// resetConflictsLocked 作废旧冲突结果；调用方需持有 st.mu。
func (st *gitPRDialogState) resetConflictsLocked() {
	st.conflictNumber = 0
	st.conflictFiles = nil
	st.conflictLoading = false
	st.conflictErr = ""
	st.conflictSeq++
}

var (
	gitPRDialogMu     sync.Mutex
	gitPRDialogStates = make(map[*chatState]*gitPRDialogState)
)

// getGitPRDialogState 取得或初始化指定会话的 PR 弹窗状态。
func getGitPRDialogState(s *chatState) *gitPRDialogState {
	gitPRDialogMu.Lock()
	defer gitPRDialogMu.Unlock()
	st, ok := gitPRDialogStates[s]
	if !ok {
		st = &gitPRDialogState{}
		gitPRDialogStates[s] = st
	}
	return st
}

// gitPRThreadID 返回当前选中的会话 ID。
func (s *chatState) gitPRThreadID() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.selectedThreadID
}

// prClient 从当前会话客户端里取出 PR 读取能力，客户端不支持时返回 false。
func (s *chatState) prClient() (gitPRClient, bool) {
	if s == nil || s.client == nil {
		return nil, false
	}
	client, ok := s.client.(gitPRClient)
	return client, ok
}

// openGitPRDialog 打开弹窗并异步读取开放 PR 列表。
func (s *chatState) openGitPRDialog() {
	if s == nil {
		return
	}
	st := getGitPRDialogState(s)
	threadID := s.gitPRThreadID()
	st.mu.Lock()
	st.open = true
	st.threadID = threadID
	st.prs = nil
	st.query = ""
	st.view = ""
	st.prState = ""
	st.filterAuthor = ""
	st.filterLabel = ""
	st.filterBase = ""
	st.hideDraft = false
	st.filterOpen = false
	st.authorOpts = nil
	st.labelOpts = nil
	st.baseOpts = nil
	st.selected = 0
	st.tab = ""
	st.detail = nil
	st.detailErr = ""
	st.detailLoading = false
	st.mergeMethod = "squash"
	st.statusDetailsOpen = false
	st.checksOpen = false
	st.resetActions()
	st.resetConflictsLocked()
	st.listErr = ""
	st.listSeq++
	st.detailSeq++
	st.mu.Unlock()
	s.invalidate()
	s.fetchGitPRList()
	openGitPRWindow(s)
}

// closeGitPRDialog 关闭 PR 独立窗口与状态，并丢弃在途请求的结果。
func (s *chatState) closeGitPRDialog() {
	if s == nil {
		return
	}
	s.resetGitPRDialogState()
	closeGitPRWindow()
	s.invalidate()
}

// resetGitPRDialogState 清空 PR 窗口的会话状态与在途请求序号，不直接操作窗口句柄。
func (s *chatState) resetGitPRDialogState() {
	if s == nil {
		return
	}
	st := getGitPRDialogState(s)
	st.mu.Lock()
	st.open = false
	st.listLoading = false
	st.detailLoading = false
	st.listErr = ""
	st.detailErr = ""
	st.query = ""
	st.view = ""
	st.prState = ""
	st.filterAuthor = ""
	st.filterLabel = ""
	st.filterBase = ""
	st.hideDraft = false
	st.filterOpen = false
	st.authorOpts = nil
	st.labelOpts = nil
	st.baseOpts = nil
	st.selected = 0
	st.tab = ""
	st.detail = nil
	st.statusDetailsOpen = false
	st.checksOpen = false
	st.resetActions()
	st.resetConflictsLocked()
	st.listSeq++
	st.detailSeq++
	st.mu.Unlock()
}

// refreshGitPRList 重新读取列表；弹窗没打开时什么也不做。
func (s *chatState) refreshGitPRList() {
	st := getGitPRDialogState(s)
	st.mu.Lock()
	open := st.open
	st.mu.Unlock()
	if !open {
		return
	}
	s.fetchGitPRList()
}

// fetchGitPRList 在后台读取开放 PR 列表；只保留最后一次请求的结果。
func (s *chatState) fetchGitPRList() {
	st := getGitPRDialogState(s)
	client, ok := s.prClient()
	if !ok {
		st.mu.Lock()
		st.listLoading = false
		st.listErr = locale.T("gitPRListUnsupported")
		st.mu.Unlock()
		s.invalidate()
		return
	}

	threadID := s.gitPRThreadID()
	st.mu.Lock()
	st.listLoading = true
	st.listSeq++
	seq := st.listSeq
	view := st.view
	prState := st.prState
	st.mu.Unlock()
	s.invalidate()

	go func() {
		if view == "" {
			if dvc, ok := s.client.(gitPRDefaultViewClient); ok {
				view = dvc.GitPRDefaultView(context.Background(), threadID)
			}
			if view == "" {
				view = git.PRViewAll
			}
			st.mu.Lock()
			if st.listSeq != seq {
				// 弹窗已关闭或有更新的请求：丢弃这次结果。
				st.mu.Unlock()
				return
			}
			if st.view == "" {
				st.view = view
			} else {
				view = st.view
			}
			st.mu.Unlock()
		}

		prs, err := client.GitPRList(context.Background(), threadID, git.PRListQuery{
			View:  view,
			State: prState,
			Limit: gitPRListLimit,
		})
		st.mu.Lock()
		if st.listSeq != seq {
			// 弹窗已关闭或有更新的请求：丢弃这次结果。
			st.mu.Unlock()
			return
		}
		st.listLoading = false
		autoSelect := 0
		if err != nil {
			st.listErr = locale.T("gitPRListFailed", "err", err.Error())
		} else {
			st.prs = prs
			st.listErr = ""
			st.authorOpts, st.labelOpts, st.baseOpts = collectGitPRFilterOptions(prs)
			// 刷新后选中项已不在列表里，清掉右侧详情。
			found := false
			for _, pr := range prs {
				if pr.Number == st.selected {
					found = true
					break
				}
			}
			if !found {
				st.selected = 0
				st.tab = ""
				st.detail = nil
				st.detailErr = ""
				st.detailLoading = false
				st.statusDetailsOpen = false
				st.checksOpen = false
				st.detailSeq++
				st.resetActions()
				st.resetConflictsLocked()
			}
			// 列表加载完成时没有选中项就自动选中第一条，只在这里做一次。
			if st.selected == 0 && len(prs) > 0 {
				autoSelect = prs[0].Number
			}
		}
		st.mu.Unlock()
		if autoSelect > 0 {
			s.selectGitPR(autoSelect)
			return
		}
		s.invalidate()
	}()
}

// selectGitPR 选中一条 PR 并异步读取详情。
func (s *chatState) selectGitPR(number int) {
	if s == nil || number <= 0 {
		return
	}
	st := getGitPRDialogState(s)
	st.mu.Lock()
	if !st.open {
		st.mu.Unlock()
		return
	}
	st.selected = number
	st.tab = ""
	st.detail = nil
	st.detailErr = ""
	st.detailLoading = true
	st.statusDetailsOpen = false
	st.checksOpen = false
	st.resetActions()
	st.resetConflictsLocked()
	st.detailSeq++
	seq := st.detailSeq
	st.mu.Unlock()
	s.invalidate()
	s.fetchGitPRDetail(number, seq)
}

func gitPRActionsVisible(detail git.PRDetail) bool {
	state := strings.ToLower(strings.TrimSpace(detail.State))
	return state == "open" || state == "opened" || state == "draft"
}

func gitPRMergeBlocked(detail git.PRDetail) bool {
	return strings.EqualFold(strings.TrimSpace(detail.Mergeable), "CONFLICTING")
}

func gitPRSuccessToast(kind string) string {
	switch kind {
	case "approve":
		return locale.T("gitPRApproved")
	case "comment":
		return locale.T("gitPRCommentSubmitted")
	case "request-changes":
		return locale.T("gitPRChangesRequestedDone")
	case "merge":
		return locale.T("gitPRMerged")
	default:
		return ""
	}
}

func (s *chatState) runGitPRAction(kind, method string) {
	client, ok := s.client.(gitPRActionClient)
	if !ok {
		return
	}
	st := getGitPRDialogState(s)
	st.mu.Lock()
	if !st.open || st.selected == 0 || st.detail == nil || st.actionBusy != "" || !gitPRActionsVisible(*st.detail) || kind != "merge" || method == "" || gitPRMergeBlocked(*st.detail) {
		st.mu.Unlock()
		return
	}
	number, threadID, seq := st.selected, st.threadID, st.detailSeq
	st.actionBusy, st.actionErr = kind, ""
	st.mu.Unlock()
	s.invalidate()
	go func() {
		var cleanupCh chan struct{}
		err := client.GitPRMerge(context.Background(), threadID, number, method)
		if cleanup, ok := s.client.(gitPRConflictClient); err == nil && ok {
			cleanupCh = make(chan struct{})
			go func() {
				<-cleanupCh
				reason, err := cleanup.GitPRCleanupWorktree(context.Background(), threadID, number)
				if err != nil {
					s.setToast(err.Error())
				} else if reason != "" {
					s.setToast(locale.T("gitPRWorktreeKept", "number", number, "reason", reason))
				}
			}()
		}
		st.mu.Lock()
		if !st.open || st.detailSeq != seq || st.selected != number {
			st.mu.Unlock()
			if cleanupCh != nil {
				close(cleanupCh)
			}
			return
		}
		st.actionBusy = ""
		if err != nil {
			st.actionErr = err.Error()
			st.mu.Unlock()
			if cleanupCh != nil {
				close(cleanupCh)
			}
			s.invalidate()
			return
		}
		st.resetActions()
		st.detailLoading = true
		st.detailSeq++
		seq = st.detailSeq
		st.mu.Unlock()
		if msg := gitPRSuccessToast(kind); msg != "" {
			s.setToast(msg)
		}
		if cleanupCh != nil {
			close(cleanupCh)
		}
		s.invalidate()
		s.fetchGitPRDetail(number, seq)
		s.fetchGitPRList()
		s.gitChanged(threadID)
	}()
}

// runGitPRResolve 在独立 worktree 里解决冲突，并切到新建的会话。
func (s *chatState) runGitPRResolve() {
	client, ok := s.client.(gitPRConflictClient)
	if !ok {
		return
	}
	st := getGitPRDialogState(s)
	st.mu.Lock()
	if !st.open || st.selected == 0 || st.detail == nil || st.actionBusy != "" || !gitPRActionsVisible(*st.detail) || !gitPRMergeBlocked(*st.detail) || st.detail.CrossRepo {
		st.mu.Unlock()
		return
	}
	detail := *st.detail
	number, threadID, seq := st.selected, st.threadID, st.detailSeq
	st.actionBusy, st.actionErr = "resolve", ""
	st.mu.Unlock()
	s.invalidate()
	go func() {
		path, err := client.GitPRResolveWorktree(context.Background(), threadID, number, detail.HeadBranch, detail.BaseBranch)
		newID := ""
		if err == nil {
			prompt := fmt.Sprintf("这个 worktree 正在把 origin/%s 合并进 PR #%d 的分支 %s，出现了冲突。请逐个解决冲突文件，保持双方意图，跑相关测试，然后完成合并提交。不要推送。", detail.BaseBranch, number, detail.HeadBranch)
			newID, err = s.createGitPRThread(threadID, number, path, locale.T("gitPRResolveThreadTitle", "number", number), prompt)
		}
		s.finishGitPRThreadAction(st, seq, number, newID, err)
	}()
}

// runGitPRCheckout 把 PR 分支检出到独立 worktree，并切到新建的会话。
func (s *chatState) runGitPRCheckout() { s.runGitPRCheckoutThread("checkout") }

// GitPRAIReviewPrompt 是审查会话的首条消息，参数依次为 PR 编号、标题与三处 base 分支。
const GitPRAIReviewPrompt = `请审查 PR #%d「%s」。这个 worktree 已检出 PR 分支，base 是 origin/%s（需要时先 git fetch origin %s），用 git diff origin/%s...HEAD 查看改动，按需阅读相关代码。审查回答三件事：1）这个 PR 是否有必要（解决什么问题，是否已有实现或重复）；2）改动有什么真实问题（缺陷、安全、数据丢失、逻辑错误，不报风格）；3）能否合并。不要修改文件、不要提交、不要推送，也不要用 gh 或 glab 发表评论。最后输出一个 ` + "```" + `pr-review 代码块，内容是 JSON 对象：{"verdict":"merge|fix|comment|close","reason":"一句话：能否合并及理由","comments":[{"path":"仓库相对路径","line":新文件行号,"severity":"blocking|suggestion","headline":"一句话问题","impact":"不改的后果","fix":"具体改法","patch":"可选，unified diff 片段，最多 8 行"}]}。其中 merge=有必要、没有问题、可直接合并；fix=有必要，但有明确问题，应由我们让 agent 修好、复审后再合并；comment=问题涉及设计取舍或改动较大，需要作者修改；close=没有必要，不建议合并。severity=blocking 表示合并前必须解决，suggestion 表示可以不改。要求 headline 不超过 30 字，impact 和 fix 各一两句；line 必须落在 diff 改动范围内；最多 10 条；没有问题时 comments 输出 []。`

// runGitPRAIReview 检出 PR 分支，在新会话里让 agent 直接开始审查。
func (s *chatState) runGitPRAIReview() { s.runGitPRCheckoutThread("ai-review") }

// runGitPRCheckoutThread 检出 PR 分支到独立 worktree 并切到新会话；ai-review 额外发送审查指令。
func (s *chatState) runGitPRCheckoutThread(kind string) {
	client, ok := s.client.(gitPRCheckoutClient)
	if !ok {
		return
	}
	st := getGitPRDialogState(s)
	st.mu.Lock()
	if !st.open || st.selected == 0 || st.detail == nil || st.actionBusy != "" || !gitPRActionsVisible(*st.detail) {
		st.mu.Unlock()
		return
	}
	detail := *st.detail
	number, threadID, seq := st.selected, st.threadID, st.detailSeq
	st.actionBusy, st.actionErr = kind, ""
	st.mu.Unlock()
	s.invalidate()
	go func() {
		path, err := client.GitPRCheckoutWorktree(context.Background(), threadID, number, detail.HeadBranch, detail.CrossRepo)
		newID := ""
		if err == nil {
			title, prompt := fmt.Sprintf("PR #%d", number), ""
			if kind == "ai-review" {
				title = locale.T("gitPRReviewThreadTitle", "number", number)
				prompt = fmt.Sprintf(GitPRAIReviewPrompt, number, detail.Title, detail.BaseBranch, detail.BaseBranch, detail.BaseBranch)
			}
			newID, err = s.createGitPRThread(threadID, number, path, title, prompt)
		}
		if !s.finishGitPRThreadAction(st, seq, number, newID, err) {
			return
		}
		// AI 审查会话建好后直接停在该 PR 的改动视图，回合结束时自动导入审查意见。
		if kind == "ai-review" && s.gitPRThreadID() == newID {
			openReviewPR(s, number)
			if dp := getDiffPanelState(s); dp != nil {
				diffPanelMu.Lock()
				dp.prAIAuto = true
				diffPanelMu.Unlock()
			}
		}
	}()
}

// finishGitPRThreadAction 处理 PR 新建会话后的弹窗收尾；只要 newID 非空就会保留会话并切入，错误改以 Toast 提示。
func (s *chatState) finishGitPRThreadAction(st *gitPRDialogState, seq uint64, number int, newID string, err error) bool {
	st.mu.Lock()
	if !st.open || st.detailSeq != seq || st.selected != number {
		open := st.open
		st.mu.Unlock()
		if newID != "" {
			s.notifyStaleGitPRThread(open, number, newID)
			if err != nil {
				s.setToast(err.Error())
			}
		}
		return false
	}
	st.actionBusy = ""
	if err != nil && newID == "" {
		st.actionErr = err.Error()
		st.mu.Unlock()
		s.invalidate()
		return false
	}
	st.mu.Unlock()
	if newID != "" {
		s.closeGitPRDialog()
		s.selectThread(newID)
	}
	if err != nil {
		s.setToast(err.Error())
	}
	return newID != ""
}

// notifyStaleGitPRThread 处理新建 PR 会话完成时弹窗已关闭或切到别的 PR 的情况。
func (s *chatState) notifyStaleGitPRThread(open bool, number int, newID string) {
	if newID == "" {
		return
	}
	if !open {
		s.selectThread(newID)
		return
	}
	s.setToast(locale.T("gitPRChatCreated", "number", number))
}

// createGitPRThread 在 PR 所属项目新建普通会话，命名后切到 worktree，并按需发送首条消息。
func (s *chatState) createGitPRThread(threadID string, number int, path, title, prompt string) (string, error) {
	s.mu.Lock()
	th, ok := s.threadSnapshotLocked(threadID)
	s.mu.Unlock()
	if !ok || th.ProjectID == "" {
		return "", fmt.Errorf("%s", locale.T("gitPRProjectNotFound"))
	}
	opts := s.newThreadOptions(th.ProjectID)
	opts.Provisional = false
	id, err := s.client.CreateThreadWithOptions(context.Background(), th.ProjectID, opts)
	if err != nil {
		return "", err
	}
	if err := s.client.RenameThread(id, title); err != nil {
		_ = s.client.DeleteThread(id)
		return "", err
	}
	if err := s.client.GitSwitchWorktree(context.Background(), id, path); err != nil {
		_ = s.client.DeleteThread(id)
		return "", err
	}
	if prompt != "" {
		if _, err := s.client.Send(context.Background(), id, prompt); err != nil {
			// 会话已切入 PR worktree，删除会连带清理可能复用的 PR worktree 及其本地改动。
			_ = s.refreshProjectThreads(context.Background(), th.ProjectID)
			return id, fmt.Errorf("%s", locale.T("gitPRChatSendFailed", "err", err.Error()))
		}
	}
	// 让新会话出现在侧栏；列表刷新失败不影响已经切过去的会话。
	_ = s.refreshProjectThreads(context.Background(), th.ProjectID)
	return id, nil
}

// fetchGitPRDetail 在后台读取详情；序号变化后旧结果直接丢弃。
func (s *chatState) fetchGitPRDetail(number int, seq uint64) {
	st := getGitPRDialogState(s)
	client, ok := s.prClient()
	if !ok {
		st.mu.Lock()
		if st.detailSeq == seq {
			st.detailLoading = false
			st.detailErr = locale.T("gitPRDetailUnsupported")
		}
		st.mu.Unlock()
		s.invalidate()
		return
	}

	threadID := s.gitPRThreadID()
	go func() {
		detail, err := client.GitPRDetail(context.Background(), threadID, number)
		st.mu.Lock()
		if st.detailSeq != seq {
			st.mu.Unlock()
			return
		}
		st.detailLoading = false
		needConflicts := false
		conflictBase := ""
		if err != nil {
			st.detailErr = locale.T("gitPRDetailFailed", "err", err.Error())
			st.resetConflictsLocked()
		} else {
			loaded := detail
			st.detail = &loaded
			st.detailErr = ""
			st.resetConflictsLocked()
			if gitPRMergeBlocked(loaded) {
				needConflicts = true
				conflictBase = loaded.BaseBranch
			}
		}
		st.mu.Unlock()
		s.invalidate()
		if needConflicts {
			s.fetchGitPRConflicts(number, conflictBase, seq)
		}
	}()
}

// fetchGitPRConflicts 在后台预演合并冲突；编号或序号变化后旧结果直接丢弃。
func (s *chatState) fetchGitPRConflicts(number int, base string, detailSeq uint64) {
	st := getGitPRDialogState(s)
	client, ok := s.client.(gitPRConflictClient)
	if !ok {
		st.mu.Lock()
		if st.detailSeq == detailSeq && st.selected == number {
			st.conflictNumber = number
			st.conflictLoading = false
			st.conflictErr = locale.T("gitPRConflictsUnsupported")
		}
		st.mu.Unlock()
		s.invalidate()
		return
	}

	threadID := s.gitPRThreadID()
	st.mu.Lock()
	if st.detailSeq != detailSeq || st.selected != number {
		st.mu.Unlock()
		return
	}
	st.conflictNumber = number
	st.conflictLoading = true
	st.conflictErr = ""
	st.conflictFiles = nil
	st.conflictSeq++
	seq := st.conflictSeq
	st.mu.Unlock()
	s.invalidate()

	go func() {
		files, err := client.GitPRConflicts(context.Background(), threadID, number, base)
		st.mu.Lock()
		if st.conflictSeq != seq || st.detailSeq != detailSeq || st.selected != number || st.conflictNumber != number {
			st.mu.Unlock()
			return
		}
		st.conflictLoading = false
		if err != nil {
			st.conflictErr = err.Error()
		} else {
			st.conflictFiles = files
		}
		st.mu.Unlock()
		s.invalidate()
	}()
}

// renderGitPRWindow 渲染 PR 独立窗口的内容。
func renderGitPRWindow(c *ui.Context, s *chatState) {
	applyAppTheme(c)
	if s == nil {
		return
	}
	st := getGitPRDialogState(s)
	st.mu.Lock()
	open := st.open
	listLoading := st.listLoading
	listErr := st.listErr
	prs := append([]git.PRSummary(nil), st.prs...)
	selected := st.selected
	detailLoading := st.detailLoading
	detailErr := st.detailErr
	var detail *git.PRDetail
	if st.detail != nil {
		loaded := *st.detail
		detail = &loaded
	}
	st.mu.Unlock()

	if !open {
		return
	}

	_, winH := c.Size()
	contentH := max(0, winH-beeWindowStripHeight-2*Space5)

	ui.Column(c.Key("git-pr-window-root")).
		Label(locale.T("gitPRWindow")).
		Fill().
		Background(ThemeWindowBg(c)).
		Clip().
		Gap(0).
		Children(func() {
			if c.Shortcut(0, ui.KeyEscape) {
				s.closeGitPRDialog()
				return
			}

			stripLeading, stripTrailing := beeWindowStripInsets(titleBarGOOS, c.TitleBar())
			ui.Row(c.Key("git-pr-window-strip")).
				DragWindow().
				FillWidth().
				Height(beeWindowStripHeight).
				AlignItems(ui.Center).
				Padding(0, stripTrailing, 0, stripLeading).
				Gap(Space2).
				BorderWidth(0, 0, Hairline, 0).
				BorderColor(ThemeBorder(c)).
				Children(func() {
					ui.Text(c, "Pull Request").
						FontSize(uiFont(TypeTitle)).
						FontWeight(600).
						TextColor(ThemePrimaryText(c)).
						SingleLine()
					ui.Spacer(c)
					IconButton(c, IconButtonProps{
						Key:     "modal-git-pr-refresh",
						Icon:    IconRefreshCw(),
						Label:   locale.T("gitRefresh"),
						Variant: ButtonGhost,
						Loading: listLoading,
						OnClick: func() { s.refreshGitPRList() },
					})
				})

			ui.Column(c.Key("git-pr-window-body")).
				Grow(1).
				MinHeight(0).
				FillWidth().
				Padding(Space5).
				Children(func() {
					ui.Row(c.Key("modal-git-pr-body")).
						Label(locale.T("gitPRContentArea")).
						FillWidth().
						Gap(Space4).
						AlignItems(ui.Start).
						Children(func() {
							renderGitPRListPane(c, s, prs, selected, listLoading, listErr, contentH)
							ui.Column(c.Key("modal-git-pr-divider")).
								Width(Hairline).
								Height(contentH).
								Shrink(0).
								Background(ThemeHairline(c))
							renderGitPRDetailPane(c, s, detail, selected, detailLoading, detailErr, contentH)
						})
				})
		})
}

// renderGitPREmptyState 渲染没有开放 PR 时的空状态：图标、标题与创建入口。
func renderGitPREmptyState(c *ui.Context, s *chatState, threadID string) {
	repoURL := gitPRRemoteURL(s, threadID)
	tip := ""
	if repoURL == "" {
		tip = locale.T("gitNoRemoteURL")
	}
	ui.Column(c.Key("modal-git-pr-empty")).FillWidth().Grow(1).Center().Children(func() {
		EmptyState(c, EmptyStateProps{
			Icon:  IconGitPullRequestCreate(),
			Title: locale.T("gitPRNoneOpen"),
			Action: func() {
				Button(c, ButtonOpts{
					Key:      "modal-git-pr-empty-create",
					Text:     locale.T("gitCreatePR"),
					Variant:  ButtonPrimary,
					Disabled: repoURL == "",
					Tooltip:  tip,
					OnClick: func() {
						s.closeGitPRDialog()
						openGitPRCreateDialog(s, threadID)
					},
				})
			},
		})
	})
}

// gitPRRemoteURL 返回创建 PR 可用的远端仓库地址；优先用 Git 面板缓存的状态。
func gitPRRemoteURL(s *chatState, threadID string) string {
	if s == nil || threadID == "" {
		return ""
	}
	state := s.headerGitState(threadID)
	if ps := getGitPaneState(s); ps != nil && ps.threadID == threadID {
		ps.mu.Lock()
		if ps.state.WorkDir != "" {
			state = ps.state
		}
		ps.mu.Unlock()
	}
	return normalizeGitRemoteURL(state.RemoteURL)
}

// renderGitPRListPane 渲染左列：三段视图切换、搜索与筛选工具栏、加载骨架/出错提示与 PR 列表。
func renderGitPRListPane(c *ui.Context, s *chatState, prs []git.PRSummary, selected int, loading bool, errText string, contentH float32) {
	query, threadID, view, prState, filterAuthor, filterLabel, filterBase, hideDraft := "", "", "", "", "", "", "", false
	var st *gitPRDialogState
	if s != nil {
		st = getGitPRDialogState(s)
		st.mu.Lock()
		query = st.query
		threadID = st.threadID
		view = st.view
		prState = st.prState
		filterAuthor = st.filterAuthor
		filterLabel = st.filterLabel
		filterBase = st.filterBase
		hideDraft = st.hideDraft
		st.mu.Unlock()
	}
	activeCount := gitPRActiveFilterCount(prState, filterAuthor, filterLabel, filterBase, hideDraft)
	hasFilterOrQuery := activeCount > 0 || strings.TrimSpace(query) != ""
	// 顶部占两行控件（三段切换条 + 搜索筛选栏）及各自间距。
	listH := max(0, contentH-2*ControlMD-2*Space2)
	if errText != "" && len(prs) > 0 {
		// 底部留出错误行的高度，避免撑出卡片。
		listH = max(0, listH-ControlSM-Space2)
	}
	ui.Column(c.Key("modal-git-pr-list-pane")).
		Width(gitPRListPaneWidth).
		Shrink(0).
		Gap(Space2).
		Children(func() {
			renderGitPRListControls(c, s, st, threadID, view, query, activeCount)

			switch {
			case loading && len(prs) == 0:
				ui.Column(c.Key("modal-git-pr-list-loading")).FillWidth().Label(locale.T("gitPRLoadingList")).Children(func() {
					renderSkeletonRows(c, "modal-git-pr-list-skeleton", 6, uiFont(TypeBody)+Space2, Space2)
				})
			case errText != "" && len(prs) == 0:
				renderGitPRListError(c, s, errText)
			default:
				filtered := filterGitPRs(prs, gitPRFilter{
					Query:     query,
					Author:    filterAuthor,
					Label:     filterLabel,
					Base:      filterBase,
					HideDraft: hideDraft,
				})
				if len(filtered) == 0 {
					renderGitPRListEmptyState(c, s, threadID, view, hasFilterOrQuery, listH)
					break
				}
				ui.Scroll(c.Key("modal-git-pr-list-scroll")).
					FillWidth().
					MaxHeight(listH).
					Children(func() {
						ui.Column(c.Key("modal-git-pr-list")).
							FillWidth().
							Gap(Space1).
							Children(func() {
								for _, pr := range filtered {
									renderGitPRListRow(c, s, pr, pr.Number == selected)
								}
							})
					})
			}

			// 列表已有内容时，错误只作为底部提示，不顶掉列表。
			if errText != "" && len(prs) > 0 {
				renderGitPRListError(c, s, errText)
			}
		})
}

// renderGitPRListError 渲染列表错误：一行灰字加「重试」。
func renderGitPRListError(c *ui.Context, s *chatState, errText string) {
	ui.Row(c.Key("modal-git-pr-list-error")).
		FillWidth().
		Gap(Space2).
		AlignItems(ui.Center).
		Children(func() {
			ui.Text(c, errText).
				FontSize(uiFont(TypeFootnote)).
				TextColor(ThemeSecondaryText(c)).
				SingleLine().
				Tooltip(errText).
				Grow(1)
			Button(c, ButtonOpts{
				Key:     "modal-git-pr-list-retry",
				Text:    locale.T("commonRetry"),
				Variant: ButtonGhost,
				Size:    ControlXS,
				OnClick: func() { s.refreshGitPRList() },
			})
		})
}

func gitPRCIIcon(c *ui.Context, checksState string) (*ui.SVG, ui.Color, string) {
	switch gitPRCheckState(checksState) {
	case "success":
		return IconCircleCheck(), ThemeSuccess(c), locale.T("gitPRChecksPassed")
	case "failure":
		return IconCircleX(), ThemeDanger(c), locale.T("gitPRChecksFailed")
	case "pending":
		return IconClock(), ThemeWarning(c), locale.T("gitPRChecksPending")
	default:
		return nil, ui.Transparent, ""
	}
}

func gitPRListSecondLine(pr git.PRSummary) string {
	parts := []string{fmt.Sprintf("#%d", pr.Number)}
	if author := strings.TrimSpace(pr.Author); author != "" {
		parts = append(parts, author)
	}
	if rel := gitPRUpdatedLabel(pr.UpdatedAt); rel != "" {
		parts = append(parts, rel)
	}
	return strings.Join(parts, " · ")
}

// renderGitPRListRow 渲染列表中的一条：第一行状态点+标题+CI图标，第二行#号·作者·相对时间+评审图标。
func renderGitPRListRow(c *ui.Context, s *chatState, pr git.PRSummary, active bool) {
	key := fmt.Sprintf("modal-git-pr-row-%d", pr.Number)
	row := ui.ButtonBase(c.Key(key)).
		Label(locale.T("gitPRViewItemAria", "number", pr.Number, "title", pr.Title)).
		Padding(Space2, Space3).
		Radius(RadiusMD).
		FillWidth().
		Justify(ui.Start).
		AlignItems(ui.Start).
		OnClick(func() {
			s.selectGitPR(pr.Number)
		})
	scale := motionPressScale(c, row, "button-press-scale", row.Pressed())
	row.Scale(scale, scale)
	if active {
		row.Background(ThemeSelected(c))
	} else if row.Hovered() {
		row.Background(ThemeHover(c))
	}

	dotColor := ThemeSuccess(c)
	stateLower := strings.ToLower(strings.TrimSpace(pr.State))
	if stateLower == "merged" {
		dotColor = ThemePlan(c)
	} else if pr.IsDraft || stateLower == "closed" {
		dotColor = ThemeSecondaryText(c)
	}

	row.Children(func() {
		ui.Column(c.Key(key + "-content")).
			FillWidth().
			Gap(Space1).
			Children(func() {
				ui.Row(c.Key(key + "-line1")).
					FillWidth().
					Gap(Space2).
					AlignItems(ui.Center).
					Children(func() {
						ui.Box(c.Key(key+"-dot")).
							Size(Space2, Space2).
							Radius(RadiusPill).
							Shrink(0).
							Background(dotColor)
						ui.Text(c, pr.Title).
							FontSize(uiFont(TypeBody)).
							FontWeight(500).
							TextColor(ThemePrimaryText(c)).
							MaxLines(1).
							Ellipsis("…").
							Grow(1).
							Shrink(1).
							MinWidth(0)
						if icon, color, tip := gitPRCIIcon(c, pr.ChecksState); icon != nil {
							ui.Icon(c, icon).Size(IconSM, IconSM).TextColor(color).Tooltip(tip)
						}
					})
				ui.Row(c.Key(key+"-line2")).
					FillWidth().
					Gap(Space2).
					Padding(0, 0, 0, Space4).
					AlignItems(ui.Center).
					Children(func() {
						ui.Text(c, gitPRListSecondLine(pr)).
							FontSize(uiFont(TypeCaption)).
							TextColor(ThemeSecondaryText(c)).
							SingleLine().
							Ellipsis("…").
							Grow(1).
							Shrink(1).
							MinWidth(0)
						switch strings.ToUpper(strings.TrimSpace(pr.ReviewDecision)) {
						case "APPROVED":
							ui.Icon(c, IconUserRoundCheck()).Size(IconSM, IconSM).TextColor(ThemeSuccess(c)).Tooltip(locale.T("gitPRApproved"))
						case "CHANGES_REQUESTED":
							ui.Icon(c, IconPencilLine()).Size(IconSM, IconSM).TextColor(ThemeWarning(c)).Tooltip(locale.T("gitPRChangesRequested"))
						}
					})
			})
	})
}

// gitPRListMeta 拼出列表第二行：作者与分支。
func gitPRListMeta(pr git.PRSummary) string {
	var parts []string
	if author := strings.TrimSpace(pr.Author); author != "" {
		parts = append(parts, author)
	}
	head := strings.TrimSpace(pr.HeadBranch)
	base := strings.TrimSpace(pr.BaseBranch)
	switch {
	case head != "" && base != "":
		parts = append(parts, head+" → "+base)
	case head != "":
		parts = append(parts, head)
	case base != "":
		parts = append(parts, "→ "+base)
	}
	return strings.Join(parts, " · ")
}

// renderGitPRTag 渲染一个小号状态标签。
func renderGitPRTag(c *ui.Context, key, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	Badge(c, key, text, ToneNeutral)
}

// renderGitPRDetailPane 渲染右列：加载骨架/出错提示，或选中项的详情。
func renderGitPRDetailPane(c *ui.Context, s *chatState, detail *git.PRDetail, selected int, loading bool, errText string, contentH float32) {
	detailH := contentH
	if errText != "" && detail != nil {
		// 底部留出错误行的高度，避免撑出卡片。
		detailH = max(0, contentH-ControlSM-Space3)
	}
	ui.Column(c.Key("modal-git-pr-detail-pane")).
		Grow(1).
		MinWidth(0).
		Gap(Space3).
		Children(func() {
			switch {
			case selected == 0:
				// 列表加载完成后会自动选中第一条；这里只在极短的过渡帧里留空。
			case loading && detail == nil:
				ui.Column(c.Key("modal-git-pr-detail-loading")).FillWidth().Label(locale.T("gitPRLoadingDetail")).Children(func() {
					renderSkeletonRows(c, "modal-git-pr-detail-skeleton", 5, uiFont(TypeBody)+Space2, Space3)
				})
			case errText != "" && detail == nil:
				ui.Text(c, errText).
					FontSize(uiFont(TypeFootnote)).
					TextColor(ThemeDanger(c)).
					MaxLines(4)
			case detail == nil:
				// 没有可显示的详情：保持空白，不占用位文字。
			default:
				renderGitPRDetail(c, s, *detail, detailH)
			}

			if errText != "" && detail != nil {
				ui.Text(c, errText).
					FontSize(uiFont(TypeCaption)).
					TextColor(ThemeDanger(c)).
					SingleLine().
					Tooltip(errText)
			}
		})
}

func gitPRCheckState(state string) string {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "success":
		return "success"
	case "failure":
		return "failure"
	case "pending":
		return "pending"
	case "none":
		return "none"
	default:
		return ""
	}
}

func gitPRStatusKind(detail git.PRDetail, conflictFiles []string) (kind, tone, text string) {
	state := strings.ToLower(strings.TrimSpace(detail.State))
	switch {
	case state == "merged":
		base := strings.TrimSpace(detail.BaseBranch)
		if base == "" {
			return "merged", "plan", locale.T("gitPRMerged")
		}
		return "merged", "plan", locale.T("gitPRMergedInto", "base", base)
	case state == "closed":
		return "closed", "neutral", locale.T("gitPRClosed")
	case detail.IsDraft:
		return "draft", "neutral", locale.T("gitPRDraft")
	case gitPRMergeBlocked(detail) || len(conflictFiles) > 0:
		if len(conflictFiles) > 0 {
			return "conflict", "danger", locale.T("gitPRConflictFilesCount", "count", len(conflictFiles))
		}
		return "conflict", "danger", locale.T("gitPRHasConflicts")
	}

	failedCount, pendingCount := 0, 0
	for _, ch := range detail.Checks {
		switch gitPRCheckState(ch.State) {
		case "failure":
			failedCount++
		case "pending":
			pendingCount++
		}
	}
	if failedCount > 0 {
		return "checks-failure", "danger", locale.T("gitPRChecksFailedCount", "count", failedCount)
	}
	if pendingCount > 0 {
		return "checks-pending", "neutral", locale.T("gitPRChecksPendingCount", "count", pendingCount)
	}

	switch strings.ToUpper(strings.TrimSpace(detail.ReviewDecision)) {
	case "CHANGES_REQUESTED":
		return "changes-requested", "danger", locale.T("gitPRChangesRequested")
	case "REVIEW_REQUIRED":
		return "review-required", "neutral", locale.T("gitPRReviewRequired")
	default:
		return "ready", "success", locale.T("gitPRReadyToMerge")
	}
}

// gitPRStatusStrip 根据详情与冲突文件判定状态条语气与文案。
func gitPRStatusStrip(detail git.PRDetail, conflictFiles []string) (tone, text string) {
	_, tone, text = gitPRStatusKind(detail, conflictFiles)
	return tone, text
}

func gitPRStatusColor(c *ui.Context, tone string) ui.Color {
	switch tone {
	case "success":
		return ThemeSuccess(c)
	case "danger":
		return ThemeDanger(c)
	case "plan":
		return ThemePlan(c)
	default:
		return ThemeSecondaryText(c)
	}
}

func gitPRCurrentMergeMethod(method string) string {
	switch method {
	case "squash", "merge", "rebase":
		return method
	default:
		return "squash"
	}
}

func gitPRMergeMethodShortLabel(method string) string {
	switch gitPRCurrentMergeMethod(method) {
	case "merge":
		return locale.T("gitPRMergeCommit")
	case "rebase":
		return locale.T("gitPRRebaseMerge")
	default:
		return locale.T("gitPRSquashMerge")
	}
}

// renderGitPRDetail 渲染详情：头部、状态条、标签页与概览正文/检查/评论/评审操作。
func renderGitPRDetail(c *ui.Context, s *chatState, detail git.PRDetail, contentH float32) {
	if s != nil {
		ensureChatMarkdown(c, s)
	}
	st := getGitPRDialogState(s)
	st.mu.Lock()
	tab := st.tab
	busy := st.actionBusy
	actionErr := st.actionErr
	moreOpen := st.moreMenuOpen
	mergeOpen := st.mergeMenuOpen
	mergeConfirm := st.mergeConfirm
	mergeMethod := gitPRCurrentMergeMethod(st.mergeMethod)
	statusDetailsOpen := st.statusDetailsOpen
	checksOpen := st.checksOpen
	var conflictFiles []string
	if st.conflictNumber == detail.Number {
		conflictFiles = append([]string(nil), st.conflictFiles...)
	}
	st.mu.Unlock()

	_, canCheckout := s.client.(gitPRCheckoutClient)
	_, canAction := s.client.(gitPRActionClient)
	_, canReview := s.client.(reviewPRClient)
	_, canResolve := s.client.(gitPRConflictClient)

	title := strings.TrimSpace(detail.Title)
	if title == "" {
		title = fmt.Sprintf("#%d", detail.Number)
	}

	ui.Column(c.Key("modal-git-pr-detail")).
		FillWidth().
		Height(contentH).
		Gap(Space3).
		Children(func() {
			// 头部：标题、元信息与右上操作。
			ui.Column(c.Key("modal-git-pr-detail-head")).
				FillWidth().
				Shrink(0).
				Gap(Space2).
				Children(func() {
					ui.Row(c.Key("modal-git-pr-detail-title-row")).
						FillWidth().
						Gap(Space3).
						AlignItems(ui.Start).
						Children(func() {
							ui.Text(c, title).
								FontSize(uiFont(TypePageTitle)).
								FontWeight(600).
								TextColor(ThemePrimaryText(c)).
								Wrap().
								Grow(1).
								Shrink(1).
								MinWidth(0)
							ui.Row(c.Key("modal-git-pr-head-actions")).
								Gap(Space1).
								Shrink(0).
								AlignItems(ui.Center).
								Children(func() {
									aiDisabled := busy != "" || !canCheckout || !gitPRActionsVisible(detail)
									aiTip := gitPRActionTip(busy, "ai-review", "")
									Button(c, ButtonOpts{
										Key:      "modal-git-pr-ai-review",
										Text:     locale.T("gitPRAIReview"),
										Icon:     IconSparkles(),
										Variant:  ButtonSecondary,
										Size:     ControlMD,
										Disabled: aiDisabled,
										Tooltip:  aiTip,
										OnClick: func() {
											st.mu.Lock()
											st.moreMenuOpen = false
											st.mergeMenuOpen = false
											st.mu.Unlock()
											s.runGitPRAIReview()
										},
									})
									IconButton(c, IconButtonProps{
										Key:      "modal-git-pr-open-browser",
										Icon:     IconExternalLink(),
										Label:    locale.T("gitOpenInBrowser"),
										Tooltip:  locale.T("gitOpenInBrowser"),
										Variant:  ButtonGhost,
										Size:     ControlMD,
										Disabled: detail.URL == "",
										OnClick:  func() { c.OpenURL(detail.URL) },
									})
									moreTrigger := IconButton(c, IconButtonProps{
										Key:     "modal-git-pr-more",
										Icon:    IconMoreHorizontal(),
										Label:   locale.T("gitMoreOps"),
										Tooltip: locale.T("gitMoreOps"),
										Variant: ButtonGhost,
										Size:    ControlMD,
										Active:  moreOpen,
										OnClick: func() {
											st.mu.Lock()
											togglePopoverOpen(&st.moreMenuOpen)
											st.mergeMenuOpen = false
											st.mu.Unlock()
											s.invalidate()
										},
									})
									appPopover(c.Key("modal-git-pr-more-popover"), moreTrigger, &moreOpen, func() {
										st.mu.Lock()
										st.moreMenuOpen = false
										st.mu.Unlock()
										s.invalidate()
									}, func() {
										popoverCard(c, ui.Column(c.Key("modal-git-pr-more-menu")).Width(216)).Padding(Space1).Gap(Space0).Children(func() {
											checkoutDisabled := busy != "" || !canCheckout || !gitPRActionsVisible(detail)
											checkoutTip := gitPRActionTip(busy, "checkout", "")
											elCheckout := menuRow(c, menuRowProps{
												Key:      "modal-git-pr-more-checkout",
												Icon:     IconGitBranch(),
												Title:    locale.T("gitPRCheckoutWorktree"),
												Disabled: checkoutDisabled,
												OnClick: func() {
													st.mu.Lock()
													st.moreMenuOpen = false
													st.mu.Unlock()
													s.runGitPRCheckout()
												},
											})
											if checkoutTip != "" {
												elCheckout.Tooltip(checkoutTip)
											}

											menuRow(c, menuRowProps{
												Key:      "modal-git-pr-more-copy",
												Icon:     IconCopy(),
												Title:    locale.T("gitCopyLink"),
												Disabled: detail.URL == "",
												OnClick: func() {
													st.mu.Lock()
													st.moreMenuOpen = false
													st.mu.Unlock()
													c.WriteClipboard(detail.URL)
													s.setToast(locale.T("gitCopiedLink"))
													s.invalidate()
												},
											})
										})
									})
								})
						})

					renderGitPRDetailMetaRow(c, detail)

					renderGitPRStatusStrip(c, s, st, detail, conflictFiles, busy, mergeMethod, mergeConfirm, mergeOpen, statusDetailsOpen, canAction, canReview, canResolve)
					if actionErr != "" {
						ui.Text(c, actionErr).
							FontSize(uiFont(TypeCaption)).
							TextColor(ThemeDanger(c)).
							MaxLines(3)
					}
				})

			// Tab 栏：概览与改动。
			changesLabel := locale.T("gitPRTabChanges")
			if detail.ChangedFiles > 0 {
				changesLabel = locale.T("gitPRTabChangesCount", "count", detail.ChangedFiles)
			}
			ui.Row(c.Key("modal-git-pr-tabs")).
				FillWidth().
				Shrink(0).
				Gap(Space3).
				Padding(0, 0, Space2, 0).
				BorderWidth(0, 0, Hairline, 0).
				BorderColor(ThemeHairline(c)).
				AlignItems(ui.Center).
				Children(func() {
					TabButton(c, TabButtonProps{
						Key:    "modal-git-pr-tab-overview",
						Label:  locale.T("gitPROverview"),
						Active: tab == "",
					}, nil).OnClick(func() {
						st.mu.Lock()
						st.tab = ""
						st.mu.Unlock()
						s.invalidate()
					})
					TabButton(c, TabButtonProps{
						Key:    "modal-git-pr-tab-changes",
						Label:  changesLabel,
						Active: tab == "changes",
					}, nil).OnClick(func() {
						st.mu.Lock()
						st.tab = "changes"
						st.mu.Unlock()
						preparePRReview(s, detail.Number)
						s.invalidate()
					})
				})

			if tab == "changes" {
				dp := getDiffPanelState(s)
				tid := s.gitPRThreadID()
				changesPane := ui.Column(c.Key("modal-git-pr-changes")).
					FillWidth().
					Grow(1).
					MinHeight(0).
					Gap(Space3)
				changesPane.Draw(func(_ *ui.Painter, r ui.Rect) {
					if updateReviewPanelWidth(dp, r.W) {
						c.Invalidate()
					}
				})
				changesPane.Children(func() {
					if dp == nil {
						return
					}
					renderReviewBody(c, s, dp, changesPane, tid, reviewHost{dialog: true})
					ui.Column(c.Key("modal-git-pr-review-bar")).
						FillWidth().
						Shrink(0).
						Padding(Space3, 0, 0, 0).
						BorderWidth(Hairline, 0, 0, 0).
						BorderColor(ThemeHairline(c)).
						Children(func() {
							renderReviewPRAction(c, s, dp, tid)
						})
				})
				return
			}

			// 概览滚动正文。
			ui.Scroll(c.Key("modal-git-pr-detail-scroll")).
				FillWidth().
				Grow(1).
				MinHeight(0).
				Children(func() {
					ui.Column(c.Key("modal-git-pr-overview")).
						FillWidth().
						Gap(Space4).
						Children(func() {
							if strings.TrimSpace(detail.Body) != "" {
								markdown.View(c.Key(fmt.Sprintf("modal-git-pr-body-%d", detail.Number)), detail.Body, &s.mdStaticOpts)
							}

							if len(detail.Checks) > 0 {
								renderGitPRChecksCard(c, s, st, detail, checksOpen)
							}

							if len(detail.Comments) > 0 {
								ui.Column(c.Key("modal-git-pr-detail-comments")).
									FillWidth().
									Gap(Space3).
									Children(func() {
										for i, comment := range detail.Comments {
											renderGitPRCommentRow(c, s, fmt.Sprintf("modal-git-pr-detail-comment-%d", i), comment)
										}
									})
							}
						})
				})
		})
}

func renderGitPRDetailMetaRow(c *ui.Context, detail git.PRDetail) {
	ui.Row(c.Key("modal-git-pr-detail-meta")).
		FillWidth().
		Wrap().
		Gap(Space2).
		AlignItems(ui.Center).
		Children(func() {
			hasPrev := false
			if author := strings.TrimSpace(detail.Author); author != "" {
				ui.Text(c, author).
					FontSize(uiFont(TypeFootnote)).
					TextColor(ThemeSecondaryText(c)).
					SingleLine()
				hasPrev = true
			}
			head := strings.TrimSpace(detail.HeadBranch)
			base := strings.TrimSpace(detail.BaseBranch)
			if head != "" || base != "" {
				if hasPrev {
					ui.Text(c, "·").FontSize(uiFont(TypeFootnote)).TextColor(ThemeSecondaryText(c)).SingleLine()
				}
				if head != "" {
					ui.Text(c, head).
						Font("monospace").
						FontSize(uiFont(TypeCode)).
						TextColor(ThemePrimaryText(c)).
						Background(ThemeHover(c)).
						Padding(0, Space1).
						Radius(RadiusXS).
						SingleLine()
				}
				ui.Text(c, "→").FontSize(uiFont(TypeFootnote)).TextColor(ThemeSecondaryText(c)).SingleLine()
				if base != "" {
					ui.Text(c, base).
						Font("monospace").
						FontSize(uiFont(TypeCode)).
						TextColor(ThemePrimaryText(c)).
						Background(ThemeHover(c)).
						Padding(0, Space1).
						Radius(RadiusXS).
						SingleLine()
				}
				hasPrev = true
			}
			if hasPrev {
				ui.Text(c, "·").FontSize(uiFont(TypeFootnote)).TextColor(ThemeSecondaryText(c)).SingleLine()
			}
			ui.Text(c, fmt.Sprintf("+%d", detail.Additions)).
				Font("monospace").
				FontSize(uiFont(TypeCode)).
				TextColor(ThemeSuccess(c)).
				SingleLine()
			ui.Text(c, fmt.Sprintf("−%d", detail.Deletions)).
				Font("monospace").
				FontSize(uiFont(TypeCode)).
				TextColor(ThemeDanger(c)).
				SingleLine()
		})
}

func renderGitPRStatusStrip(
	c *ui.Context,
	s *chatState,
	st *gitPRDialogState,
	detail git.PRDetail,
	conflictFiles []string,
	busy, mergeMethod, mergeConfirm string,
	mergeOpen, statusDetailsOpen bool,
	canAction, canReview, canResolve bool,
) {
	kind, tone, text := gitPRStatusKind(detail, conflictFiles)
	fg := gitPRStatusColor(c, tone)
	bg := fg.Alpha(0.12)
	expandable := kind == "conflict" || kind == "checks-failure"

	var statusIcon *ui.SVG
	switch kind {
	case "ready", "merged":
		statusIcon = IconCircleCheck()
	case "checks-pending":
		statusIcon = IconClock()
	case "conflict":
		statusIcon = IconAlertTriangle()
	case "checks-failure", "changes-requested", "closed":
		statusIcon = IconCircleX()
	case "review-required":
		statusIcon = IconPencilLine()
	}

	ui.Column(c.Key("modal-git-pr-status-bar")).
		FillWidth().
		Padding(Space2, Space3).
		Radius(RadiusMD).
		Background(bg).
		Transition(motionFeedback(c)).
		Children(func() {
			ui.Row(c.Key("modal-git-pr-status-main")).
				FillWidth().
				MinHeight(ControlMD).
				Gap(Space3).
				Justify(ui.SpaceBetween).
				AlignItems(ui.Center).
				Children(func() {
					renderLabel := func() {
						if statusIcon != nil {
							ui.Icon(c, statusIcon).Size(IconMD, IconMD).TextColor(fg)
						} else {
							ui.Box(c.Key("modal-git-pr-status-dot")).Size(Space3, Space3).Radius(RadiusPill).Shrink(0).Background(fg)
						}
						ui.Text(c, text).
							FontSize(uiFont(TypeBody)).
							FontWeight(500).
							TextColor(fg).
							SingleLine()
						if expandable {
							chev := IconChevronRight()
							if statusDetailsOpen {
								chev = IconChevronDown()
							}
							ui.Icon(c, chev).Size(IconSM, IconSM).TextColor(fg)
						}
					}

					if expandable {
						ui.ButtonBase(c.Key("modal-git-pr-status-toggle")).
							Label(text).
							Padding(Space0, Space1).
							Radius(RadiusXS).
							Gap(Space2).
							AlignItems(ui.Center).
							OnClick(func() {
								st.mu.Lock()
								st.statusDetailsOpen = !st.statusDetailsOpen
								st.mu.Unlock()
								s.invalidate()
							}).
							Children(renderLabel)
					} else {
						ui.Row(c.Key("modal-git-pr-status-msg")).
							Gap(Space2).
							AlignItems(ui.Center).
							Children(renderLabel)
					}

					if gitPRActionsVisible(detail) && !detail.IsDraft {
						ui.Row(c.Key("modal-git-pr-status-actions")).
							Gap(Space2).
							Shrink(0).
							AlignItems(ui.Center).
							Children(func() {
								switch kind {
								case "ready", "checks-pending", "checks-failure", "changes-requested":
									if !canAction {
										return
									}
									if mergeConfirm != "" {
										Button(c, ButtonOpts{
											Key:      "modal-git-pr-merge-confirm",
											Text:     locale.T("gitPRConfirmMerge"),
											Variant:  ButtonPrimary,
											Size:     ControlSM,
											Loading:  busy == "merge",
											Disabled: busy != "" && busy != "merge",
											Tooltip:  gitPRActionTip(busy, "merge", ""),
											OnClick:  func() { s.runGitPRAction("merge", mergeConfirm) },
										})
										Button(c, ButtonOpts{
											Key:      "modal-git-pr-merge-cancel",
											Text:     locale.T("commonCancel"),
											Variant:  ButtonSecondary,
											Size:     ControlSM,
											Disabled: busy != "",
											Tooltip:  gitPRActionTip(busy, "", ""),
											OnClick: func() {
												st.mu.Lock()
												st.mergeConfirm = ""
												st.mu.Unlock()
												s.invalidate()
											},
										})
										return
									}
									mergeVariant := ButtonSecondary
									if kind == "ready" {
										mergeVariant = ButtonPrimary
									}
									pendingChecks := kind == "checks-pending"
									pendingTip := ""
									if pendingChecks {
										pendingTip = locale.T("gitPRChecksPending")
									}
									ui.Row(c.Key("modal-git-pr-merge-split")).AlignItems(ui.Center).Gap(1).Children(func() {
										Button(c, ButtonOpts{
											Key:      "modal-git-pr-merge",
											Text:     gitPRMergeMethodShortLabel(mergeMethod),
											Variant:  mergeVariant,
											Size:     ControlSM,
											Disabled: busy != "" || pendingChecks,
											Tooltip:  gitPRActionTip(busy, "", pendingTip),
											OnClick: func() {
												st.mu.Lock()
												st.mergeMenuOpen = false
												st.mergeConfirm = mergeMethod
												st.mu.Unlock()
												s.invalidate()
											},
										})
										caret := IconButton(c, IconButtonProps{
											Key:      "modal-git-pr-merge-caret",
											Icon:     IconChevronDown(),
											Label:    locale.T("gitPRSelectMergeMethod"),
											Tooltip:  locale.T("gitPRSelectMergeMethod"),
											Variant:  mergeVariant,
											Size:     ControlSM,
											Active:   mergeOpen,
											Disabled: busy != "",
											OnClick: func() {
												st.mu.Lock()
												togglePopoverOpen(&st.mergeMenuOpen)
												st.moreMenuOpen = false
												st.mu.Unlock()
												s.invalidate()
											},
										})
										appPopover(c.Key("modal-git-pr-merge-popover"), caret, &mergeOpen, func() {
											st.mu.Lock()
											st.mergeMenuOpen = false
											st.mu.Unlock()
											s.invalidate()
										}, func() {
											popoverCard(c, ui.Column(c.Key("modal-git-pr-merge-menu")).Width(176)).Padding(Space1).Gap(Space0).Children(func() {
												for _, item := range []struct{ label, method string }{{locale.T("gitPRSquashMerge"), "squash"}, {locale.T("gitPRMergeCommit"), "merge"}, {locale.T("gitPRRebaseMerge"), "rebase"}} {
													methodVal := item.method
													menuRow(c, menuRowProps{
														Key:     "modal-git-pr-merge-" + methodVal,
														Title:   item.label,
														Checked: mergeMethod == methodVal,
														OnClick: func() {
															st.mu.Lock()
															st.mergeMethod = methodVal
															st.mergeMenuOpen = false
															st.mu.Unlock()
															s.invalidate()
														},
													})
												}
											})
										})
									})
								case "review-required":
									if !canReview {
										return
									}
									Button(c, ButtonOpts{
										Key:      "modal-git-pr-start-review",
										Text:     locale.T("gitPRStartReview"),
										Variant:  ButtonPrimary,
										Size:     ControlSM,
										Disabled: busy != "",
										Tooltip:  gitPRActionTip(busy, "", ""),
										OnClick: func() {
											st.mu.Lock()
											st.tab = "changes"
											st.mu.Unlock()
											preparePRReview(s, detail.Number)
											s.invalidate()
										},
									})
								case "conflict":
									if !canResolve {
										return
									}
									resolveTip := ""
									if detail.CrossRepo {
										resolveTip = locale.T("gitPRForkConflictTip")
									}
									Button(c, ButtonOpts{
										Key:      "modal-git-pr-resolve",
										Text:     locale.T("gitResolveConflicts"),
										Variant:  ButtonPrimary,
										Size:     ControlSM,
										Loading:  busy == "resolve",
										Disabled: (busy != "" && busy != "resolve") || detail.CrossRepo,
										Tooltip:  gitPRActionTip(busy, "resolve", resolveTip),
										OnClick:  func() { s.runGitPRResolve() },
									})
								}
							})
					}
				})

			if expandable {
				motionUnfoldBody(c, "modal-git-pr-status-unfold", statusDetailsOpen, func() {
					ui.Column(c.Key("modal-git-pr-status-expand")).FillWidth().Padding(Space2, 0, 0, 0).Gap(Space1).Children(func() {
						if kind == "conflict" {
							renderGitPRConflicts(c, s, detail)
							return
						}
						for i, check := range detail.Checks {
							if gitPRCheckState(check.State) == "failure" {
								renderGitPRCheckRow(c, fmt.Sprintf("modal-git-pr-status-failed-check-%d", i), check)
							}
						}
					})
				})
			}
		})
}

func renderGitPRChecksCard(c *ui.Context, s *chatState, st *gitPRDialogState, detail git.PRDetail, checksOpen bool) {
	passed := 0
	for _, check := range detail.Checks {
		if gitPRCheckState(check.State) == "success" {
			passed++
		}
	}
	chev := IconChevronRight()
	if checksOpen {
		chev = IconChevronDown()
	}
	summaryText := locale.T("gitPRChecksRatio", "passed", passed, "total", len(detail.Checks))
	ui.Column(c.Key("modal-git-pr-checks-card")).
		FillWidth().
		Radius(RadiusMD).
		Border(Hairline, ThemeHairline(c)).
		Children(func() {
			ui.ButtonBase(c.Key("modal-git-pr-checks-toggle")).
				Label(summaryText).
				FillWidth().
				Padding(Space3, Space4).
				Justify(ui.SpaceBetween).
				AlignItems(ui.Center).
				OnClick(func() {
					st.mu.Lock()
					st.checksOpen = !st.checksOpen
					st.mu.Unlock()
					s.invalidate()
				}).
				Children(func() {
					ui.Row(c.Key("modal-git-pr-checks-summary-left")).Gap(Space2).AlignItems(ui.Center).Children(func() {
						if icon, color, _ := gitPRCIIcon(c, detail.ChecksState); icon != nil {
							ui.Icon(c, icon).Size(IconSM, IconSM).TextColor(color)
						}
						ui.Text(c, summaryText).
							FontSize(uiFont(TypeBody)).
							FontWeight(500).
							TextColor(ThemePrimaryText(c)).
							SingleLine()
					})
					ui.Icon(c, chev).Size(IconSM, IconSM).TextColor(ThemeTertiaryText(c))
				})

			motionUnfoldBody(c, "modal-git-pr-checks-unfold", checksOpen, func() {
				ui.Column(c.Key("modal-git-pr-detail-checks")).
					FillWidth().
					Padding(Space2, Space3, Space3, Space3).
					Gap(Space0).
					BorderWidth(Hairline, 0, 0, 0).
					BorderColor(ThemeHairline(c)).
					Children(func() {
						for i, check := range detail.Checks {
							renderGitPRCheckRow(c, fmt.Sprintf("modal-git-pr-detail-check-%d", i), check)
						}
					})
			})
		})
}

func preparePRReview(s *chatState, number int) {
	if s == nil {
		return
	}
	if _, ok := s.client.(reviewPRClient); !ok {
		return
	}
	dp := getDiffPanelState(s)
	if dp == nil {
		return
	}
	tid := s.gitPRThreadID()
	diffPanelMu.Lock()
	changed := dp.scope != "pr" || dp.prNumber != number
	dp.scope, dp.prNumber = "pr", number
	dp.selectedPath, dp.pendingPath = "", ""
	if changed {
		dp.snapshot = ReviewSnapshot{}
		dp.prReviewBody = ""
		dp.prReviewErr = ""
		dp.prApproveConfirm = 0
	}
	diffPanelMu.Unlock()
	s.loadDiff(tid, "")
}

func openReviewPR(s *chatState, number int) {
	if s == nil {
		return
	}
	if _, ok := s.client.(reviewPRClient); !ok {
		return
	}
	s.closeGitPRDialog()
	inspectorSelect(s, sidePaneGitID, false)
	inspectorFollowPause(s, s.gitPRThreadID())
	preparePRReview(s, number)
}

func gitPRActionTip(busy, self, reason string) string {
	if busy != "" && busy != self {
		return locale.T("gitActionBusyWait")
	}
	return reason
}

func gitPRMergeMethodLabel(method string) string {
	switch method {
	case "squash":
		return locale.T("gitPRSquashMergeDetail")
	case "merge":
		return locale.T("gitPRMergeCommitDetail")
	case "rebase":
		return locale.T("gitPRRebaseMergeDetail")
	default:
		return method
	}
}

// renderGitPRConflicts 渲染冲突文件数量与路径列表。
func renderGitPRConflicts(c *ui.Context, s *chatState, detail git.PRDetail) {
	st := getGitPRDialogState(s)
	st.mu.Lock()
	number := st.conflictNumber
	loading := st.conflictLoading
	errText := st.conflictErr
	files := append([]string(nil), st.conflictFiles...)
	st.mu.Unlock()
	if number != detail.Number {
		loading = true
	}
	ui.Column(c.Key("modal-git-pr-detail-conflicts")).
		FillWidth().
		Gap(Space1).
		Children(func() {
			switch {
			case loading:
				LoadingIndicator(c, nil, "", IconSM)
			case errText != "":
				ui.Text(c, errText).
					FontSize(uiFont(TypeCaption)).
					TextColor(ThemeDanger(c)).
					MaxLines(3)
			default:
				ui.Text(c, locale.T("gitPRConflictFilesCount", "count", len(files))).
					FontSize(uiFont(TypeCaption)).
					FontWeight(600).
					TextColor(ThemeSecondaryText(c)).
					SingleLine()
				shown := files
				if len(shown) > gitPRConflictFilesShown {
					shown = shown[:gitPRConflictFilesShown]
				}
				for _, path := range shown {
					ui.Text(c, path).
						Font("monospace").
						FontSize(uiFont(TypeCaption)).
						TextColor(ThemePrimaryText(c)).
						SingleLine().
						Tooltip(path)
				}
				if rest := len(files) - len(shown); rest > 0 {
					ui.Text(c, locale.T("gitMoreCount", "count", rest)).
						FontSize(uiFont(TypeCaption)).
						TextColor(ThemeSecondaryText(c)).
						SingleLine()
				}
			}
		})
}

// renderGitPRSectionTitle 渲染小节标题。
func renderGitPRSectionTitle(c *ui.Context, text string) {
	ui.Text(c, text).
		FontSize(uiFont(TypeCaption)).
		FontWeight(600).
		TextColor(ThemeSecondaryText(c)).
		SingleLine()
}

// gitPRCheckURLSafe 判断 CI 检查链接是否允许在浏览器中打开。
func gitPRCheckURLSafe(raw string) (string, bool) {
	url := strings.TrimSpace(raw)
	if url == "" || !ui.SafeToOpen(url) {
		return "", false
	}
	return url, true
}

// renderGitPRCheckRow 渲染一条 CI 检查：左侧名称，右侧状态文案；有安全链接时整行可点。
func renderGitPRCheckRow(c *ui.Context, key string, check git.PRCheck) {
	name := strings.TrimSpace(check.Name)
	if name == "" {
		name = locale.T("gitPRUnnamedCheck")
	}
	row := ui.Row(c.Key(key)).
		FillWidth().
		Padding(Space0, Space2).
		Radius(RadiusXS).
		Background(ThemeHover(c).Alpha(0.4)).
		Gap(Space3).
		AlignItems(ui.Center)
	if url, ok := gitPRCheckURLSafe(check.URL); ok {
		row.Label(locale.T("gitPROpenCheck", "name", name))
		if row.Hovered() {
			row.Background(ThemeHover(c))
		}
		if row.Clicked() {
			c.OpenURL(url)
		}
	}
	row.Children(func() {
		ui.Text(c, name).
			FontSize(uiFont(TypeFootnote)).
			TextColor(ThemePrimaryText(c)).
			Grow(1).
			SingleLine()
		ui.Text(c, gitPRChecksLabel(check.State)).
			FontSize(uiFont(TypeCaption)).
			TextColor(ThemeSecondaryText(c)).
			SingleLine()
	})
}

// renderGitPRCommentRow 渲染一条评论：时间线头像、作者、相对时间与 Markdown 正文。
func renderGitPRCommentRow(c *ui.Context, s *chatState, key string, comment git.PRComment) {
	author := strings.TrimSpace(comment.Author)
	if author == "" {
		author = locale.T("gitAnonymous")
	}
	ui.Row(c.Key(key)).
		FillWidth().
		Gap(Space3).
		AlignItems(ui.Start).
		Children(func() {
			Avatar(c, AvatarProps{
				Key:        key + "-avatar",
				Name:       author,
				Size:       ControlSM,
				FontSize:   uiFont(TypeCaption),
				Foreground: ThemeSecondaryText(c),
				Background: ThemeSelected(c),
			})
			ui.Column(c.Key(key + "-content")).
				Grow(1).
				MinWidth(0).
				Gap(Space1).
				Children(func() {
					ui.Row(c.Key(key + "-head")).
						FillWidth().
						Gap(Space2).
						AlignItems(ui.Center).
						Children(func() {
							ui.Text(c, author).
								FontSize(uiFont(TypeFootnote)).
								FontWeight(600).
								TextColor(ThemePrimaryText(c)).
								SingleLine()
							if rel := gitPRUpdatedLabel(comment.CreatedAt); rel != "" {
								ui.Text(c, rel).
									FontSize(uiFont(TypeCaption)).
									TextColor(ThemeTertiaryText(c)).
									SingleLine()
							}
						})
					if s != nil {
						markdown.View(c.Key(key+"-body"), comment.Body, &s.mdStaticOpts)
					} else {
						ui.Text(c, comment.Body).
							FontSize(uiFont(TypeBody)).
							TextColor(ThemePrimaryText(c))
					}
				})
		})
}

// gitPRStateLabel 返回状态标签文案：草稿优先，其次按归一化状态显示中文。
func gitPRStateLabel(state string, draft bool) string {
	if draft {
		return locale.T("gitPRDraft")
	}
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "open":
		return locale.T("gitPROpen")
	case "closed":
		return locale.T("gitPRClosed")
	case "merged":
		return locale.T("gitPRMerged")
	case "locked":
		return locale.T("gitPRLocked")
	case "":
		return locale.T("gitPRUnknownState")
	}
	return strings.TrimSpace(state)
}

// gitPRChecksLabel 返回 CI 汇总状态的文案。
func gitPRChecksLabel(state string) string {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "success":
		return locale.T("gitPRChecksPassed")
	case "failure":
		return locale.T("gitPRChecksFailed")
	case "pending":
		return locale.T("gitPRChecksPending")
	case "none":
		return locale.T("gitPRChecksNone")
	}
	return locale.T("gitPRChecksUnknown")
}

// gitPRReviewLabel 返回评审结论的文案。
func gitPRReviewLabel(decision string) string {
	switch strings.ToUpper(strings.TrimSpace(decision)) {
	case "APPROVED":
		return locale.T("gitPRReviewApproved")
	case "CHANGES_REQUESTED":
		return locale.T("gitPRReviewChangesRequested")
	case "REVIEW_REQUIRED":
		return locale.T("gitPRReviewRequired")
	case "":
		return locale.T("gitPRNoReviews")
	}
	return locale.T("gitPRReviewPending")
}

// gitPRChangeStats 拼出改动统计：「+120 · -8 · 5 个文件」。
func gitPRChangeStats(additions, deletions, changedFiles int) string {
	parts := []string{fmt.Sprintf("+%d", additions), fmt.Sprintf("-%d", deletions)}
	if changedFiles > 0 {
		parts = append(parts, locale.T("gitFilesCount", "count", changedFiles))
	}
	return strings.Join(parts, " · ")
}

// gitPRUpdatedLabel 把时间格式化成中文短格式；零值返回空字符串。
func gitPRUpdatedLabel(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return formatRelativeTime(t.Local())
}

// gitPRMetaLine 拼出详情里的元信息行：作者、分支、更新时间。
func gitPRMetaLine(summary git.PRSummary) string {
	var parts []string
	if author := strings.TrimSpace(summary.Author); author != "" {
		parts = append(parts, locale.T("gitPRAuthorBy", "author", author))
	}
	head := strings.TrimSpace(summary.HeadBranch)
	base := strings.TrimSpace(summary.BaseBranch)
	switch {
	case head != "" && base != "":
		parts = append(parts, head+" → "+base)
	case head != "":
		parts = append(parts, head)
	case base != "":
		parts = append(parts, "→ "+base)
	}
	if rel := gitPRUpdatedLabel(summary.UpdatedAt); rel != "" {
		parts = append(parts, locale.T("gitPRUpdatedAt", "time", rel))
	}
	return strings.Join(parts, " · ")
}
