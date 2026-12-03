package mcodeui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"mcode/internal/locale"
)

func (s *chatState) openTaskDetail(task KanbanTask) {
	s.openTaskDetailFromGoal(task, false)
}

func (s *chatState) openTaskDetailFromGoal(task KanbanTask, fromGoal bool) {
	ks := getKanbanState(s)
	kanbanMu.Lock()
	if fromGoal && ks.goalDetailOpen {
		ks.detailGoalID = ks.goalID
	} else {
		ks.detailGoalID = ""
		ks.goalDetailOpen = false
	}
	ks.detailMoreOpen = false
	ks.detailDeleteOpen = false
	ks.detailCancelOpen = false
	ks.detailFocusReturnID = ""
	ks.detailTab = "result"
	if task.Status == "review" || task.Column == "review" {
		ks.detailTab = "diff"
	}
	kanbanMu.Unlock()
	s.loadTaskDetail(task, true)
}

func (s *chatState) closeTaskDetail() {
	ks := getKanbanState(s)
	if ks == nil {
		return
	}
	kanbanMu.Lock()
	if ks.detailCancel != nil {
		ks.detailCancel()
		ks.detailCancel = nil
	}
	if !ks.goalDetailOpen {
		ks.detailFocusReturnID = ks.detailTaskID
	}
	ks.detailTaskID = ""
	ks.detailGoalID = ""
	ks.detailMoreOpen = false
	ks.detailDeleteOpen = false
	ks.detailCancelOpen = false
	ks.detailLoading = false
	ks.detailErr = ""
	ks.detailMessages = nil
	if ks.detailReview != nil {
		ks.detailReview.reset()
	}
	ks.detailFiles = nil
	ks.detailDiffErr = ""
	ks.detailFeedback = ""
	ks.detailConflict = false
	ks.detailLoadID++
	kanbanMu.Unlock()
	s.mu.Lock()
	s.stewardBoard.detailTaskID = ""
	s.mu.Unlock()
	modalDragReset(modalDragKanbanTaskDetail)
	s.invalidate()
}

// renderTaskDetail 使用与宽屏详情栏相同的内容构建窄屏 sheet。
func renderTaskDetail(c *ui.Context, s *chatState, ks *kanbanState) {
	renderTaskDetailDrawerSheet(c, taskDetailDrawerSheetOpts{
		SheetKey: "kanban-detail-sheet",
		OnClose:  s.closeTaskDetail,
		Content:  func() { renderTaskDetailContent(c, s, ks) },
	})
}

func renderTaskDetailContent(c *ui.Context, s *chatState, ks *kanbanState) {
	kanbanMu.Lock()
	taskID, threadID, revision := ks.detailTaskID, ks.detailThreadID, ks.detailRevision
	tab, loading, detailErr, diffErr := ks.detailTab, ks.detailLoading, ks.detailErr, ks.detailDiffErr
	if ks.detailReview == nil {
		ks.detailReview = newChangeReviewState()
	}
	messages, detailReview, files, truncated := ks.detailMessages, ks.detailReview, ks.detailFiles, ks.detailDiffTruncated
	conflict, boardLoading, boardErr := ks.detailConflict, ks.loading, ks.err
	tasks, goals := ks.board.Tasks, ks.board.Goals
	goalBack := ks.detailGoalID
	kanbanMu.Unlock()
	if taskID == "" {
		return
	}
	var task *KanbanTask
	for i := range tasks {
		if tasks[i].ID == taskID {
			task = &tasks[i]
			break
		}
	}
	var leading func()
	if goalBack != "" {
		label := locale.T("swmGoalBack")
		for _, goal := range goals {
			if goal.ID == goalBack {
				label = "← " + goal.Title
				break
			}
		}
		leading = func() {
			Button(c.Key("kanban-task-detail-back"), ButtonOpts{Text: label, Label: locale.T("swmGoalBackA11y"), Variant: ButtonGhost, OnClick: s.closeTaskDetail})
		}
	}
	closeDetail := func() {
		kanbanMu.Lock()
		ks.goalDetailOpen = false
		kanbanMu.Unlock()
		s.closeTaskDetail()
	}
	ui.Column(c.Key("kanban-task-detail")).Label("kanban-task-detail").Fill().MinWidth(0).
		Gap(0).Children(func() {
		if task == nil {
			renderTaskDetailDrawerHeader(c, taskDetailDrawerHeaderOpts{
				Key:           "kanban-detail-header",
				Leading:       leading,
				FallbackTitle: locale.T("swmKanbanDetailTitle"),
				CloseKey:      "kanban-task-detail-close",
				CloseLabel:    "kanban-task-detail-close",
				CloseTooltip:  locale.T("swmKanbanDetailCloseA11y"),
				OnClose:       closeDetail,
			})
			ui.Column(c.Key("kanban-task-detail-empty-wrap")).Grow(1).FillWidth().Center().Padding(Space5).Children(func() {
				renderTaskDetailDrawerEmpty(c, "kanban-task-detail-empty", locale.T("swmKanbanDetailNotFound"))
			})
			return
		}
		busy := kanbanTaskBusy(ks, task.ID)
		openExecutionThread := func(target KanbanTask) {
			if target.ThreadID == "" {
				return
			}
			if s.tasksWindowView == "" {
				s.closeTaskDetail()
				if isStewardTaskOrigin(target.Origin) {
					openStewardTask(s, stewardResult{
						Task:    target.ID,
						Thread:  target.ThreadID,
						Status:  target.Status,
						Summary: target.ResultSummary,
					})
					return
				}
			}
			s.revealThread(target.ThreadID)
		}
		var onOpenThread func()
		if task.ThreadID != "" {
			curTask := *task
			onOpenThread = func() { openExecutionThread(curTask) }
		}
		renderTaskDetailDrawerHeader(c, taskDetailDrawerHeaderOpts{
			Key:           "kanban-detail-header",
			Leading:       leading,
			OriginSteward: isStewardTaskOrigin(task.Origin),
			StatusLabel:   kanbanTaskBadgeLabel(*task),
			StatusColor:   kanbanStatusColor(c, task.Status),
			ProjectName:   projectNameFor(s, task.ProjectID),
			ThreadID:      task.ThreadID,
			OnOpenThread:  onOpenThread,
			ExtraActions: func() {
				if s.tasksWindowView == "" && s.openTasksWindowTargetFn != nil {
					curTask := *task
					Button(c.Key("kanban-detail-open-tasks-window"), ButtonOpts{
						Text:    locale.T("swmKanbanOpenInTasksWindow"),
						Label:   locale.T("swmKanbanOpenInTasksWindow"),
						Variant: ButtonGhost,
						Size:    ControlSM,
						OnClick: func() {
							s.closeTaskDetail()
							s.openTasksWindowTarget(taskCenterTarget{
								Kind:      "task",
								ID:        curTask.ID,
								ProjectID: curTask.ProjectID,
								Title:     curTask.Title,
							})
						},
					})
				}
				more := IconButton(c.Key("kanban-detail-more"), IconButtonProps{Icon: IconMoreHorizontal(), Label: locale.T("swmKanbanMoreA11y"), Variant: ButtonGhost, OnClick: func() { ks.detailMoreOpen = true }})
				appPopover(c.Key("kanban-detail-more-popover"), more, &ks.detailMoreOpen, nil, func() {
					popoverCard(c, ui.Column(c.Key("kanban-detail-more-menu"))).Padding(Space2).Gap(Space1).Children(func() {
						for _, opt := range kanbanActions(*task, busy).menu {
							opt := opt
							if opt.status == "in_progress" && task.CanStart || opt.status == "done" && task.Status == "review" {
								continue
							}
							Button(c.Key("kanban-detail-move-"+opt.status), ButtonOpts{Text: locale.T("swmKanbanMoveTo", "target", opt.label), Label: "kanban-detail-move-" + opt.status, Variant: ButtonGhost, OnClick: func() { ks.detailMoreOpen = false; s.performKanbanTarget(*task, opt.status) }})
						}
						Button(c.Key("kanban-detail-copy-id"), ButtonOpts{Text: locale.T("swmKanbanCopyID"), Variant: ButtonGhost, OnClick: func() { c.WriteClipboard(task.ID); ks.detailMoreOpen = false }})
						if kanbanTaskCanCancel(task.Status) {
							Button(c.Key("kanban-detail-cancel"), ButtonOpts{Text: locale.T("swmKanbanCancelTask"), Label: "kanban-detail-cancel", Variant: ButtonGhost, Disabled: busy, OnClick: func() { ks.detailMoreOpen = false; ks.detailCancelOpen = true }})
						}
						Button(c.Key("kanban-detail-delete"), ButtonOpts{Text: locale.T("commonDelete"), Label: "kanban-detail-delete", Variant: ButtonDanger, Disabled: busy, OnClick: func() { ks.detailMoreOpen = false; ks.detailDeleteOpen = true }})
					})
				})
			},
			CloseKey:     "kanban-task-detail-close",
			CloseLabel:   "kanban-task-detail-close",
			CloseTooltip: locale.T("swmKanbanDetailCloseA11y"),
			OnClose:      closeDetail,
		})
		if ks.detailEditField == "title" && ks.detailEditTaskID == task.ID {
			in := ui.TextInput(c.Key("kanban-detail-title-edit"), &ks.detailEditTitle).Label(locale.T("swmKanbanTaskTitle")).FillWidth().AutoFocus()
			in.OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEscape {
					ks.detailEditField = ""
					s.invalidate()
					return true
				}
				if k.Key == ui.KeyEnter && k.Mods == 0 {
					ks.detailEditTitle = k.Text()
					s.commitKanbanDetailEdit(*task, "title")
					return true
				}
				return false
			})
			focused := in.Focused()
			if focused && !ks.detailEditHadFocus {
				in.SetTextSelection(0, len([]rune(ks.detailEditTitle)))
				ks.detailEditHadFocus = true
			} else if focused {
				ks.detailEditHadFocus = true
			} else if ks.detailEditHadFocus {
				ks.detailEditHadFocus = false
				s.commitKanbanDetailEdit(*task, "title")
			}
		} else {
			title := ui.Text(c.Key("kanban-detail-title"), task.Title).Padding(0, Space5).FontSize(uiFont(TypeTitle)).FontWeight(600).TextColor(ThemePrimaryText(c)).Focusable()
			if title.Clicked() && s.kanbanEditAvailable() {
				ks.detailEditField, ks.detailEditTaskID = "title", task.ID
				ks.detailEditTitle, ks.detailEditOrigTitle = task.Title, task.Title
				ks.detailEditHadFocus = false
			}
		}
		RenderConfirmDialog(c, ConfirmDialog{
			Key:             "kanban-detail-delete-dialog",
			Open:            ks.detailDeleteOpen,
			Tone:            ConfirmDanger,
			Title:           locale.T("swmKanbanDeleteTaskTitle"),
			Body:            locale.T("swmActionIrreversible"),
			ConfirmLabel:    locale.T("commonDelete"),
			ConfirmA11y:     "kanban-detail-delete-confirm",
			CancelLabel:     locale.T("commonCancel"),
			CancelA11y:      "kanban-detail-delete-cancel",
			ConfirmDisabled: kanbanTaskBusy(ks, task.ID),
			OnConfirm:       func() { ks.detailDeleteOpen = false; s.deleteKanbanTask(*task) },
			OnCancel:        func() { ks.detailDeleteOpen = false },
		})
		renderCancelTaskConfirmDialog(c, "kanban-detail-cancel-dialog", ks.detailCancelOpen && kanbanTaskCanCancel(task.Status), kanbanTaskBusy(ks, task.ID),
			func() { ks.detailCancelOpen = false; s.cancelKanbanTask(task.ID, task.Revision) },
			func() { ks.detailCancelOpen = false },
		)
		if task.ThreadID != threadID || task.Revision != revision {
			s.loadTaskDetail(*task, false)
		}
		var goalLink *KanbanGoal
		for i := range goals {
			if goals[i].ID == task.GoalID {
				goalLink = &goals[i]
				break
			}
		}
		if goalLink != nil || task.ReviewStatus == "merge_failed" {
			ui.Row(c.Key("kanban-detail-meta")).Padding(Space3, Space5).Gap(Space3).Children(func() {
				if goalLink != nil {
					goal := *goalLink
					Button(c.Key("kanban-detail-goal"), ButtonOpts{Text: goal.Title, Label: locale.T("swmGoalOpenA11y"), Variant: ButtonGhost, OnClick: func() {
						kanbanMu.Lock()
						ks.goalID = goal.ID
						ks.goalDetailOpen = true
						kanbanMu.Unlock()
						s.closeTaskDetail()
					}})
				}
				if task.ReviewStatus == "merge_failed" {
					reason := task.LastFailureReason
					if reason == "" {
						reason = task.ReviewFeedback
					}
					ui.Text(c, locale.T("swmMergeFailedErr", "err", reason)).TextColor(ThemeDanger(c))
				}
			})
		}
		ui.Row(c.Key("kanban-detail-tabs")).Padding(Space3, Space5, 0, Space5).Gap(Space2).Children(func() {
			for _, item := range []struct{ id, label string }{{"result", locale.T("swmKanbanTabResult")}, {"diff", locale.T("swmKanbanTabDiff")}, {"session", locale.T("swmKanbanTabSession")}} {
				item := item
				variant := ButtonGhost
				if tab == item.id {
					variant = ButtonSecondary
				}
				Button(c.Key("kanban-detail-tab-"+item.id), ButtonOpts{Text: item.label, Label: "kanban-detail-tab-" + item.id, Variant: variant, OnClick: func() {
					kanbanMu.Lock()
					ks.detailTab = item.id
					kanbanMu.Unlock()
					s.loadTaskDetail(*task, false)
					s.invalidate()
				}})
			}
		})
		ui.Scroll(c.Key("kanban-task-detail-scroll-" + tab)).Grow(1).FillWidth().Children(func() {
			ui.Column(c.Key("kanban-task-detail-body-"+tab)).FillWidth().Padding(Space3, Space5).Gap(Space3).Transition(motionFeedback(c)).Children(func() {
				if conflict {
					ui.Text(c, locale.T("swmKanbanDetailConflict")).TextColor(ThemeDanger(c))
					if boardLoading {
						ui.Text(c, locale.T("swmKanbanRefreshing")).TextColor(ThemeSecondaryText(c))
					} else if boardErr != "" {
						ui.Text(c, locale.T("swmRefreshFailed", "err", boardErr)).TextColor(ThemeDanger(c))
						Button(c.Key("kanban-task-detail-refresh"), ButtonOpts{Text: locale.T("swmKanbanRefreshRetry"), Label: "kanban-task-detail-refresh", Variant: ButtonSecondary, OnClick: s.refreshKanban})
					}
				}
				switch tab {
				case "diff":
					renderChangeReviewDiff(c, "kanban-detail-diff", detailReview, changeReviewDiffOpts{
						Files:              files,
						Loading:            loading,
						LoadingText:        locale.T("swmKanbanLoadingDiff"),
						Err:                diffErr,
						ErrPrefix:          locale.T("swmKanbanDiffLoadErr", "err", ""),
						Truncated:          truncated,
						EmptyText:          locale.T("swmNoChanges"),
						OnRetry:            func() { s.loadTaskDetail(*task, false) },
						RetryKey:           "kanban-detail-diff-retry",
						RetryLabel:         locale.T("swmKanbanRetryDiff"),
						MaxExpandedDefault: changeReviewDefaultMaxExpand,
						ShowReadToggle:     true,
						ScopeKey:           taskID + ":" + threadID,
						Invalidate:         s.invalidate,
					})
				case "session":
					if task.ThreadID != "" {
						curTask := *task
						execLabel := locale.T("swmKanbanExecutionThread")
						Button(c.Key("kanban-detail-execution-thread"), ButtonOpts{Text: execLabel, Label: execLabel, OnClick: func() { openExecutionThread(curTask) }})
					}
					if task.ReviewThreadID != "" {
						reviewLabel := locale.T("swmKanbanReviewThread")
						Button(c.Key("kanban-detail-review-thread"), ButtonOpts{Text: reviewLabel, Label: reviewLabel, OnClick: func() { s.revealThread(task.ReviewThreadID) }})
					}
					if loading {
						LoadingIndicator(c, nil, locale.T("swmKanbanLoadingLogs"), IconSM)
					} else if detailErr != "" {
						ui.Text(c, locale.T("swmKanbanLogLoadErr", "err", detailErr)).TextColor(ThemeDanger(c))
						Button(c.Key("kanban-detail-log-retry"), ButtonOpts{Text: locale.T("commonRetry"), Label: locale.T("swmKanbanRetryLogA11y"), OnClick: func() { s.loadTaskDetail(*task, false) }})
					} else {
						for i, msg := range messages {
							ui.Text(c.Key(fmt.Sprintf("kanban-detail-msg-%d", i)), msg.Text).TextColor(ThemePrimaryText(c))
						}
					}
				default:
					if ks.detailEditField == "notes" && ks.detailEditTaskID == task.ID {
						in := ui.TextArea(c.Key("kanban-detail-notes-edit"), &ks.detailEditNotes).Label(locale.T("swmKanbanTaskNotes")).Lines(3, 8).FillWidth().AutoFocus()
						in.OnTextKey(func(k ui.TextKey) bool {
							if k.Key == ui.KeyEscape {
								ks.detailEditField = ""
								s.invalidate()
								return true
							}
							if k.Key == ui.KeyEnter && k.Mods == ui.Cmd {
								s.commitKanbanDetailEdit(*task, "notes")
								return true
							}
							return false
						})
						focused := in.Focused()
						if focused {
							ks.detailEditHadFocus = true
						} else if ks.detailEditHadFocus {
							ks.detailEditHadFocus = false
							s.commitKanbanDetailEdit(*task, "notes")
						}
					} else if strings.TrimSpace(task.Notes) != "" {
						notes := ui.Text(c.Key("kanban-detail-notes"), task.Notes).Focusable()
						if notes.Clicked() && s.kanbanEditAvailable() {
							ks.detailEditField, ks.detailEditTaskID = "notes", task.ID
							ks.detailEditNotes, ks.detailEditOrigNotes = task.Notes, task.Notes
							ks.detailEditHadFocus = false
						}
					}
					for _, section := range []struct{ title, text string }{
						{locale.T("swmKanbanTabResult"), task.ResultSummary},
						{locale.T("swmKanbanSecAcceptance"), task.AcceptanceCriteria},
						{locale.T("swmKanbanSecReviewFeedback"), task.ReviewFeedback},
						{locale.T("swmKanbanSecReviewSummary"), task.ReviewSummary},
						{locale.T("swmKanbanSecFailureReason"), task.LastFailureReason},
						{locale.T("swmKanbanSecWaitKind"), task.WaitKind},
						{locale.T("swmKanbanSecWakeAt"), task.WakeAt},
					} {
						if section.text != "" {
							ui.Text(c, locale.T("swmFieldKVColon", "name", section.title, "value", section.text)).TextColor(ThemePrimaryText(c))
						}
					}
					for _, id := range task.DependsOn {
						found := false
						for _, dep := range tasks {
							if dep.ID == id {
								dep := dep
								found = true
								Button(c.Key("kanban-detail-dep-"+id), ButtonOpts{Text: dep.Title, Label: dep.Title, Variant: ButtonGhost, OnClick: func() { s.openTaskDetail(dep) }})
								break
							}
						}
						if !found {
							ui.Text(c, locale.T("swmKanbanMissingDep", "id", id)).TextColor(ThemeDanger(c))
						}
					}
				}
			})
		})
		ui.Column(c.Key("kanban-task-detail-footer")).FillWidth().Padding(Space4, Space5).Gap(Space3).Children(func() {
			if task.CanReview || task.Column == "review" {
				busy := kanbanTaskBusy(ks, task.ID) || (conflict && boardErr != "")
				renderChangeReviewApprovalBar(c, "kanban-task-detail", changeReviewApprovalBarOpts{
					ShowFeedback:        true,
					FeedbackKey:         "kanban-task-detail-feedback-input",
					FeedbackLabel:       "kanban-task-detail-feedback",
					FeedbackPlaceholder: locale.T("swmKanbanSecReviewFeedback"),
					Feedback:            &ks.detailFeedback,
					Secondary: &changeReviewApprovalAction{
						Key:      "kanban-task-detail-reject",
						Text:     locale.T("swmKanbanRequestChanges"),
						Label:    "kanban-task-detail-reject",
						Variant:  ButtonSecondary,
						Disabled: busy || !task.CanReview,
						OnClick:  func() { s.reviewTask(task.ID, "reject", ks.detailFeedback, task.Revision) },
					},
					Primary: &changeReviewApprovalAction{
						Key:      "kanban-task-detail-accept",
						Text:     locale.T("swmKanbanAccept"),
						Label:    "kanban-task-detail-accept",
						Variant:  ButtonPrimary,
						Disabled: busy || !task.CanApprove,
						OnClick:  func() { s.reviewTask(task.ID, "accept", ks.detailFeedback, task.Revision) },
					},
				})
			} else if kanbanActions(*task, false).primary == locale.T("swmKanbanActionStart") {
				Button(c.Key("kanban-task-detail-start"), ButtonOpts{Text: locale.T("swmKanbanActionStart"), Label: "kanban-task-detail-start", Variant: ButtonPrimary, Loading: kanbanTaskBusy(ks, task.ID), Disabled: kanbanTaskBusy(ks, task.ID) || task.Blocked, OnClick: func() { s.performKanbanTarget(*task, "in_progress") }})
			}
		})
	})
}

func renderCancelTaskConfirmDialog(c *ui.Context, key string, open, busy bool, onConfirm, onCancel func()) {
	cancelTaskLabel := locale.T("swmKanbanCancelTask")
	RenderConfirmDialog(c, ConfirmDialog{
		Key:             key,
		Open:            open,
		Tone:            ConfirmDanger,
		Title:           cancelTaskLabel,
		Body:            locale.T("swmKanbanCancelConfirmBody"),
		ConfirmLabel:    cancelTaskLabel,
		ConfirmA11y:     key + "-confirm",
		CancelLabel:     locale.T("commonCancel"),
		CancelA11y:      key + "-cancel",
		ConfirmDisabled: busy,
		OnConfirm:       onConfirm,
		OnCancel:        onCancel,
	})
}
