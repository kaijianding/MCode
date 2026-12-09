package remote

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"mcode/internal/git"
	"mcode/internal/harness"
	"mcode/internal/locale"
	"mcode/internal/remote/wire"
)

const (
	autoCommitMessageKind       = "auto_commit"
	autoCommitUndoneMessageKind = "auto_commit_undone"
	autoCommitDescribeTimeout   = 15 * time.Second
	autoCommitGitTimeout        = 30 * time.Second
)

type autoCommitRecord struct {
	SHA        string
	TargetRoot string
	Subject    string
	Folded     bool
}

func (b *MemoryBackend) spawnAutoCommitTask(fn func(ctx context.Context)) {
	if b.ctx == nil || b.ctx.Err() != nil {
		return
	}
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		fn(b.ctx)
	}()
}

// releaseCheckoutClaim 清除当前线程在主检出上的活跃占位，并在需要时异步清理空闲的自动 worktree。
func (b *MemoryBackend) releaseCheckoutClaim(threadID, mainRoot string) {
	if mainRoot == "" {
		return
	}
	b.mu.Lock()
	if td := b.threads[threadID]; td != nil && td.activeCheckoutRoot != "" && samePath(td.activeCheckoutRoot, mainRoot) {
		td.activeCheckoutRoot = ""
	}
	b.mu.Unlock()
	b.spawnAutoCommitTask(func(ctx context.Context) {
		b.tryCleanupAutoWorktrees(ctx, mainRoot)
	})
}

// SetAutoCommit 启用或停用单代理回合自动提交与异步提交说明生成回调。
func (b *MemoryBackend) SetAutoCommit(available bool, describe func(ctx context.Context, diff string) (string, error)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.autoCommitAvailable = available
	b.autoCommitDescribe = describe
}

func shortCommitSHA(sha string) string {
	sha = strings.TrimSpace(sha)
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func firstLineText(s string) string {
	s = strings.TrimSpace(s)
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		s = s[:idx]
	}
	return strings.TrimSpace(s)
}

// isSingleAgentAutoCommitEligible 判断会话当前是否满足单代理自动提交条件。
// 不得在持有 b.mu 时调用。
func (b *MemoryBackend) isSingleAgentAutoCommitEligible(ctx context.Context, threadID, interactionMode string, turnMode harness.PermissionMode, compactOnly bool) bool {
	if compactOnly || interactionMode == "plan" || turnMode == harness.ModeReadOnly {
		return false
	}
	if !b.generalSettings().SourceControl.AutoCommitEnabled() {
		return false
	}

	b.mu.Lock()
	available := b.autoCommitAvailable
	gitRunner := b.git
	td, ok := b.threads[threadID]
	helper := ok && isHelperThread(td.summary)
	desk := b.stewardDesk
	swarmEnabledFn := b.swarmEnabledFor
	st := b.store
	b.mu.Unlock()

	if !available || gitRunner == nil || !ok || helper {
		return false
	}
	if desk != nil && desk.IsFeed(threadID) {
		return false
	}
	if swarmEnabledFn != nil && swarmEnabledFn(threadID) {
		return false
	}
	if st != nil {
		qCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_, err := st.TaskByThreadID(qCtx, threadID)
		cancel()
		if err == nil {
			return false
		}
	}
	return true
}

// prepareSingleAgentWorkspace 为即将执行的单代理轮次准备隔离状态：
// 若同仓库主检出尚无活跃单代理，占位并留在原地（方案 1）；
// 若已有其他活跃单代理占用主检出，则自动新建独立 worktree 并切换过去（方案 2）。
func (b *MemoryBackend) prepareSingleAgentWorkspace(
	runCtx context.Context,
	threadID, turnID string,
	recordedEpoch int,
	workDir string,
	priorHistoryLen int,
) (newWorkDir string, newEpoch int, sessionID string, needsHandoff bool, claimedMainRoot string, upgraded bool) {
	newWorkDir = workDir
	newEpoch = recordedEpoch

	b.mu.Lock()
	gitRunner := b.git
	td, ok := b.threads[threadID]
	if ok {
		sessionID = td.sessionID
		needsHandoff = td.needsHandoff
	}
	b.mu.Unlock()
	if !ok || gitRunner == nil || workDir == "" {
		return
	}

	repoRoot, err := gitRunner.RepoRoot(runCtx, workDir)
	if err != nil || repoRoot == "" {
		return
	}
	mainRoot, err := gitRunner.MainRepoRoot(runCtx, workDir)
	if err != nil || mainRoot == "" {
		mainRoot = repoRoot
	}

	b.mu.Lock()
	td, ok = b.threads[threadID]
	if !ok || td.runTurnID != turnID || td.sessionEpoch != recordedEpoch {
		b.mu.Unlock()
		return
	}
	// 已经运行在独立 worktree 中（手动选择或之前已自动升级），不占主检出槽位，也不重复套娃建 worktree。
	if !samePath(repoRoot, mainRoot) || td.summary.WorktreeRequested || td.autoWorktree {
		b.mu.Unlock()
		return
	}

	occupied := false
	for otherID, other := range b.threads {
		if otherID == threadID || other == nil {
			continue
		}
		if other.activeCheckoutRoot != "" && samePath(other.activeCheckoutRoot, mainRoot) {
			occupied = true
			break
		}
	}
	if !occupied {
		td.activeCheckoutRoot = mainRoot
		claimedMainRoot = mainRoot
		b.mu.Unlock()
		return
	}
	projectID := td.summary.ProjectID
	projectName := b.projects[projectID].Name
	b.mu.Unlock()

	headSHA, err := gitRunner.RevParse(runCtx, mainRoot, "HEAD")
	if err != nil || headSHA == "" {
		_ = b.AppendNotice(threadID, locale.T("rpcNoticeAutoWorktreeFailed", "err", locale.T("coreGitNoCommitForWorktreeMove")))
		return
	}

	wtPath, branch, err := b.createConcurrentAutoWorktree(runCtx, gitRunner, projectName, mainRoot, threadID)
	if err != nil {
		_ = b.AppendNotice(threadID, locale.T("rpcNoticeAutoWorktreeFailed", "err", err.Error()))
		return
	}

	go b.RunWorktreeSetupScripts(context.WithoutCancel(runCtx), projectID, mainRoot, wtPath)

	b.mu.Lock()
	td, ok = b.threads[threadID]
	if !ok || td.runTurnID != turnID || td.sessionEpoch != recordedEpoch {
		b.mu.Unlock()
		cleanCtx, cancel := context.WithTimeout(context.Background(), autoCommitGitTimeout)
		_ = gitRunner.WorktreeRemove(cleanCtx, mainRoot, wtPath, true)
		_ = gitRunner.BranchDelete(cleanCtx, mainRoot, branch, true)
		_ = os.RemoveAll(wtPath)
		cancel()
		return
	}

	td.workDir = wtPath
	td.summary.WorktreeRequested = true
	td.autoWorktree = true
	td.autoWorktreeTargetRoot = mainRoot
	td.autoWorktreeBranch = branch
	td.autoWorktreeLandedSHA = headSHA
	td.liveCommitSHA = ""
	td.liveCommitMsgID = ""
	if td.sessionID != "" {
		td.sessionID = ""
		td.sessionEpoch++
		td.continuationSent = false
		td.needsHandoff = priorHistoryLen > 0
	}
	newEpoch = td.sessionEpoch
	sessionID = td.sessionID
	needsHandoff = td.needsHandoff
	td.summary.UpdatedAt = b.nowLocked().Format(time.RFC3339Nano)
	summary := b.summaryForPublishLocked(td)
	hook := b.threadsChangedHook
	b.mu.Unlock()

	b.persistThreadWorkDir(threadID, wtPath, true)
	b.hub.Publish(threadID, nil, nil, summary)
	if hook != nil {
		hook(wire.ThreadsChanged{Threads: []wire.ThreadSummary{summary}})
	}
	_ = b.AppendNotice(threadID, locale.T("rpcNoticeAutoWorktreeUpgraded", "branch", branch))

	newWorkDir = wtPath
	upgraded = true
	return
}

func (b *MemoryBackend) createConcurrentAutoWorktree(ctx context.Context, runner *git.Runner, projectName, mainRoot, threadID string) (wtPath, branch string, err error) {
	basePath, err := b.worktreeMovePath(ctx, projectName, mainRoot, threadID)
	if err != nil {
		return "", "", err
	}
	if !filepath.IsAbs(basePath) {
		return "", "", errors.New(locale.T("rpcWorktreeMoveDataDirUninit"))
	}
	if err := os.MkdirAll(filepath.Dir(basePath), 0o755); err != nil {
		return "", "", err
	}

	existingWTs, _ := runner.WorktreeList(ctx, mainRoot)
	shortID := worktreeMoveShortID(threadID)
	baseBranch := "mcode/auto-" + shortID

	pathBusy := func(p string) bool {
		if _, statErr := os.Lstat(p); statErr == nil {
			return true
		}
		for _, wt := range existingWTs {
			if samePath(wt.Path, p) {
				return true
			}
		}
		return false
	}

	for attempt := 0; attempt < 16; attempt++ {
		candPath := basePath
		candBranch := baseBranch
		if attempt > 0 {
			suffix := fmt.Sprintf("-%d", attempt+1)
			candPath = basePath + suffix
			candBranch = baseBranch + suffix
		}
		if pathBusy(candPath) {
			continue
		}
		if _, refErr := runner.RevParse(ctx, mainRoot, "refs/heads/"+candBranch); refErr == nil {
			continue
		}
		if addErr := runner.WorktreeAdd(ctx, mainRoot, candPath, candBranch, "HEAD"); addErr != nil {
			err = addErr
			continue
		}
		return candPath, candBranch, nil
	}
	if err != nil {
		return "", "", err
	}
	return "", "", errors.New("unable to allocate concurrent worktree path or branch")
}

// autoCommitSingleAgentTurn 在单代理正常完成回合后，将本轮改动自动提交到本地分支（并在需要时折叠活提交或合回主分支）。
func (b *MemoryBackend) autoCommitSingleAgentTurn(ctx context.Context, threadID, repoRoot, startRef, endRef, userPrompt string) bool {
	if repoRoot == "" {
		return false
	}
	gitCtx, cancel := context.WithTimeout(ctx, autoCommitGitTimeout)
	defer cancel()

	b.mu.Lock()
	gitRunner := b.git
	describeFn := b.autoCommitDescribe
	td, ok := b.threads[threadID]
	var (
		isAutoWT       bool
		targetMainRoot string
		wtBranch       string
		wtBaseSHA      string
		liveSHA        string
		liveMsgID      string
	)
	if ok {
		isAutoWT = td.autoWorktree
		targetMainRoot = td.autoWorktreeTargetRoot
		wtBranch = td.autoWorktreeBranch
		wtBaseSHA = td.autoWorktreeLandedSHA
		liveSHA = td.liveCommitSHA
		liveMsgID = td.liveCommitMsgID
	}
	b.mu.Unlock()
	if !ok || gitRunner == nil {
		return false
	}

	if op, err := gitRunner.OpState(gitCtx, repoRoot); err == nil && op.Kind != "" {
		return false
	}

	startSHA, err := gitRunner.RevParse(gitCtx, repoRoot, startRef)
	if err != nil || startSHA == "" {
		return false
	}
	endSHA, err := gitRunner.RevParse(gitCtx, repoRoot, endRef)
	if err != nil || endSHA == "" {
		return false
	}

	var (
		commitSHA    string
		commitParent string
		commitRoot   = repoRoot
		subject      string
		commitMsg    string
		folded       bool
		landedWT     bool
	)

	if startSHA != endSHA {
		changedPaths, err := gitRunner.DiffNames(gitCtx, repoRoot, startSHA, endSHA, nil)
		if err != nil {
			log.Printf("auto-commit diff names error (thread %s): %v", threadID, err)
			return false
		}
		if len(changedPaths) > 0 {
			curHead, headErr := gitRunner.RevParse(gitCtx, repoRoot, "HEAD")
			hasHead := headErr == nil && curHead != ""

			targetPaths := changedPaths
			if hasHead {
				remaining, remErr := gitRunner.DiffNames(gitCtx, repoRoot, curHead, endSHA, changedPaths)
				if remErr != nil {
					log.Printf("auto-commit remaining diff error (thread %s): %v", threadID, remErr)
					return false
				}
				targetPaths = remaining
			}

			if len(targetPaths) == 0 {
				if !isAutoWT {
					b.mu.Lock()
					if cur := b.threads[threadID]; cur != nil && cur.liveCommitSHA != "" && curHead != cur.liveCommitSHA {
						cur.liveCommitSHA = ""
						cur.liveCommitMsgID = ""
					}
					b.mu.Unlock()
					return false
				}
			} else {
				conflicts, scanErr := git.ScanConflictMarkers(repoRoot, targetPaths)
				if scanErr != nil {
					log.Printf("auto-commit conflict scan error (thread %s): %v", threadID, scanErr)
					return false
				}
				if len(conflicts) > 0 {
					_ = b.AppendNotice(threadID, locale.T("rpcNoticeAutoCommitConflictMarkers", "files", strings.Join(conflicts, "、")))
					return false
				}

				fallbackSubject, fallbackMsg := defaultSingleAgentCommitMessage(userPrompt, targetPaths)
				subject = fallbackSubject
				commitMsg = fallbackMsg

				if !hasHead {
					unlock := git.LockHead(repoRoot)
					sha, cerr := gitRunner.CommitPaths(gitCtx, repoRoot, targetPaths, fallbackMsg)
					unlock()
					if cerr != nil {
						log.Printf("auto-commit initial CommitPaths error (thread %s): %v", threadID, cerr)
						return false
					}
					commitSHA = sha
				} else {
					patch, perr := gitRunner.DiffBinary(gitCtx, repoRoot, startSHA, endSHA, targetPaths)
					if perr != nil {
						log.Printf("auto-commit DiffBinary error (thread %s): %v", threadID, perr)
						return false
					}
					if len(bytes.TrimSpace(patch)) > 0 {
						unlock := git.LockHead(repoRoot)
						oldHead, rerr := gitRunner.RevParse(gitCtx, repoRoot, "HEAD")
						if rerr != nil {
							unlock()
							return false
						}
						foldParent := ""
						if !isAutoWT && liveSHA != "" && oldHead == liveSHA {
							if fp, canFold := canFoldCommit(gitCtx, gitRunner, repoRoot, oldHead); canFold {
								foldParent = fp
							}
						}
						res, cerr := gitRunner.CommitPatchesOnHeadWithOptions(gitCtx, repoRoot, [][]byte{patch}, fallbackMsg, git.CommitPatchOptions{FoldParent: foldParent})
						unlock()
						if cerr != nil {
							log.Printf("auto-commit CommitPatchesOnHead error (thread %s): %v", threadID, cerr)
							return false
						}
						if len(res.Conflicts) > 0 {
							if !isAutoWT {
								b.clearLiveCommitPointer(threadID)
							}
							_ = b.AppendNotice(threadID, locale.T("rpcNoticeAutoCommitConflict", "files", strings.Join(res.Conflicts, "、")))
							return false
						}
						if res.FoldedReverted {
							b.handleFoldedRevert(threadID, liveMsgID)
							return false
						}
						if res.SHA != "" {
							commitSHA = res.SHA
							if foldParent != "" {
								folded = true
								commitParent = foldParent
							} else {
								commitParent = oldHead
							}
						}
					}
				}
			}
		}
	}

	if isAutoWT && targetMainRoot != "" {
		wtHead, err := gitRunner.RevParse(gitCtx, repoRoot, "HEAD")
		if err != nil || wtHead == "" || wtHead == wtBaseSHA {
			return false
		}
		if commitMsg == "" {
			if msg, merr := gitRunner.CommitMessage(gitCtx, repoRoot, wtHead); merr == nil && strings.TrimSpace(msg) != "" {
				commitMsg = strings.TrimSpace(msg)
			}
		}
		if subject == "" {
			subject = firstLineText(commitMsg)
			if subject == "" {
				subject, commitMsg = defaultSingleAgentCommitMessage(userPrompt, nil)
			}
		}
		if commitMsg == "" {
			commitMsg = subject
		}
		landed, landErr := b.landAutoWorktreeToMain(gitCtx, gitRunner, threadID, targetMainRoot, wtBaseSHA, wtHead, liveSHA, commitMsg)
		if landErr != nil {
			log.Printf("auto-worktree land error (thread %s): %v", threadID, landErr)
			return false
		}
		if len(landed.conflicts) > 0 {
			_ = b.AppendNotice(threadID, locale.T("rpcNoticeAutoWorktreeLandConflict", "branch", wtBranch, "files", strings.Join(landed.conflicts, "、")))
			return false
		}
		b.mu.Lock()
		if cur := b.threads[threadID]; cur != nil {
			cur.autoWorktreeLandedSHA = wtHead
		}
		b.mu.Unlock()
		landedWT = true
		if landed.reverted {
			b.handleFoldedRevert(threadID, liveMsgID)
			return true
		}
		if landed.sha == "" {
			return true
		}
		commitRoot = targetMainRoot
		commitSHA = landed.sha
		commitParent = landed.parent
		folded = landed.folded
	}

	if commitSHA == "" {
		return landedWT
	}
	if subject == "" {
		subject, _ = defaultSingleAgentCommitMessage(userPrompt, nil)
	}

	msgID := b.recordAutoCommitMessage(threadID, commitRoot, commitSHA, subject, folded, liveMsgID)

	if describeFn != nil && commitParent != "" && b.generalSettings().SourceControl.GenerateCommitMessageEnabled() {
		b.spawnAutoCommitTask(func(taskCtx context.Context) {
			b.upgradeAutoCommitDescription(taskCtx, threadID, msgID, commitRoot, commitSHA, commitParent, describeFn)
		})
	}
	return landedWT
}

func canFoldCommit(ctx context.Context, runner *git.Runner, root, head string) (parent string, ok bool) {
	parents, err := runner.CommitParents(ctx, root, head)
	if err != nil || len(parents) != 1 {
		return "", false
	}
	refs, err := runner.RefsContaining(ctx, root, head)
	if err != nil || len(refs) > 0 {
		return "", false
	}
	return parents[0], true
}

func (b *MemoryBackend) clearLiveCommitPointer(threadID string) {
	b.mu.Lock()
	if cur := b.threads[threadID]; cur != nil {
		cur.liveCommitSHA = ""
		cur.liveCommitMsgID = ""
	}
	b.mu.Unlock()
}

func (b *MemoryBackend) handleFoldedRevert(threadID, prevMsgID string) {
	nowTime := time.Now().UTC()
	var (
		toPersist []wire.ThreadMessage
		summary   wire.ThreadSummary
		ok        bool
	)
	b.mu.Lock()
	td := b.threads[threadID]
	if td != nil {
		ok = true
		b.ensureMessagesLoadedLocked(td)
		if prevMsgID != "" {
			if updated, found := b.setMessageKindLocked(td, prevMsgID, "info"); found {
				toPersist = append(toPersist, updated)
			}
			delete(td.autoCommitRecords, prevMsgID)
		}
		td.liveCommitSHA = ""
		td.liveCommitMsgID = ""
		revertedMsg, s := b.appendSystemMessageLocked(td, "info", locale.T("rpcNoticeAutoCommitReverted"), nowTime)
		toPersist = append(toPersist, revertedMsg)
		summary = s
	}
	b.mu.Unlock()
	if !ok {
		return
	}
	b.persistMessages(threadID, toPersist)
	b.hub.Publish(threadID, toPersist, nil, summary)
	if b.store != nil {
		pCtx, pCancel := persistCtx()
		_ = b.store.TouchThread(pCtx, threadID, nowTime)
		pCancel()
	}
}

func (b *MemoryBackend) recordAutoCommitMessage(threadID, commitRoot, commitSHA, subject string, folded bool, prevMsgID string) string {
	nowTime := time.Now().UTC()
	noticeKey := "rpcNoticeAutoCommit"
	if folded {
		noticeKey = "rpcNoticeAutoCommitFolded"
	}
	text := locale.T(noticeKey, "sha", shortCommitSHA(commitSHA), "subject", subject)

	var (
		toPersist []wire.ThreadMessage
		summary   wire.ThreadSummary
		msgID     string
	)
	b.mu.Lock()
	td := b.threads[threadID]
	if td != nil {
		b.ensureMessagesLoadedLocked(td)
		if folded && prevMsgID != "" {
			if updated, found := b.setMessageKindLocked(td, prevMsgID, "info"); found {
				toPersist = append(toPersist, updated)
			}
			delete(td.autoCommitRecords, prevMsgID)
		}
		msg, s := b.appendSystemMessageLocked(td, autoCommitMessageKind, text, nowTime)
		msgID = msg.ID
		td.liveCommitSHA = commitSHA
		td.liveCommitMsgID = msg.ID
		if td.autoCommitRecords == nil {
			td.autoCommitRecords = make(map[string]autoCommitRecord)
		}
		td.autoCommitRecords[msg.ID] = autoCommitRecord{
			SHA:        commitSHA,
			TargetRoot: commitRoot,
			Subject:    subject,
			Folded:     folded,
		}
		toPersist = append(toPersist, msg)
		summary = s
	}
	b.mu.Unlock()

	if msgID == "" {
		return ""
	}
	b.persistMessages(threadID, toPersist)
	b.hub.Publish(threadID, toPersist, nil, summary)
	if b.store != nil {
		pCtx, pCancel := persistCtx()
		_ = b.store.TouchThread(pCtx, threadID, nowTime)
		pCancel()
	}
	return msgID
}

func (b *MemoryBackend) setMessageKindLocked(td *memoryThread, msgID, kind string) (wire.ThreadMessage, bool) {
	for i := len(td.messages) - 1; i >= 0; i-- {
		if td.messages[i].ID == msgID {
			k := kind
			td.messages[i].Kind = &k
			return td.messages[i], true
		}
	}
	return wire.ThreadMessage{}, false
}

func (b *MemoryBackend) upgradeAutoCommitDescription(
	ctx context.Context,
	threadID, msgID, root, commitSHA, parentSHA string,
	describe func(ctx context.Context, diff string) (string, error),
) {
	if ctx == nil {
		ctx = context.Background()
	}
	b.mu.Lock()
	runner := b.git
	b.mu.Unlock()
	if runner == nil || describe == nil || msgID == "" || root == "" || commitSHA == "" || parentSHA == "" {
		return
	}

	descCtx, cancel := context.WithTimeout(ctx, autoCommitDescribeTimeout)
	defer cancel()

	diff, _, err := runner.DiffText(descCtx, root, parentSHA, commitSHA, nil, 12000)
	if err != nil || strings.TrimSpace(diff) == "" {
		return
	}
	rawDesc, err := describe(descCtx, diff)
	if err != nil || descCtx.Err() != nil {
		return
	}
	cleaned := strings.TrimSpace(rawDesc)
	if cleaned == "" {
		return
	}

	unlock := git.LockHead(root)
	curHead, err := runner.RevParse(descCtx, root, "HEAD")
	if err != nil || curHead != commitSHA {
		unlock()
		return
	}
	parent, ok := canFoldCommit(descCtx, runner, root, commitSHA)
	if !ok || parent == "" {
		unlock()
		return
	}
	tree, err := runner.RevParse(descCtx, root, commitSHA+"^{tree}")
	if err != nil || tree == "" {
		unlock()
		return
	}
	newSHA, err := runner.CommitTree(descCtx, root, tree, parent, cleaned)
	if err != nil || newSHA == "" {
		unlock()
		return
	}
	if err := runner.UpdateHeadCAS(descCtx, root, commitSHA, newSHA); err != nil {
		unlock()
		return
	}
	unlock()

	subject := firstLineText(cleaned)
	var (
		updated wire.ThreadMessage
		summary wire.ThreadSummary
		found   bool
	)
	b.mu.Lock()
	if td := b.threads[threadID]; td != nil {
		b.ensureMessagesLoadedLocked(td)
		if td.liveCommitSHA == commitSHA {
			td.liveCommitSHA = newSHA
		}
		if rec, exists := td.autoCommitRecords[msgID]; exists && rec.SHA == commitSHA {
			rec.SHA = newSHA
			rec.Subject = subject
			td.autoCommitRecords[msgID] = rec
		}
		recFolded := td.autoCommitRecords[msgID].Folded
		for i := len(td.messages) - 1; i >= 0; i-- {
			if td.messages[i].ID == msgID {
				// 仅当该消息仍为未撤销的 auto_commit 时更新文本。
				if td.messages[i].Kind != nil && *td.messages[i].Kind == autoCommitMessageKind {
					noticeKey := "rpcNoticeAutoCommit"
					if recFolded {
						noticeKey = "rpcNoticeAutoCommitFolded"
					}
					td.messages[i].Text = locale.T(noticeKey, "sha", shortCommitSHA(newSHA), "subject", subject)
					updated = td.messages[i]
					summary = b.summaryForPublishLocked(td)
					found = true
				}
				break
			}
		}
	}
	b.mu.Unlock()
	if found {
		b.persistMessages(threadID, []wire.ThreadMessage{updated})
		b.hub.Publish(threadID, []wire.ThreadMessage{updated}, nil, summary)
	}
}

type autoLandResult struct {
	sha       string
	parent    string
	folded    bool
	reverted  bool
	conflicts []string
}

func (b *MemoryBackend) landAutoWorktreeToMain(
	ctx context.Context,
	runner *git.Runner,
	threadID, mainRoot, baseSHA, wtHead, liveMainSHA, message string,
) (autoLandResult, error) {
	unlock := git.LockHead(mainRoot)
	defer unlock()

	if op, err := runner.OpState(ctx, mainRoot); err == nil && op.Kind != "" {
		return autoLandResult{conflicts: []string{string(op.Kind)}}, nil
	}

	oldHead, err := runner.RevParse(ctx, mainRoot, "HEAD")
	if err != nil || oldHead == "" {
		return autoLandResult{}, err
	}
	if baseSHA == "" {
		baseSHA = oldHead
	}

	merged, err := runner.MergeTreeOnto(ctx, mainRoot, baseSHA, oldHead, wtHead)
	if err != nil {
		return autoLandResult{}, err
	}
	if len(merged.Conflicts) > 0 {
		return autoLandResult{conflicts: merged.Conflicts}, nil
	}
	oldTree, err := runner.RevParse(ctx, mainRoot, oldHead+"^{tree}")
	if err != nil {
		return autoLandResult{}, err
	}
	if merged.Tree == oldTree {
		return autoLandResult{}, nil
	}

	parent := oldHead
	folded := false
	if liveMainSHA != "" && oldHead == liveMainSHA {
		if fp, canFold := canFoldCommit(ctx, runner, mainRoot, oldHead); canFold {
			parent = fp
			folded = true
		}
	}
	if folded {
		parentTree, err := runner.RevParse(ctx, mainRoot, parent+"^{tree}")
		if err != nil {
			return autoLandResult{}, err
		}
		if merged.Tree == parentTree {
			paths, err := runner.DiffTreeNames(ctx, mainRoot, oldHead, parent)
			if err != nil {
				return autoLandResult{}, err
			}
			landRef := fmt.Sprintf("refs/mcode/single-land/%s", worktreeMoveShortID(threadID))
			wtSnap, err := runner.CheckpointNormalized(ctx, mainRoot, landRef, "mcode single-agent land checkpoint")
			if err != nil {
				return autoLandResult{}, err
			}
			defer func() {
				delCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
				_ = runner.DeleteRefsWithPrefix(delCtx, mainRoot, landRef)
				cancel()
			}()
			preflight, err := runner.MergeTreeOnto(ctx, mainRoot, oldHead, wtSnap, parent)
			if err != nil {
				return autoLandResult{}, err
			}
			if len(preflight.Conflicts) > 0 {
				return autoLandResult{conflicts: preflight.Conflicts}, nil
			}
			patch, err := runner.DiffTreesBinary(ctx, mainRoot, wtSnap, preflight.Tree)
			if err != nil {
				return autoLandResult{}, err
			}
			snap, err := snapshotAutoCommitFiles(mainRoot, paths)
			if err != nil {
				return autoLandResult{}, err
			}
			if len(bytes.TrimSpace(patch)) > 0 {
				res, err := runner.ApplyPatch3Way(ctx, mainRoot, patch)
				if err != nil || res.Conflicted {
					_ = snap.restore()
					if err == nil {
						return autoLandResult{conflicts: paths}, nil
					}
					return autoLandResult{}, err
				}
			}
			if _, err := runner.AdvanceHead(ctx, mainRoot, oldHead, parent); err != nil {
				_ = snap.restore()
				if errors.Is(err, git.ErrHeadMoved) || errors.Is(err, git.ErrIndexLocked) {
					return autoLandResult{conflicts: paths}, nil
				}
				return autoLandResult{}, err
			}
			return autoLandResult{reverted: true}, nil
		}
	}

	newSHA, err := runner.CommitTree(ctx, mainRoot, merged.Tree, parent, message)
	if err != nil {
		return autoLandResult{}, err
	}
	landRef := fmt.Sprintf("refs/mcode/single-land/%s", worktreeMoveShortID(threadID))
	wtSnap, err := runner.CheckpointNormalized(ctx, mainRoot, landRef, "mcode single-agent land checkpoint")
	if err != nil {
		return autoLandResult{}, err
	}
	defer func() {
		delCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		_ = runner.DeleteRefsWithPrefix(delCtx, mainRoot, landRef)
		cancel()
	}()
	preflight, err := runner.MergeTreeOnto(ctx, mainRoot, oldHead, wtSnap, newSHA)
	if err != nil {
		return autoLandResult{}, err
	}
	if len(preflight.Conflicts) > 0 {
		return autoLandResult{conflicts: preflight.Conflicts}, nil
	}
	paths, err := runner.DiffTreeNames(ctx, mainRoot, oldHead, newSHA)
	if err != nil {
		return autoLandResult{}, err
	}
	patch, err := runner.DiffTreesBinary(ctx, mainRoot, wtSnap, preflight.Tree)
	if err != nil {
		return autoLandResult{}, err
	}
	snap, err := snapshotAutoCommitFiles(mainRoot, paths)
	if err != nil {
		return autoLandResult{}, err
	}
	if len(bytes.TrimSpace(patch)) > 0 {
		res, err := runner.ApplyPatch3Way(ctx, mainRoot, patch)
		if err != nil || res.Conflicted {
			_ = snap.restore()
			if err == nil {
				return autoLandResult{conflicts: paths}, nil
			}
			return autoLandResult{}, err
		}
	}
	if _, err := runner.AdvanceHead(ctx, mainRoot, oldHead, newSHA); err != nil {
		_ = snap.restore()
		if errors.Is(err, git.ErrHeadMoved) || errors.Is(err, git.ErrIndexLocked) {
			return autoLandResult{conflicts: paths}, nil
		}
		return autoLandResult{}, err
	}
	return autoLandResult{sha: newSHA, parent: parent, folded: folded}, nil
}

// tryCleanupAutoWorktrees 在主检出不再被任何单代理占用且并发临时工作树均已安全落地时，
// 清理临时 worktree 与分支并切回主工作目录。
func (b *MemoryBackend) tryCleanupAutoWorktrees(ctx context.Context, mainRoot string) {
	if mainRoot == "" || !b.generalSettings().SourceControl.AutoCleanupMergedWorktreesEnabled() {
		return
	}
	gitCtx, cancel := context.WithTimeout(ctx, autoCommitGitTimeout)
	defer cancel()

	type candidate struct {
		threadID  string
		wtPath    string
		branch    string
		landedSHA string
	}

	b.mu.Lock()
	runner := b.git
	if runner == nil {
		b.mu.Unlock()
		return
	}
	var list []candidate
	for id, td := range b.threads {
		if td == nil {
			continue
		}
		if td.activeCheckoutRoot != "" && samePath(td.activeCheckoutRoot, mainRoot) {
			b.mu.Unlock()
			return
		}
		if td.summary.IsRunning && !td.autoWorktree {
			dir := td.workDir
			if dir == "" {
				dir = b.projectWorkDirLocked(td)
			}
			if dir != "" && samePath(dir, mainRoot) {
				b.mu.Unlock()
				return
			}
		}
		if td.autoWorktree && samePath(td.autoWorktreeTargetRoot, mainRoot) &&
			!td.summary.IsRunning && td.runTurnID == "" &&
			len(td.followUps) == 0 && td.pendingSend == nil &&
			td.workDir != "" && td.autoWorktreeLandedSHA != "" {
			list = append(list, candidate{
				threadID:  id,
				wtPath:    td.workDir,
				branch:    td.autoWorktreeBranch,
				landedSHA: td.autoWorktreeLandedSHA,
			})
		}
	}
	b.mu.Unlock()

	for _, item := range list {
		entries, err := runner.Status(gitCtx, item.wtPath)
		if err != nil || len(entries) > 0 {
			continue
		}
		wtHead, err := runner.RevParse(gitCtx, item.wtPath, "HEAD")
		if err != nil || wtHead != item.landedSHA {
			continue
		}

		b.mu.Lock()
		// 二次核对主检出仍空闲且目标会话状态未变。
		busy := false
		for _, td := range b.threads {
			if td != nil && td.activeCheckoutRoot != "" && samePath(td.activeCheckoutRoot, mainRoot) {
				busy = true
				break
			}
		}
		td := b.threads[item.threadID]
		if busy || td == nil || !td.autoWorktree || td.summary.IsRunning || td.runTurnID != "" ||
			len(td.followUps) > 0 || td.pendingSend != nil ||
			!samePath(td.workDir, item.wtPath) || td.autoWorktreeLandedSHA != item.landedSHA {
			b.mu.Unlock()
			continue
		}
		td.workDir = ""
		td.summary.WorktreeRequested = false
		td.autoWorktree = false
		td.autoWorktreeTargetRoot = ""
		td.autoWorktreeBranch = ""
		td.autoWorktreeLandedSHA = ""
		if td.sessionID != "" {
			td.sessionID = ""
			td.sessionEpoch++
			td.continuationSent = false
			b.ensureMessagesLoadedLocked(td)
			td.needsHandoff = len(td.messages) > 0
		}
		td.summary.UpdatedAt = b.nowLocked().Format(time.RFC3339Nano)
		summary := b.summaryForPublishLocked(td)
		hook := b.threadsChangedHook
		b.mu.Unlock()

		b.persistThreadWorkDir(item.threadID, "", false)
		b.hub.Publish(item.threadID, nil, nil, summary)
		if hook != nil {
			hook(wire.ThreadsChanged{Threads: []wire.ThreadSummary{summary}})
		}

		_ = runner.WorktreeRemove(gitCtx, mainRoot, item.wtPath, true)
		if item.branch != "" {
			_ = runner.BranchDelete(gitCtx, mainRoot, item.branch, true)
		}
		_ = os.RemoveAll(item.wtPath)
	}
}

// UndoAutoCommit 将自动提交回退到其父提交并把改动放回工作区，保留用户原有的暂存区内容。
func (b *MemoryBackend) UndoAutoCommit(ctx context.Context, threadID, msgID string) error {
	b.mu.Lock()
	runner := b.git
	td, ok := b.threads[threadID]
	if !ok {
		b.mu.Unlock()
		return &wire.RPCError{Code: wire.ErrCodeResourceNotFound, Message: fmt.Sprintf("thread %s not found", threadID)}
	}
	b.ensureMessagesLoadedLocked(td)

	rec, hasRec := td.autoCommitRecords[msgID]
	var fallbackSHA, fallbackSubject string
	var msgFound, isUndoable bool
	for i := len(td.messages) - 1; i >= 0; i-- {
		if td.messages[i].ID == msgID {
			msgFound = true
			if td.messages[i].Kind != nil && *td.messages[i].Kind == autoCommitMessageKind {
				isUndoable = true
			}
			fallbackSHA, fallbackSubject = parseAutoCommitNoticeText(td.messages[i].Text)
			break
		}
	}
	targetRoot := rec.TargetRoot
	if targetRoot == "" {
		if td.autoWorktreeTargetRoot != "" {
			targetRoot = td.autoWorktreeTargetRoot
		} else if td.workDir != "" {
			targetRoot = td.workDir
		} else {
			targetRoot = b.projectWorkDirLocked(td)
		}
	}
	b.mu.Unlock()

	if runner == nil {
		return errors.New(locale.T("rpcGitNotEnabled"))
	}
	if !msgFound || !isUndoable {
		return errors.New(locale.T("rpcUndoAutoCommitNotFound"))
	}

	expectedSHA := rec.SHA
	if expectedSHA == "" {
		expectedSHA = fallbackSHA
	}
	subject := rec.Subject
	if subject == "" {
		subject = fallbackSubject
	}
	if !hasRec && expectedSHA == "" {
		return errors.New(locale.T("rpcUndoAutoCommitNotFound"))
	}

	root, err := runner.RepoRoot(ctx, targetRoot)
	if err != nil || root == "" {
		return errors.New(locale.T("rpcUndoAutoCommitNotFound"))
	}

	unlock := git.LockHead(root)
	defer unlock()

	curHead, err := runner.RevParse(ctx, root, "HEAD")
	if err != nil || curHead == "" {
		return errors.New(locale.T("rpcUndoAutoCommitHeadMoved"))
	}
	if (len(expectedSHA) >= 40 && curHead != expectedSHA) || !strings.HasPrefix(curHead, expectedSHA) {
		return errors.New(locale.T("rpcUndoAutoCommitHeadMoved"))
	}
	if refs, err := runner.RefsContaining(ctx, root, curHead); err != nil || len(refs) > 0 {
		return errors.New(locale.T("rpcUndoAutoCommitPushed"))
	}
	parents, err := runner.CommitParents(ctx, root, curHead)
	if err != nil || len(parents) != 1 {
		return errors.New(locale.T("rpcUndoAutoCommitNoParent"))
	}
	if _, err := runner.AdvanceHead(ctx, root, curHead, parents[0]); err != nil {
		return err
	}

	if subject == "" {
		if msg, merr := runner.CommitMessage(ctx, root, curHead); merr == nil {
			subject = firstLineText(msg)
		}
	}
	undoneText := locale.T("rpcNoticeAutoCommitUndone", "sha", shortCommitSHA(curHead), "subject", subject)

	nowTime := time.Now().UTC()
	var (
		updated   wire.ThreadMessage
		summary   wire.ThreadSummary
		persisted bool
	)
	b.mu.Lock()
	if cur := b.threads[threadID]; cur != nil {
		b.ensureMessagesLoadedLocked(cur)
		if cur.liveCommitSHA == curHead || cur.liveCommitMsgID == msgID {
			cur.liveCommitSHA = ""
			cur.liveCommitMsgID = ""
		}
		delete(cur.autoCommitRecords, msgID)
		for i := len(cur.messages) - 1; i >= 0; i-- {
			if cur.messages[i].ID == msgID {
				k := autoCommitUndoneMessageKind
				cur.messages[i].Kind = &k
				cur.messages[i].Text = undoneText
				cur.summary.UpdatedAt = nowTime.Format(time.RFC3339Nano)
				updated = cur.messages[i]
				summary = b.summaryForPublishLocked(cur)
				persisted = true
				break
			}
		}
	}
	b.mu.Unlock()

	if persisted {
		b.persistMessages(threadID, []wire.ThreadMessage{updated})
		b.hub.Publish(threadID, []wire.ThreadMessage{updated}, nil, summary)
	}
	return nil
}

func parseAutoCommitNoticeText(text string) (shaPrefix, subject string) {
	left, right, ok := strings.Cut(text, " · ")
	if !ok {
		return "", ""
	}
	fields := strings.Fields(strings.TrimSpace(left))
	if len(fields) == 0 {
		return "", strings.TrimSpace(right)
	}
	return fields[len(fields)-1], strings.TrimSpace(right)
}

func defaultSingleAgentCommitMessage(userPrompt string, paths []string) (subject, message string) {
	prompt := firstLineText(userPrompt)
	commitType := singleAgentCommitType(prompt, paths)
	rest := prompt
	for _, prefix := range []string{"feat", "fix", "refactor", "test", "docs", "style", "perf", "chore"} {
		lower := strings.ToLower(prompt)
		if strings.HasPrefix(lower, prefix+":") || strings.HasPrefix(lower, prefix+"：") {
			rest = strings.TrimSpace(prompt[len(prefix)+1:])
			if strings.HasPrefix(rest, "：") {
				rest = strings.TrimSpace(strings.TrimPrefix(rest, "："))
			}
			break
		}
	}
	if rest == "" {
		subject = commitType + ": auto-commit edits"
	} else {
		subject = truncateCommitRunes(commitType+": "+rest, 72)
	}
	return subject, subject
}

func singleAgentCommitType(prompt string, paths []string) string {
	lower := strings.ToLower(prompt)
	for _, group := range []struct {
		typ   string
		words []string
	}{
		{"fix", []string{"修复", "修正", "fix", "bug", "崩溃", "报错"}},
		{"refactor", []string{"重构", "拆分", "重命名", "refactor"}},
		{"docs", []string{"文档", "readme", "docs"}},
		{"test", []string{"测试", "test"}},
		{"feat", []string{"新增", "添加", "支持", "实现", "feat"}},
	} {
		for _, w := range group.words {
			if strings.Contains(lower, w) {
				return group.typ
			}
		}
	}
	allTest, allDocs := len(paths) > 0, len(paths) > 0
	for _, p := range paths {
		sl := filepath.ToSlash(strings.TrimSpace(p))
		if !strings.HasSuffix(sl, "_test.go") && !strings.Contains(sl, "/testdata/") {
			allTest = false
		}
		if !strings.HasSuffix(strings.ToLower(sl), ".md") && !strings.HasPrefix(sl, "docs/") {
			allDocs = false
		}
	}
	if allTest {
		return "test"
	}
	if allDocs {
		return "docs"
	}
	return "feat"
}

func truncateCommitRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return string(runes[:max-1]) + "…"
}

type autoCommitSnapshotEntry struct {
	rel     string
	exists  bool
	mode    os.FileMode
	data    []byte
	symlink string
}

type autoCommitFileSnapshot struct {
	root  string
	files []autoCommitSnapshotEntry
}

func snapshotAutoCommitFiles(root string, paths []string) (*autoCommitFileSnapshot, error) {
	snap := &autoCommitFileSnapshot{root: root}
	seen := make(map[string]struct{})
	for _, p := range paths {
		rel := filepath.ToSlash(filepath.Clean(strings.TrimSpace(p)))
		if rel == "" || rel == "." || strings.HasPrefix(rel, "../") {
			continue
		}
		if _, ok := seen[rel]; ok {
			continue
		}
		seen[rel] = struct{}{}
		abs := filepath.Join(root, filepath.FromSlash(rel))
		e := autoCommitSnapshotEntry{rel: rel}
		info, err := os.Lstat(abs)
		switch {
		case errors.Is(err, os.ErrNotExist):
		case err != nil:
			return nil, err
		case info.Mode()&os.ModeSymlink != 0:
			target, err := os.Readlink(abs)
			if err != nil {
				return nil, err
			}
			e.exists, e.mode, e.symlink = true, info.Mode(), target
		case info.Mode().IsRegular():
			data, err := os.ReadFile(abs)
			if err != nil {
				return nil, err
			}
			e.exists, e.mode, e.data = true, info.Mode().Perm(), data
		default:
			continue
		}
		snap.files = append(snap.files, e)
	}
	return snap, nil
}

func (s *autoCommitFileSnapshot) restore() error {
	var failed []string
	for _, e := range s.files {
		abs := filepath.Join(s.root, filepath.FromSlash(e.rel))
		if err := os.Remove(abs); err != nil && !errors.Is(err, os.ErrNotExist) {
			failed = append(failed, e.rel)
			continue
		}
		if !e.exists {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			failed = append(failed, e.rel)
			continue
		}
		var err error
		if e.symlink != "" {
			err = os.Symlink(e.symlink, abs)
		} else if err = os.WriteFile(abs, e.data, e.mode); err == nil {
			err = os.Chmod(abs, e.mode)
		}
		if err != nil {
			failed = append(failed, e.rel)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("failed to restore files: %s", strings.Join(failed, ", "))
	}
	return nil
}
