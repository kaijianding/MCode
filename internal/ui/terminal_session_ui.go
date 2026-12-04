package mcodeui

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"
	"mcode/internal/locale"
)

const emptyTerminalPreviewLimit = 3

// terminalSessionAgentName 返回终端会话所属代理的显示名称。
func terminalSessionAgentName(agent string) string {
	switch strings.ToLower(strings.TrimSpace(agent)) {
	case "claude", "anthropic":
		return "Claude Code"
	case "codex", "openai":
		return "Codex"
	default:
		if name := providerDisplayName(agent); name != "" {
			return name
		}
		return agent
	}
}

// terminalPreviewAgent 把会话 Provider 归一化为 nativesess 支持的代理名；不支持时返回空串。
func terminalPreviewAgent(provider string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "claude", "anthropic":
		return "claude"
	case "codex", "openai":
		return "codex"
	default:
		return ""
	}
}

// threadProjectIDLocked 查找会话所属项目 ID；调用方需持有 s.mu。
func (s *chatState) threadProjectIDLocked(threadID string, th Thread) string {
	if th.ProjectID != "" {
		return th.ProjectID
	}
	for pid, list := range s.threadsByProj {
		for i := range list {
			if list[i].ID == threadID {
				return pid
			}
		}
	}
	return ""
}

// terminalOriginPreviewTurns 返回已缓存的原会话近期消息；缓存未命中时在后台异步加载并触发重绘。
func (s *chatState) terminalOriginPreviewTurns(threadID, projectID, agent, sessionID string) []TerminalTurn {
	if s == nil || threadID == "" || projectID == "" || agent == "" || sessionID == "" {
		return nil
	}
	tc, ok := s.client.(terminalSessionClient)
	if !ok {
		return nil
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	if turns, cached := s.terminalOriginPreview[threadID]; cached {
		var out []TerminalTurn
		if len(turns) > 0 {
			out = make([]TerminalTurn, len(turns))
			copy(out, turns)
		}
		s.mu.Unlock()
		return out
	}
	if s.terminalOriginPreviewLoading[threadID] {
		s.mu.Unlock()
		return nil
	}
	if s.terminalOriginPreviewLoading == nil {
		s.terminalOriginPreviewLoading = make(map[string]bool)
	}
	s.terminalOriginPreviewLoading[threadID] = true
	s.mu.Unlock()

	go func() {
		turns, err := tc.TerminalSessionPreview(context.Background(), projectID, agent, sessionID)
		s.mu.Lock()
		delete(s.terminalOriginPreviewLoading, threadID)
		if s.closed {
			s.mu.Unlock()
			return
		}
		if s.terminalOriginPreview == nil {
			s.terminalOriginPreview = make(map[string][]TerminalTurn)
		}
		var cloned []TerminalTurn
		if err == nil && len(turns) > 0 {
			cloned = make([]TerminalTurn, len(turns))
			copy(cloned, turns)
		}
		// 失败或空结果也写入缓存，避免后续帧反复起 goroutine。
		s.terminalOriginPreview[threadID] = cloned
		s.mu.Unlock()
		if len(cloned) > 0 {
			s.invalidate()
		}
	}()
	return nil
}

// terminalSessionProjectLocked 判断会话是否处于通用新会话空态并可展示项目终端会话；调用方需持有 s.mu。
func (s *chatState) terminalSessionProjectLocked(threadID string) string {
	if s == nil || s.embeddedBee || threadID == "" {
		return ""
	}
	th, ok := s.threadSnapshotLocked(threadID)
	if !ok || th.ProjectID == "" || th.IsHelper || th.ForkedFromThreadID != "" || strings.TrimSpace(th.SessionID) != "" {
		return ""
	}
	return th.ProjectID
}

// refreshTerminalSessions 在后台刷新指定项目的终端会话列表并写入缓存。
func (s *chatState) refreshTerminalSessions(projectID string) {
	if s == nil || projectID == "" {
		return
	}
	tc, ok := s.client.(terminalSessionClient)
	if !ok {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	if s.terminalSessionsSeq == nil {
		s.terminalSessionsSeq = make(map[string]uint64)
	}
	s.terminalSessionsSeq[projectID]++
	reqSeq := s.terminalSessionsSeq[projectID]
	s.mu.Unlock()

	go func() {
		list, err := tc.TerminalSessions(context.Background(), projectID)
		s.mu.Lock()
		if s.closed || s.terminalSessionsSeq[projectID] != reqSeq {
			s.mu.Unlock()
			return
		}
		if err == nil {
			if s.terminalSessions == nil {
				s.terminalSessions = make(map[string][]TerminalSession)
			}
			cloned := make([]TerminalSession, len(list))
			copy(cloned, list)
			s.terminalSessions[projectID] = cloned
		}
		s.mu.Unlock()
		if err == nil {
			s.invalidate()
		}
	}()
}

// cachedTerminalSessions 返回项目缓存的终端会话副本，只在内存读取、不触发 IO。
func (s *chatState) cachedTerminalSessions(projectID string) []TerminalSession {
	if s == nil || projectID == "" {
		return nil
	}
	s.mu.Lock()
	list := s.terminalSessions[projectID]
	if len(list) == 0 {
		s.mu.Unlock()
		return nil
	}
	out := make([]TerminalSession, len(list))
	copy(out, list)
	s.mu.Unlock()
	return out
}

func (s *chatState) openTerminalSessionsModal(projectID string) {
	if s == nil || projectID == "" {
		return
	}
	s.mu.Lock()
	s.terminalSessionsAllOpen = true
	s.terminalSessionsProject = projectID
	s.mu.Unlock()
	s.invalidate()
}

func (s *chatState) closeTerminalSessionsModal() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.terminalSessionsAllOpen = false
	s.terminalSessionsProject = ""
	s.mu.Unlock()
	s.invalidate()
}

// resumeTerminalSession 在后台接续选中的终端会话，成功后刷新列表并按新建会话的方式切入该会话。
func (s *chatState) resumeTerminalSession(projectID string, session TerminalSession) {
	if s == nil || projectID == "" || session.ID == "" {
		return
	}
	tc, ok := s.client.(terminalSessionClient)
	if !ok {
		return
	}
	inflightKey := projectID + "\x00" + session.ID
	s.mu.Lock()
	if s.closed || s.terminalResumeInflight[inflightKey] {
		s.mu.Unlock()
		return
	}
	if s.terminalResumeInflight == nil {
		s.terminalResumeInflight = make(map[string]bool)
	}
	s.terminalResumeInflight[inflightKey] = true
	seq := s.watchSeq
	s.mu.Unlock()
	s.invalidate()

	go func() {
		defer func() {
			s.mu.Lock()
			delete(s.terminalResumeInflight, inflightKey)
			s.mu.Unlock()
			s.invalidate()
		}()

		ctx := context.Background()
		threadID, err := tc.ResumeTerminalSession(ctx, projectID, session)
		if err != nil {
			s.setToast(locale.T("cmpErrResumeTerminalSession", "err", err.Error()))
			return
		}

		s.mu.Lock()
		if session.Active && threadID != "" {
			if s.resumedTerminalBranches == nil {
				s.resumedTerminalBranches = make(map[string]bool)
			}
			s.resumedTerminalBranches[threadID] = true
		}
		if list := s.terminalSessions[projectID]; len(list) > 0 {
			filtered := make([]TerminalSession, 0, len(list))
			for _, item := range list {
				if item.ID != session.ID {
					filtered = append(filtered, item)
				}
			}
			s.terminalSessions[projectID] = filtered
		}
		if s.terminalSessionsAllOpen && s.terminalSessionsProject == projectID {
			s.terminalSessionsAllOpen = false
			s.terminalSessionsProject = ""
		}
		s.mu.Unlock()

		if err := s.refreshProjectThreads(ctx, projectID); err != nil {
			s.setToast(locale.T("cmpErrFetchChats", "err", err.Error()))
		}
		s.refreshTerminalSessions(projectID)
		if threadID != "" {
			s.selectThreadState(threadID, true, &seq)
		}
	}()
}

// renderTerminalSessionsEntry 在新会话空白页输入框下方渲染最近几条终端会话与「全部」入口；列表为空时不渲染任何内容。
func renderTerminalSessionsEntry(c *ui.Context, s *chatState, selectedID string, isRunning, hasForwardedContext bool) {
	if s == nil || s.embeddedBee || isRunning || hasForwardedContext || selectedID == "" || stewardSelected(s, selectedID) {
		return
	}
	s.mu.Lock()
	hasMessages := len(s.messages) > 0
	projectID := s.terminalSessionProjectLocked(selectedID)
	s.mu.Unlock()
	if hasMessages || projectID == "" {
		return
	}
	sessions := s.cachedTerminalSessions(projectID)
	if len(sessions) == 0 {
		return
	}

	shown := sessions
	if len(shown) > emptyTerminalPreviewLimit {
		shown = shown[:emptyTerminalPreviewLimit]
	}

	wrap := ui.Row(c.Key("terminal-sessions-entry-wrap")).
		FillWidth().
		Justify(ui.Center).
		Padding(0, Space6, 0, Space6).
		Transition(motionTransition(c, ui.ElementTransition{
			Duration: composerHeroExitDuration,
			Colors:   true,
			Exit:     &ui.Motion{Opacity: 0},
		}))
	wrap.Children(func() {
		ui.Column(c.Key("terminal-sessions-entry")).
			Grow(1).
			MaxWidth(composerDockMaxWidth).
			Margin(Space4, 0, 0, 0).
			Gap(Space1).
			Children(func() {
				ui.Row(c.Key("terminal-sessions-header")).
					FillWidth().
					AlignItems(ui.Center).
					Justify(ui.SpaceBetween).
					Padding(0, Space2).
					Children(func() {
						ui.Row(c.Key("terminal-sessions-title-row")).
							AlignItems(ui.Center).
							Gap(Space2).
							Children(func() {
								ui.Icon(c, IconTerminal()).
									Size(IconSM, IconSM).
									TextColor(ThemeSecondaryText(c))
								ui.Text(c, locale.T("cmpTerminalSessionsTitle")).
									FontSize(uiFont(TypeFootnote)).
									FontWeight(weightFor(c, 500)).
									TextColor(ThemeSecondaryText(c)).
									SingleLine()
							})

						allLabel := locale.T("cmpTerminalSessionsAll")
						allBtn := ui.ButtonBase(c.Key("terminal-sessions-all-btn")).
							Label(allLabel).
							Padding(Space0, Space2).
							Radius(RadiusXS).
							OnClick(func() {
								s.openTerminalSessionsModal(projectID)
							})
						scale := motionPressScale(c, allBtn, "button-press-scale", allBtn.Pressed())
						allBtn.Scale(scale, scale)
						if allBtn.Hovered() {
							allBtn.Background(ThemeHover(c))
						}
						focusRing(c, allBtn)
						allBtn.Children(func() {
							textColor := ThemeSecondaryText(c)
							if allBtn.Hovered() {
								textColor = ThemePrimaryText(c)
							}
							ui.Text(c, locale.T("cmpTerminalSessionsAllCount", "count", len(sessions))).
								FontSize(uiFont(TypeCaption)).
								TextColor(textColor).
								SingleLine()
						})
					})

				ui.Column(c.Key("terminal-sessions-list")).
					FillWidth().
					Gap(Space0).
					Children(func() {
						for _, sess := range shown {
							renderTerminalSessionRow(c, s, projectID, sess, "entry", true)
						}
					})
			})
	})
}

func renderTerminalSessionRow(c *ui.Context, s *chatState, projectID string, sess TerminalSession, scope string, compact bool) {
	rowKey := "terminal-session-row-" + scope + "-" + sess.ID
	title := strings.TrimSpace(sess.Title)
	if title == "" {
		title = sess.ID
	}

	inflightKey := projectID + "\x00" + sess.ID
	s.mu.Lock()
	disabled := s.terminalResumeInflight[inflightKey]
	s.mu.Unlock()

	padY := Space2
	padX := Space3
	if compact {
		padY = Space1
		padX = Space2
	}

	row := ui.ButtonBase(c.Key(rowKey)).
		Label(title).
		Tooltip(title).
		Disabled(disabled).
		FillWidth().
		Radius(RadiusMD).
		Padding(padY, padX).
		Transition(motionListItem(c))
	scale := motionPressScale(c, row, "button-press-scale", !disabled && row.Pressed())
	row.Scale(scale, scale)
	if row.Hovered() && !disabled {
		row.Background(ThemeHover(c))
	}
	if disabled {
		row.Opacity(settingsRowDisabledOpacity)
	}
	focusRing(c, row)
	row.OnClick(func() {
		s.resumeTerminalSession(projectID, sess)
	})

	row.Children(func() {
		ui.Row(c.Key(rowKey + "-content")).
			FillWidth().
			AlignItems(ui.Center).
			Gap(Space3).
			Children(func() {
				ui.Box(c.Key(rowKey+"-icon")).
					Size(IconLG, IconLG).
					Center().
					Shrink(0).
					Children(func() {
						if sess.Active {
							renderRunningGlyph(c, rowKey+"-running", IconSM, ThemeAccent(c))
						} else {
							renderProviderIcon(c, sess.Agent, IconSM)
						}
					})

				ui.Column(c.Key(rowKey + "-main")).
					Grow(1).
					MinWidth(0).
					Gap(Space0).
					Children(func() {
						ui.Text(c, title).
							FontSize(uiFont(TypeBody)).
							TextColor(ThemePrimaryText(c)).
							SingleLine().
							Ellipsis("…")

						ui.Row(c.Key(rowKey + "-meta")).
							AlignItems(ui.Center).
							Gap(Space2).
							Children(func() {
								ui.Text(c, terminalSessionAgentName(sess.Agent)).
									FontSize(uiFont(TypeCaption)).
									TextColor(ThemeSecondaryText(c)).
									SingleLine()
								if sess.Active {
									ui.Row(c.Key(rowKey+"-active-tag")).
										Height(ControlKbd).
										Padding(0, Space2).
										Radius(RadiusPill).
										Background(ThemeAccentSubtle(c)).
										AlignItems(ui.Center).
										Children(func() {
											ui.Text(c, locale.T("cmpTerminalSessionsRunningBranch")).
												FontSize(uiFont(TypeCaption)).
												FontWeight(weightFor(c, 500)).
												TextColor(ThemeAccent(c)).
												SingleLine()
										})
								}
							})
					})

				if !sess.UpdatedAt.IsZero() {
					ui.Text(c, formatRelativeTime(sess.UpdatedAt)).
						FontSize(uiFont(TypeCaption)).
						TextColor(ThemeTertiaryText(c)).
						SingleLine().
						Shrink(0)
				}
			})
	})
}

// renderTerminalSessionsModal 渲染「全部」终端会话列表弹窗（使用 modalDragModal / ui.DialogBase）。
func renderTerminalSessionsModal(c *ui.Context, s *chatState) {
	if s == nil {
		return
	}
	s.mu.Lock()
	open := s.terminalSessionsAllOpen
	projectID := s.terminalSessionsProject
	s.mu.Unlock()
	if !open {
		modalDragReset(modalDragTerminalSessions)
		return
	}

	sessions := s.cachedTerminalSessions(projectID)
	_, winH := c.Size()
	modalDragModal(c, modalDragTerminalSessions, &open, func() {
		ui.Column(c.Key("terminal-sessions-modal-card")).
			Width(settingsSheetNarrowWidth).
			Background(ThemeSurfacePopover(c)).
			Border(Hairline, ThemeBorder(c)).
			Radius(RadiusLG).
			Clip().
			Transition(motionDialog(c)).
			Children(func() {
				modalDragHandle(c, modalDragTerminalSessions, ui.Row(c.Key("terminal-sessions-modal-head")).
					FillWidth().
					AlignItems(ui.Center).
					Justify(ui.SpaceBetween).
					Padding(Space4, Space4, Space3, Space4).
					Children(func() {
						ui.Text(c, locale.T("cmpTerminalSessionsModalTitle")).
							FontSize(uiFont(TypeTitle)).
							FontWeight(weightFor(c, 600)).
							TextColor(ThemePrimaryText(c)).
							SingleLine()

						closeBtn := ui.ButtonBase(c.Key("terminal-sessions-modal-close")).
							Label(locale.T("commonClose")).
							Size(ControlMD, ControlMD).
							Radius(RadiusSM).
							Center().
							OnClick(func() {
								s.closeTerminalSessionsModal()
							})
						if closeBtn.Hovered() {
							closeBtn.Background(ThemeHover(c))
						}
						focusRing(c, closeBtn)
						closeBtn.Children(func() {
							ui.Icon(c, IconX()).
								Size(IconSM, IconSM).
								TextColor(ThemeSecondaryText(c))
						})
					}))

				ui.Box(c.Key("terminal-sessions-modal-divider")).
					Height(Hairline).
					FillWidth().
					Background(ThemeHairline(c))

				ui.Scroll(c.Key("terminal-sessions-modal-scroll")).
					MaxHeight(composerCardMaxHeight(winH)).
					FillWidth().
					Padding(Space3).
					Children(func() {
						ui.Column(c.Key("terminal-sessions-modal-list")).
							FillWidth().
							Gap(Space0).
							Children(func() {
								for _, sess := range sessions {
									renderTerminalSessionRow(c, s, projectID, sess, "modal", false)
								}
							})
					})
			})
	})

	if !open {
		modalDragReset(modalDragTerminalSessions)
		s.closeTerminalSessionsModal()
	}
}
