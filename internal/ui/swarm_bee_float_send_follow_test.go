package mcodeui

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestBeeFloatSendFollowWaitsForNewUserMessage(t *testing.T) {
	s := newChatState(NewFakeClient())
	s.selectedThreadID = "t1"
	s.messages = []Message{{ID: "old", Role: "user", Text: "旧消息"}}
	s.scrollToEnd = true
	s.scrollToEndPrevUserID = latestUserMessageID(s.messages)
	s.scrollToEndWaiting = true
	t.Cleanup(s.close)

	tt := ui.NewTester(func() { renderBeeTimelineWithRowCount(s, SwarmBee{ThreadID: "t1"}) }, 900, 700)
	tt.Frame()
	if !s.scrollToEnd {
		t.Fatal("用户消息到达前应保留 scrollToEnd")
	}

	s.messages = append(s.messages, Message{ID: "new", Role: "user", Text: "新消息"})
	s.messagesRev++
	s.publishTimeline()
	tt.Frame()
	if s.scrollToEnd || s.scrollToEndWaiting {
		t.Fatal("消费滚动请求后应清除等待状态")
	}
	if !s.chatList.FollowEnd() {
		t.Fatal("消费滚动请求后列表应恢复跟随")
	}
}

func TestBeeFloatSendFollowScrollsScrolledTimelineToEnd(t *testing.T) {
	s := newChatState(NewFakeClient())
	s.selectedThreadID = "t1"
	for i := 0; i < 24; i++ {
		role := "assistant"
		if i%2 == 0 {
			role = "user"
		}
		s.messages = append(s.messages, Message{
			ID:   fmt.Sprintf("msg-%02d", i),
			Role: role,
			Text: fmt.Sprintf("子代理时间线消息-%02d", i),
		})
	}
	s.messagesRev = 1
	t.Cleanup(s.close)

	tt := ui.NewTester(func() { renderBeeTimelineWithRowCount(s, SwarmBee{ThreadID: "t1"}) }, 420, 320)
	waitFor(t, tt, func() bool {
		return s.chatList.list != nil && s.chatList.AtEnd() && hasText(tt, "子代理时间线消息-23")
	})

	// 模拟用户向上翻阅历史消息，脱离底部。
	tt.Scroll(s.chatList.list.Bounds().Center(), 0, -400)
	tt.Frame()
	if s.chatList.AtEnd() {
		t.Fatal("上滚后列表不应仍处于 AtEnd 状态")
	}
	if hasText(tt, "子代理时间线消息-23") {
		t.Fatal("上滚到靠前位置后不应仍渲染最后一条消息")
	}

	// 发送新消息并开启 scrollToEnd 等待，新消息进入时间线后必须跟随滚到最新一条。
	s.mu.Lock()
	prevUserID := latestUserMessageID(s.messages)
	s.scrollToEnd = true
	s.scrollToEndPrevUserID = prevUserID
	s.scrollToEndWaiting = true
	s.messages = append(s.messages, Message{ID: "msg-sent", Role: "user", Text: "刚刚发送的新消息"})
	s.messagesRev++
	s.mu.Unlock()
	s.publishTimeline()

	tt.Frame()
	tt.Frame()
	if !s.chatList.FollowEnd() || !s.chatList.AtEnd() || !hasText(tt, "刚刚发送的新消息") {
		_, last := s.chatList.Visible()
		t.Fatalf("发送后子代理时间线未跟随滚到最新消息: FollowEnd=%v AtEnd=%v visibleLast=%d hasSent=%v",
			s.chatList.FollowEnd(), s.chatList.AtEnd(), last, hasText(tt, "刚刚发送的新消息"))
	}
}
