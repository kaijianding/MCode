package mcodeui

import "testing"

func seedThreadsRemovedState(t *testing.T) (*chatState, *FakeClient) {
	t.Helper()
	fake := NewFakeClient()
	s := newChatState(fake)
	t.Cleanup(s.close)

	threads := []Thread{
		{ID: "L", ProjectID: "p1", Title: "主会话"},
		{ID: "B1", ProjectID: "p1", ParentThreadID: "L", IsHelper: true, Title: "子代理1"},
		{ID: "B2", ProjectID: "p1", ParentThreadID: "B1", IsHelper: true, Title: "子代理2"},
		{ID: "X", ProjectID: "p1", Title: "无关会话"},
	}

	s.mu.Lock()
	s.projects = []Project{{ID: "p1", Name: "proj"}}
	s.threads = append([]Thread(nil), threads...)
	s.threadsByProj = map[string][]Thread{
		"p1": append([]Thread(nil), threads...),
	}
	s.selectedThreadID = "B1"
	s.mu.Unlock()

	return s, fake
}

func assertOnlyThreadXRemains(t *testing.T, s *chatState) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.threads) != 1 || s.threads[0].ID != "X" {
		t.Fatalf("s.threads 期望只剩 X，实际: %+v", s.threads)
	}
	projThreads := s.threadsByProj["p1"]
	if len(projThreads) != 1 || projThreads[0].ID != "X" {
		t.Fatalf("s.threadsByProj[p1] 期望只剩 X，实际: %+v", projThreads)
	}
	if s.selectedThreadID != "" {
		t.Fatalf("selectedThreadID 期望为空，实际: %q", s.selectedThreadID)
	}
}

func TestForgetDeletedThreadDropsBees(t *testing.T) {
	s, _ := seedThreadsRemovedState(t)

	s.forgetDeletedThread("L")

	assertOnlyThreadXRemains(t, s)
}

func TestThreadsRemovedNotificationDropsThreads(t *testing.T) {
	s, fake := seedThreadsRemovedState(t)
	s.startThreadsChangedWatch()

	fake.TriggerThreadsRemoved("L", "B1", "B2")

	assertOnlyThreadXRemains(t, s)
}
