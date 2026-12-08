package mcodeui

import (
	"fmt"
	"reflect"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"pgregory.net/rapid"
)

func genNilableStrSlice(rt *rapid.T, label string) []string {
	if !rapid.Bool().Draw(rt, label+"_nonNil") {
		return nil
	}
	return rapid.SliceOfN(rapid.StringN(0, 6, -1), 0, 3).Draw(rt, label+"_vals")
}

func genPropMessage(rt *rapid.T, idx int) Message {
	var media []MessageMedia
	if rapid.Bool().Draw(rt, fmt.Sprintf("m%d_hasMedia", idx)) {
		n := rapid.IntRange(0, 2).Draw(rt, fmt.Sprintf("m%d_mediaN", idx))
		media = make([]MessageMedia, n)
		for i := range media {
			media[i] = MessageMedia{
				ID:       rapid.StringN(1, 5, -1).Draw(rt, "mid"),
				Name:     rapid.StringN(0, 5, -1).Draw(rt, "mname"),
				MimeType: "image/png",
			}
		}
	}
	return Message{
		ID:              rapid.StringN(1, 6, -1).Draw(rt, fmt.Sprintf("m%d_id", idx)),
		Role:            rapid.SampledFrom([]string{"user", "assistant", "tool", "system"}).Draw(rt, fmt.Sprintf("m%d_role", idx)),
		Kind:            rapid.SampledFrom([]string{"", "text", "reasoning", "tool"}).Draw(rt, fmt.Sprintf("m%d_kind", idx)),
		Text:            rapid.StringN(0, 20, -1).Draw(rt, fmt.Sprintf("m%d_text", idx)),
		IsFinal:         rapid.Bool().Draw(rt, fmt.Sprintf("m%d_final", idx)),
		TurnIndex:       rapid.IntRange(0, 5).Draw(rt, fmt.Sprintf("m%d_turn", idx)),
		TurnID:          rapid.StringN(0, 5, -1).Draw(rt, fmt.Sprintf("m%d_tid", idx)),
		TurnStatus:      rapid.SampledFrom([]string{"", "running", "completed"}).Draw(rt, fmt.Sprintf("m%d_ts", idx)),
		Media:           media,
		ToolName:        rapid.SampledFrom([]string{"", "bash", "read_file"}).Draw(rt, fmt.Sprintf("m%d_tn", idx)),
		ToolInput:       rapid.StringN(0, 10, -1).Draw(rt, fmt.Sprintf("m%d_ti", idx)),
		ToolStatus:      rapid.SampledFrom([]string{"", "running", "completed"}).Draw(rt, fmt.Sprintf("m%d_tstat", idx)),
		ToolCompletedAt: rapid.StringN(0, 8, -1).Draw(rt, fmt.Sprintf("m%d_tca", idx)),
		ErrKind:         rapid.StringN(0, 4, -1).Draw(rt, fmt.Sprintf("m%d_ek", idx)),
	}
}

func genPropTimelineItem(rt *rapid.T, depth int) timelineItem {
	var tools []Message
	if rapid.Bool().Draw(rt, "hasTools") {
		n := rapid.IntRange(0, 2).Draw(rt, "toolsN")
		tools = make([]Message, n)
		for i := range tools {
			tools[i] = genPropMessage(rt, i)
		}
	}
	var workItems []timelineItem
	if depth == 0 && rapid.Bool().Draw(rt, "hasWork") {
		workItems = []timelineItem{genPropTimelineItem(rt, 1)}
	}
	var aqItems []answeredQuestionItem
	if rapid.Bool().Draw(rt, "hasAQ") {
		aqItems = []answeredQuestionItem{{
			Prompt:  rapid.StringN(0, 6, -1).Draw(rt, "aqP"),
			Answers: genNilableStrSlice(rt, "aqAns"),
		}}
	}
	return timelineItem{
		kind: timelineItemKind(rapid.IntRange(0, int(timelineItemLoadError)).Draw(rt, "kind")),
		stewardTask: KanbanTask{
			ID:              rapid.StringN(0, 6, -1).Draw(rt, "ktID"),
			AmendMessageIDs: genNilableStrSlice(rt, "ktAmend"),
			DependsOn:       genNilableStrSlice(rt, "ktDep"),
			AttentionFlags:  genNilableStrSlice(rt, "ktAttn"),
			CanApprove:      rapid.Bool().Draw(rt, "ktCan"),
			Revision:        rapid.IntRange(0, 10).Draw(rt, "ktRev"),
		},
		msg:        genPropMessage(rt, 99),
		tools:      tools,
		id:         rapid.StringN(0, 6, -1).Draw(rt, "itemID"),
		turnIndex:  rapid.IntRange(0, 5).Draw(rt, "turnIdx"),
		finishedAt: time.Unix(rapid.Int64Range(0, 1000).Draw(rt, "fin"), 0).UTC(),
		resolvedPlan: resolvedPlan{
			ID:       rapid.StringN(0, 5, -1).Draw(rt, "rpID"),
			Approved: rapid.Bool().Draw(rt, "rpApp"),
		},
		answeredQuestion: answeredQuestion{
			ID:    rapid.StringN(0, 5, -1).Draw(rt, "aqID"),
			Items: aqItems,
		},
		workItems:    workItems,
		workTaskSpan: taskTimingSpan{ok: rapid.Bool().Draw(rt, "tsOk")},
		capsuleSpan:  swarmCapsuleTurnSpan{Latest: rapid.Bool().Draw(rt, "capLatest")},
		msgIndex:     rapid.IntRange(0, 10).Draw(rt, "msgIdx"),
	}
}

// TestTimelineRowDataEqualMatchesReflectProp 验证手写零反射 timelineRowDataEqual 与 reflect.DeepEqual 完全等价。
func TestTimelineRowDataEqualMatchesReflectProp(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		mkRow := func() timelineRowData {
			var reqs []RequestSpeed
			if rapid.Bool().Draw(rt, "hasReqs") {
				n := rapid.IntRange(0, 2).Draw(rt, "reqsN")
				reqs = make([]RequestSpeed, n)
				for i := range reqs {
					reqs[i] = RequestSpeed{
						OutputTokens: rapid.Int64Range(0, 500).Draw(rt, "ro"),
						DurationMs:   rapid.Int64Range(0, 500).Draw(rt, "rd"),
					}
				}
			}
			return timelineRowData{
				item:            genPropTimelineItem(rt, 0),
				liveID:          rapid.StringN(0, 6, -1).Draw(rt, "liveID"),
				lastLiveID:      rapid.StringN(0, 6, -1).Draw(rt, "lastLiveID"),
				isLastAssistant: rapid.Bool().Draw(rt, "isLast"),
				hasUsage:        rapid.Bool().Draw(rt, "hasUsage"),
				turnUsage: TokenUsage{
					Input:         rapid.Int64Range(0, 1000).Draw(rt, "in"),
					Output:        rapid.Int64Range(0, 1000).Draw(rt, "out"),
					Requests:      reqs,
					ContextWindow: rapid.Int64Range(0, 10000).Draw(rt, "cw"),
				},
				topGap: float32(rapid.IntRange(0, 20).Draw(rt, "gap")),
			}
		}
		a := mkRow()
		b := a
		if !rapid.Bool().Draw(rt, "copySame") {
			b = mkRow()
		}
		got := timelineRowDataEqual(a, b)
		want := reflect.DeepEqual(a, b)
		if got != want {
			t.Fatalf("timelineRowDataEqual = %v, want %v (reflect.DeepEqual)", got, want)
		}
	})
}

// TestTailStreamFastpathMatchesFullRebuildProp 验证主时间线 O(1) 尾部快路径在随机混合消息更新序列下与全量构建逐项等价。
func TestTailStreamFastpathMatchesFullRebuildProp(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		fake := NewFakeClient()
		const tid = "prop-thread-1"
		s := newChatState(fake)
		defer s.close()

		now := time.Now().UTC()
		th := Thread{ID: tid, ProjectID: "p1", Title: "Prop", Provider: "claude", IsRunning: true, UpdatedAt: now}
		s.mu.Lock()
		s.selectedThreadID = tid
		s.threads = []Thread{th}
		s.mu.Unlock()

		nSteps := rapid.IntRange(4, 24).Draw(rt, "nSteps")
		var msgs []Message
		nextID := 1
		turnIdx := 0

		for step := 0; step < nSteps; step++ {
			action := rapid.SampledFrom([]string{"append_asst", "delta_tail", "delta_tail", "append_tool", "append_user", "toggle_expand"}).Draw(rt, fmt.Sprintf("act%d", step))
			switch action {
			case "append_user":
				turnIdx++
				m := Message{ID: fmt.Sprintf("m-%d", nextID), Role: "user", Kind: "text", Text: fmt.Sprintf("user %d", nextID), TurnIndex: turnIdx}
				nextID++
				msgs = append(msgs, m)
				s.onWatchUpdate(ThreadUpdate{ThreadID: tid, Thread: th, Messages: []Message{m}})
			case "append_tool":
				if turnIdx == 0 {
					turnIdx = 1
				}
				m := Message{ID: fmt.Sprintf("m-%d", nextID), Role: "tool", Kind: "tool", ToolName: "bash", ToolStatus: "completed", Text: "bash {}", TurnIndex: turnIdx}
				nextID++
				msgs = append(msgs, m)
				s.onWatchUpdate(ThreadUpdate{ThreadID: tid, Thread: th, Messages: []Message{m}})
			case "append_asst":
				if turnIdx == 0 {
					turnIdx = 1
				}
				m := Message{ID: fmt.Sprintf("m-%d", nextID), Role: "assistant", Kind: "text", Text: "start", TurnIndex: turnIdx}
				nextID++
				msgs = append(msgs, m)
				s.onWatchUpdate(ThreadUpdate{ThreadID: tid, Thread: th, Messages: []Message{m}})
			case "delta_tail":
				if len(msgs) == 0 {
					continue
				}
				tail := msgs[len(msgs)-1]
				tail.Text += fmt.Sprintf(" delta-%d", step)
				msgs[len(msgs)-1] = tail
				s.onWatchUpdate(ThreadUpdate{ThreadID: tid, Thread: th, Messages: []Message{tail}})
			case "toggle_expand":
				s.mu.Lock()
				if len(s.timelineCacheItems) > 0 {
					gid := s.timelineCacheItems[0].id
					if s.expandedTool == nil {
						s.expandedTool = make(map[string]bool)
					}
					s.expandedTool[gid] = !s.expandedTool[gid]
					s.expandedRev++
				}
				s.mu.Unlock()
			}

			gotSnap := buildChatRenderSnap(s)

			// 构造无缓存的独立参照态并做全量重建比对
			ref := newChatState(fake)
			ref.mu.Lock()
			ref.selectedThreadID = tid
			ref.threads = []Thread{th}
			ref.messages = append([]Message(nil), msgs...)
			ref.messagesRev = gotSnap.rev
			s.mu.Lock()
			if len(s.expandedTool) > 0 {
				ref.expandedTool = cloneBoolMap(s.expandedTool)
			}
			ref.expandedRev = s.expandedRev
			s.mu.Unlock()
			ref.mu.Unlock()
			wantSnap := buildChatRenderSnap(ref)
			ref.close()

			if !slicesEqualTimelineItems(gotSnap.timelineItems, wantSnap.timelineItems) {
				rt.Fatalf("step %d (%s): tail fastpath timelineItems mismatch vs full rebuild:\ngot=%d items, want=%d items", step, action, len(gotSnap.timelineItems), len(wantSnap.timelineItems))
			}
			if !reflect.DeepEqual(gotSnap.rowIDs, wantSnap.rowIDs) {
				rt.Fatalf("step %d (%s): rowIDs mismatch: got=%v want=%v", step, action, gotSnap.rowIDs, wantSnap.rowIDs)
			}
		}
	})
}

func slicesEqualTimelineItems(a, b []timelineItem) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !timelineItemEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

// eagerSyncDraftTags 是优化前的原版全量 syncDraftTags 逻辑，用于验证惰性 draftHasTags 路径完全等价。
func eagerSyncDraftTags(rt richtext.Text, draft string) richtext.Text {
	old, next := []rune(rt.String()), []rune(draft)
	start := 0
	for start < len(old) && start < len(next) && old[start] == next[start] {
		start++
	}
	if start == len(old) && start == len(next) {
		return rt
	}
	a, b := len(old), len(next)
	for a > start && b > start && old[a-1] == next[b-1] {
		a--
		b--
	}
	for at, run := range rt.Runs(0, rt.Len()) {
		end := at + utf8.RuneCountInString(run.Text)
		if run.Attributes.Tag != "" && start < end && a > at {
			rt = rt.Format(at, end, func(attrs *richtext.Attributes) { attrs.Tag = "" })
		}
	}
	return rt.Replace(start, a, richtext.NewText(string(next[start:b])))
}

// TestLazyDraftTagsMatchesEagerSyncProp 验证优化后基于 draftHasTags 的惰性同步与原急切同步的 mentionRanges 与草稿文本完全等价。
func TestLazyDraftTagsMatchesEagerSyncProp(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		s := newChatState(NewFakeClient())
		defer s.close()
		eagerRT := richtext.NewText("")
		eagerDraft := ""
		tagColor := style.RGB(0, 100, 200)

		steps := rapid.IntRange(3, 20).Draw(rt, "steps")
		for i := 0; i < steps; i++ {
			op := rapid.SampledFrom([]string{"type_append", "type_replace", "insert_tag", "del_tag"}).Draw(rt, fmt.Sprintf("op%d", i))
			switch op {
			case "type_append":
				chunk := rapid.StringMatching(`[a-zA-Z0-9 中文]{1,6}`).Draw(rt, "chunk")
				s.mu.Lock()
				s.draft += chunk
				s.mu.Unlock()
				s.syncDraftTags()
				eagerDraft += chunk
				eagerRT = eagerSyncDraftTags(eagerRT, eagerDraft)
			case "type_replace":
				if len(s.draft) == 0 {
					continue
				}
				runes := []rune(s.draft)
				pos := rapid.IntRange(0, len(runes)).Draw(rt, "pos")
				chunk := rapid.StringMatching(`[xy]{1,3}`).Draw(rt, "ins")
				next := string(runes[:pos]) + chunk + string(runes[pos:])
				s.mu.Lock()
				s.draft = next
				s.mu.Unlock()
				s.syncDraftTags()
				eagerDraft = next
				eagerRT = eagerSyncDraftTags(eagerRT, eagerDraft)
			case "insert_tag":
				tagName := fmt.Sprintf("file_%d.go", i)
				ins := "@src/" + tagName
				s.mu.Lock()
				s.completionKind = completionMention
				s.completionStart = len(s.draft)
				s.completionCaret = utf8.RuneCountInString(s.draft)
				s.draft = s.confirmCompletion(completionItem{Label: tagName, Insert: ins, Tag: "src/" + tagName})
				s.mu.Unlock()

				eagerRT = eagerSyncDraftTags(eagerRT, eagerDraft)
				totalRunes := eagerRT.Len()
				insert := richtext.NewText(ins).Format(0, utf8.RuneCountInString(ins), func(a *richtext.Attributes) {
					a.Tag = "src/" + tagName
				}).Append(" ", richtext.Attributes{})
				eagerRT = eagerRT.Replace(totalRunes, totalRunes, insert)
				eagerDraft = eagerRT.String()
			case "del_tag":
				caret := utf8.RuneCountInString(s.draft)
				if caret == 0 {
					continue
				}
				pos := rapid.IntRange(0, caret).Draw(rt, "delCaret")
				fwd := rapid.Bool().Draw(rt, "fwd")
				gotD, gotC, gotOK := s.deleteTagRunAt(pos, fwd)

				eagerRT = eagerSyncDraftTags(eagerRT, eagerDraft)
				wantOK := false
				wantC := 0
				for start, run := range eagerRT.Runs(0, eagerRT.Len()) {
					if run.Attributes.Tag == "" {
						continue
					}
					end := start + utf8.RuneCountInString(run.Text)
					hit := start < pos && pos <= end
					if fwd {
						hit = start <= pos && pos < end
					}
					if hit {
						eagerRT = eagerRT.Replace(start, end, richtext.NewText(""))
						eagerDraft = eagerRT.String()
						wantOK = true
						wantC = start
						break
					}
				}
				if gotOK != wantOK || (gotOK && (gotD != eagerDraft || gotC != wantC)) {
					rt.Fatalf("deleteTagRunAt mismatch: got=(%q,%d,%v) want=(%q,%d,%v)", gotD, gotC, gotOK, eagerDraft, wantC, wantOK)
				}
			}

			if s.draft != eagerDraft {
				rt.Fatalf("step %d (%s): draft=%q want=%q", i, op, s.draft, eagerDraft)
			}
			gotRanges := s.mentionRanges(tagColor)
			var wantRanges []ui.TextRange
			for start, run := range eagerRT.Runs(0, eagerRT.Len()) {
				if run.Attributes.Tag != "" {
					wantRanges = append(wantRanges, ui.TextRange{Start: start, End: start + utf8.RuneCountInString(run.Text), Color: tagColor, Weight: 600})
				}
			}
			if !reflect.DeepEqual(gotRanges, wantRanges) {
				rt.Fatalf("step %d (%s): mentionRanges=%+v want=%+v", i, op, gotRanges, wantRanges)
			}
		}
	})
}

// TestRebuildTimelineIncrementalSameLengthTextProp 验证等长文本修改（无论尾部还是非尾部）不会被增量时间线重建漏掉。
func TestRebuildTimelineIncrementalSameLengthTextProp(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		s := newChatState(NewFakeClient())
		defer s.close()
		const tid = "same-len-prop"
		n := rapid.IntRange(2, 6).Draw(rt, "n")
		msgs := make([]Message, n)
		for i := 0; i < n; i++ {
			role := "assistant"
			if i == 0 {
				role = "user"
			}
			txt := rapid.StringN(4, 12, 64).Draw(rt, fmt.Sprintf("init%d", i))
			msgs[i] = Message{
				ID:        fmt.Sprintf("m%d", i),
				Role:      role,
				Kind:      "text",
				TurnIndex: 1,
				Text:      txt,
			}
		}
		s.mu.Lock()
		s.selectedThreadID = tid
		s.messages = append([]Message(nil), msgs...)
		s.messagesRev = 1
		s.mu.Unlock()

		items, fps := s.rebuildTimelineIncremental(tid, msgs, nil)
		s.mu.Lock()
		s.timelineCacheItems = items
		s.timelineSnapshotMsgs = fps
		s.timelineSnapshotThreadID = tid
		s.timelineSnapshotGroupsOpen = true
		s.timelineSnapshotRunningTurn = -1
		s.mu.Unlock()

		targetIdx := rapid.IntRange(0, n-1).Draw(rt, "targetIdx")
		orig := []byte(msgs[targetIdx].Text)
		if len(orig) == 0 {
			return
		}
		pos := rapid.IntRange(0, len(orig)-1).Draw(rt, "pos")
		if orig[pos] == 'A' {
			orig[pos] = 'B'
		} else {
			orig[pos] = 'A'
		}
		updated := append([]Message(nil), msgs...)
		updated[targetIdx].Text = string(orig)

		gotItems, _ := s.rebuildTimelineIncremental(tid, updated, nil)
		wantItems := applyTurnWorkFold(s, tid, buildTimelineItemsFiltered(collapseTodoMessages(updated), nil, "", true))
		if !slicesEqualTimelineItems(gotItems, wantItems) {
			rt.Fatalf("same-length edit at idx=%d silently dropped or drifted", targetIdx)
		}
	})
}
