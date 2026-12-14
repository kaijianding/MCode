package mcodeui

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TestFindMessageMatches 覆盖会话内查找的匹配规则：
// 大小写敏感、空查询、多条命中按时间顺序、忽略工具与思考消息。
func TestFindMessageMatches(t *testing.T) {
	msgs := []Message{
		{ID: "u1", Role: "user", Text: "帮我修一下 Build 脚本"},
		{ID: "r1", Role: "reasoning", Kind: "reasoning", Text: "先看 build 脚本"},
		{ID: "a1", Role: "assistant", Text: "已经改好 build 的入口"},
		{ID: "t1", Role: "tool", Text: "cat build.sh 输出 build 内容"},
		{ID: "s1", Role: "system", Text: "build 系统提示"},
		{ID: "u2", Role: "user", Text: "再检查 build 日志"},
		{ID: "a2", Role: "assistant", Text: "无关内容"},
	}

	cases := []struct {
		name          string
		query         string
		caseSensitive bool
		want          []string
	}{
		{name: "忽略大小写", query: "build", caseSensitive: false, want: []string{"u1", "a1", "u2"}},
		{name: "区分大小写", query: "Build", caseSensitive: true, want: []string{"u1"}},
		{name: "区分大小写时小写不命中", query: "BUILD", caseSensitive: true, want: nil},
		{name: "空查询无命中", query: "", caseSensitive: false, want: nil},
		{name: "纯空白查询无命中", query: "   ", caseSensitive: false, want: nil},
		{name: "无匹配", query: "不存在的内容", caseSensitive: false, want: nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := findMessageMatches(msgs, tc.query, tc.caseSensitive)
			if len(got) != len(tc.want) {
				t.Fatalf("命中数 = %v，期望 %v", got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("第 %d 条命中 = %q，期望 %q（完整结果 %v）", i, got[i], tc.want[i], got)
				}
			}
		})
	}
}

// TestFindMessageMatchesSkipsUnlocatable 覆盖两种不参与定位的消息：
// 工具输出与思考块不参与匹配，没有消息 ID 的消息也无从跳转，一并跳过。
func TestFindMessageMatchesSkipsUnlocatable(t *testing.T) {
	msgs := []Message{
		{ID: "t1", Role: "tool", Text: "grep keyword 结果"},
		{ID: "r1", Role: "assistant", Kind: "reasoning", Text: "思考 keyword"},
		{ID: "", Role: "assistant", Text: "没有 ID 的 keyword"},
		{ID: "a1", Role: "assistant", Text: "正文提到 keyword"},
	}

	got := findMessageMatches(msgs, "keyword", false)
	if len(got) != 1 || got[0] != "a1" {
		t.Fatalf("命中结果 = %v，期望仅 [a1]", got)
	}
}

// TestChatFindMoveCursor 覆盖命中游标的循环移动：首尾相接，无命中时不动。
func TestChatFindMoveCursor(t *testing.T) {
	f := &chatFindState{matches: []string{"a", "b", "c"}}

	if !f.moveCursor(1) || f.cursor != 1 {
		t.Fatalf("向后移动一格后 cursor = %d，期望 1", f.cursor)
	}
	if !f.moveCursor(-1) || f.cursor != 0 {
		t.Fatalf("向前移动一格后 cursor = %d，期望 0", f.cursor)
	}
	if !f.moveCursor(-1) || f.cursor != 2 {
		t.Fatalf("从首条向前应循环到末条，cursor = %d，期望 2", f.cursor)
	}
	if !f.moveCursor(1) || f.cursor != 0 {
		t.Fatalf("从末条向后应循环到首条，cursor = %d，期望 0", f.cursor)
	}

	empty := &chatFindState{}
	if empty.moveCursor(1) {
		t.Fatal("没有命中时不应移动游标")
	}
	if empty.cursor != 0 {
		t.Fatalf("没有命中时 cursor 应保持 0，得到 %d", empty.cursor)
	}
}

// TestChatFindCounterText 覆盖查找条计数文案。
func TestChatFindCounterText(t *testing.T) {
	if got := chatFindCounterText(&chatFindState{query: "a", matches: []string{"m1", "m2"}, cursor: 1}); got != "2/2" {
		t.Fatalf("计数文案 = %q，期望 \"2/2\"", got)
	}
	if got := chatFindCounterText(&chatFindState{query: "a"}); got != "0/0" {
		t.Fatalf("无命中时计数文案 = %q，期望 \"0/0\"", got)
	}
	if got := chatFindCounterText(&chatFindState{query: "  "}); got != "" {
		t.Fatalf("空查询时计数文案 = %q，期望空串", got)
	}
}

// chatFindMarkPixels 统计 r 内的高亮底色像素：黄色是命中消息，橙色是当前命中消息（白底上叠加后的近似色）。
func chatFindMarkPixels(img *image.RGBA, r ui.Rect) (yellow, orange int) {
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			c := img.RGBAAt(x, y)
			if c.R < 245 || c.B > 200 {
				continue
			}
			// 白底上黄色约 (255,238,178)，橙色约 (255,208,149)。
			if c.G >= 228 {
				yellow++
			} else if c.G >= 190 && c.B < 170 {
				orange++
			}
		}
	}
	return yellow, orange
}

// TestHighlightChatFind 覆盖正文字级高亮：查找条关闭时不标；打开后当前命中消息标橙、
// 其余命中消息标黄、未命中消息不标；游标移动后两种颜色随之交换。
func TestHighlightChatFind(t *testing.T) {
	s := newChatState(NewFakeClient())
	f := getChatFindState(s)
	white := style.RGBA(255, 255, 255, 1)

	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(8), style.Background(white)).Children(func() {
			for _, id := range []string{"a1", "a2", "a9"} {
				row := ui.Column().Key("row-" + id)
				highlightChatFind(s, id, row)
				row.Children(func() { ui.Text(id + " build 脚本") })
			}
		})
	}, 400, 200)
	tt.Advance(16 * time.Millisecond)

	check := func(id string, wantYellow, wantOrange bool) {
		t.Helper()
		r, ok := tt.Find(id + " build 脚本")
		if !ok {
			t.Fatalf("找不到消息 %s 的正文", id)
		}
		yellow, orange := chatFindMarkPixels(tt.Image(), r)
		if (yellow > 0) != wantYellow || (orange > 0) != wantOrange {
			t.Fatalf("消息 %s：黄色像素 %d、橙色像素 %d，期望黄=%v 橙=%v", id, yellow, orange, wantYellow, wantOrange)
		}
	}
	check("a1", false, false)

	f.open = true
	f.query = "build"
	f.matches = []string{"a1", "a2"}
	f.cursor = 0
	chatFindSignal(s).Set(1)
	tt.Advance(16 * time.Millisecond)
	tt.Advance(16 * time.Millisecond)
	check("a1", false, true)
	check("a2", true, false)
	check("a9", false, false)

	f.cursor = 1
	chatFindSignal(s).Set(2)
	tt.Advance(16 * time.Millisecond)
	tt.Advance(16 * time.Millisecond)
	check("a1", true, false)
	check("a2", false, true)

	f.open = false
	chatFindSignal(s).Set(3)
	tt.Advance(16 * time.Millisecond)
	tt.Advance(16 * time.Millisecond)
	check("a1", false, false)
	check("a2", false, false)
	assertReactiveClean(t, tt, "chat_find")
}

// turnWorkFindMessages 在 turnWorkSplitToolMessages 之后补若干回合，让时间线超过一屏，
// 便于断言滚动落点。
func turnWorkFindMessages() []Message {
	msgs := turnWorkSplitToolMessages()
	for turn := 3; turn <= 12; turn++ {
		msgs = append(msgs,
			Message{ID: fmt.Sprintf("u%d", turn), Role: "user", Text: fmt.Sprintf("第 %d 轮提问", turn), TurnIndex: turn, IsFinal: true},
			Message{ID: fmt.Sprintf("a%d", turn), Role: "assistant", Kind: "text", Text: fmt.Sprintf("第 %d 轮答复", turn), TurnIndex: turn, IsFinal: true},
		)
	}
	return msgs
}

// TestScrollToMessageIDExpandsTurnWorkFold 验证跳转目标落在回合折叠区里时会先展开折叠项
// 再滚动到该条目：折叠区里的命令在展开后可见，视口包含折叠项所在行。
func TestScrollToMessageIDExpandsTurnWorkFold(t *testing.T) {
	msgs := turnWorkFindMessages()
	fake := NewFakeClient()
	fake.messages["t1"] = msgs
	state, view := buildRoot(fake)
	tt := ui.NewTester(view, 1000, 700)
	// 回合折叠项在第一屏之外，虚拟化列表不构建屏外行，所以等最后那条可见的答复渲染出来。
	waitFor(t, tt, func() bool { return hasText(tt, "第 12 轮答复") })

	state.mu.Lock()
	threadID := state.selectedThreadID
	state.mu.Unlock()

	items := applyTurnWorkFold(state, threadID, buildTimelineItems(msgs))
	foldRow := -1
	for i, it := range items {
		if it.kind == timelineItemTurnWork {
			foldRow = i
		}
	}
	if foldRow < 0 {
		t.Fatalf("时间线里应有一个回合折叠项: %v", items)
	}
	foldID := turnWorkFoldID("u1")
	state.mu.Lock()
	open := state.expandedTool[foldID]
	state.mu.Unlock()
	if open {
		t.Fatal("回合折叠项默认应处于收起状态")
	}

	// t2 是折叠区里的第二条命令，不在 items 顶层露面。
	if !scrollToMessageID(state, items, "t2") {
		t.Fatal("跳转到折叠区内的消息应成功")
	}
	state.mu.Lock()
	open = state.expandedTool[foldID]
	state.mu.Unlock()
	if !open {
		t.Fatal("跳转到折叠区内的消息后折叠项应展开")
	}

	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	if !hasText(tt, "go build ./...") {
		t.Fatalf("展开后应看到折叠区内的命令: %v", tt.Texts())
	}
	first, last := state.chatList.Visible()
	if first > foldRow || last < foldRow {
		t.Fatalf("视口应包含折叠项所在行 %d，got [%d,%d]", foldRow, first, last)
	}
}

// TestUIReview3JumpExpandsLongUserMessage 验证跳转命中被折叠的长用户消息时会展开正文，
// 且已展开的消息再次跳转仍保持展开而不会反手收起。
func TestUIReview3JumpExpandsLongUserMessage(t *testing.T) {
	s := newChatState(NewFakeClient())
	longID := "u-review3-long"
	shortID := "u-review3-short"
	t.Cleanup(func() {
		userMsgExpandedMu.Lock()
		delete(userMsgExpanded, longID)
		delete(userMsgExpanded, shortID)
		userMsgExpandedMu.Unlock()
	})

	longText := strings.Repeat("长用户消息内容\n", userCollapseLines+3)
	msgs := []Message{
		{ID: shortID, Role: "user", Text: "短消息", TurnIndex: 1},
		{ID: longID, Role: "user", Text: longText, TurnIndex: 2},
	}
	items := buildTimelineItems(msgs)

	if isUserMessageExpanded(longID) {
		t.Fatal("长用户消息跳转前应处于未展开状态")
	}
	if !scrollToMessageID(s, items, longID) {
		t.Fatal("跳转到长用户消息应成功")
	}
	if !isUserMessageExpanded(longID) {
		t.Fatal("跳转到长用户消息后 isUserMessageExpanded 应为 true")
	}

	if !scrollToMessageID(s, items, longID) {
		t.Fatal("再次跳转到已展开的长用户消息应成功")
	}
	if !isUserMessageExpanded(longID) {
		t.Fatal("已展开的长用户消息再次跳转后仍应为 true")
	}

	if !scrollToMessageID(s, items, shortID) {
		t.Fatal("跳转到短用户消息应成功")
	}
	if isUserMessageExpanded(shortID) {
		t.Fatal("未达到折叠阈值的短用户消息不应写入展开表")
	}
}

// TestUIReview3OpenChatFindKeepsCursorWhenOpen 验证查找条已打开时再次调用 openChatFind
// 只重新请求焦点，不会把游标重置回第 1 条命中。
func TestUIReview3OpenChatFindKeepsCursorWhenOpen(t *testing.T) {
	msgs := []Message{
		{ID: "m1", Role: "user", Text: "第一条 keyword 消息", TurnIndex: 1},
		{ID: "m2", Role: "assistant", Kind: "text", Text: "第二条 keyword 回复", TurnIndex: 1, IsFinal: true},
		{ID: "m3", Role: "assistant", Kind: "text", Text: "第三条 keyword 回复", TurnIndex: 2, IsFinal: true},
	}
	items := buildTimelineItems(msgs)
	s := newChatState(NewFakeClient())
	f := getChatFindState(s)
	f.query = "keyword"

	tt := ui.NewTester(func() {
		ui.Column().Key("host").Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			renderChatFindBar(s, func() chatFindSnapshot {
				return chatFindSnapshot{threadID: "t1", rev: 1, messages: msgs, items: items}
			})
		})
	}, 600, 200)

	s.openChatFind()
	tt.Frame()
	if f.cursor != 0 || len(f.matches) != 3 {
		t.Fatalf("首次打开后 cursor=%d matches=%v，期望 cursor=0 且 3 条命中", f.cursor, f.matches)
	}

	stepChatFind(s, f, items, 1)
	tt.Frame()
	if f.cursor != 1 {
		t.Fatalf("步进后 cursor=%d，期望 1", f.cursor)
	}

	s.openChatFind()
	if !f.focusPending {
		t.Fatal("查找条已打开时再次调用 openChatFind 应置 focusPending")
	}
	if f.dirty {
		t.Fatal("查找条已打开时再次调用 openChatFind 不应置 dirty")
	}
	tt.Frame()
	if f.cursor != 1 {
		t.Fatalf("已打开时再次调用 openChatFind 后 cursor=%d，期望保持 1", f.cursor)
	}
	if !hasText(tt, "2/3") {
		t.Fatalf("计数文案应保持 2/3，实际 Texts=%v", tt.Texts())
	}
}
