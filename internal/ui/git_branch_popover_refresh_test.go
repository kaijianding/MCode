package mcodeui

import (
	"context"
	"sync"
	"testing"

	"mcode/internal/git"
	"mcode/internal/testenv"
)

type branchPopoverRefreshFake struct {
	*gitPaneFakeClient
	branchMu sync.Mutex
	branches []git.BranchInfo
}

func (f *branchPopoverRefreshFake) setBranches(branches []git.BranchInfo) {
	f.branchMu.Lock()
	f.branches = append([]git.BranchInfo(nil), branches...)
	f.branchMu.Unlock()
}

func (f *branchPopoverRefreshFake) GitBranches(context.Context, string) ([]git.BranchInfo, error) {
	f.branchMu.Lock()
	defer f.branchMu.Unlock()
	return append([]git.BranchInfo(nil), f.branches...), nil
}

func (f *branchPopoverRefreshFake) GitRecentBranches(context.Context, string, int) ([]string, error) {
	return nil, nil
}
func (f *branchPopoverRefreshFake) GitBranchRename(context.Context, string, string, string) error {
	return nil
}
func (f *branchPopoverRefreshFake) GitBranchDelete(context.Context, string, string, bool) error {
	return nil
}
func (f *branchPopoverRefreshFake) GitCreateBranchAt(context.Context, string, string, string, bool) error {
	return nil
}
func (f *branchPopoverRefreshFake) GitCheckoutRemoteBranch(context.Context, string, string) (string, error) {
	return "", nil
}
func (f *branchPopoverRefreshFake) GitTags(context.Context, string) ([]git.TagInfo, error) {
	return nil, nil
}
func (f *branchPopoverRefreshFake) GitTagDelete(context.Context, string, string) error { return nil }
func (f *branchPopoverRefreshFake) GitPushTag(context.Context, string, string, string) error {
	return nil
}
func (f *branchPopoverRefreshFake) GitRebase(context.Context, string, string) error { return nil }

func TestBranchPopoverReloadsAfterGitRefresh(t *testing.T) {
	testenv.TempHome(t)
	client := &branchPopoverRefreshFake{
		gitPaneFakeClient: &gitPaneFakeClient{
			FakeClient: NewFakeClient(),
			state:      GitState{Branch: "main", Ahead: 6},
		},
	}
	client.setBranches([]git.BranchInfo{{Name: "main", Head: true, Ahead: 6}})

	const threadID = "git-test"
	s := newChatState(client)
	s.mu.Lock()
	s.selectedThreadID = threadID
	s.threads = []Thread{{ID: threadID}}
	s.mu.Unlock()
	t.Cleanup(func() {
		gitBranchPopups.Delete(branchPopoverKey(s, threadID))
		s.close()
	})

	ps := getGitPaneState(s)

	// 没有打开过浮层时，Git 面板刷新不得在 gitBranchPopups 里创建状态。
	ps.requestRefresh()
	gitPaneWait(t, func() bool {
		ps.mu.Lock()
		defer ps.mu.Unlock()
		return !ps.refreshing
	})
	if _, ok := gitBranchPopups.Load(branchPopoverKey(s, threadID)); ok {
		t.Fatal("未打开过浮层时，刷新不应在 gitBranchPopups 中创建条目")
	}

	openBranchPopover(s, threadID)
	p := branchPopoverFor(s, threadID)
	gitPaneWait(t, func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.loaded && !p.loading
	})

	p.mu.Lock()
	initialAhead := -1
	for _, b := range p.branches {
		if b.Name == "main" {
			initialAhead = b.Ahead
			break
		}
	}
	prevSeq := p.seq
	p.mu.Unlock()
	if initialAhead != 6 {
		t.Fatalf("首次加载 main Ahead = %d，期望 6", initialAhead)
	}

	client.setBranches([]git.BranchInfo{{Name: "main", Head: true, Ahead: 0}})
	client.paneMu.Lock()
	client.state = GitState{Branch: "main", Ahead: 0}
	client.paneMu.Unlock()

	ps.requestRefresh()
	gitPaneWait(t, func() bool {
		ps.mu.Lock()
		refreshing := ps.refreshing
		ps.mu.Unlock()
		p.mu.Lock()
		seq, loading := p.seq, p.loading
		p.mu.Unlock()
		return !refreshing && seq > prevSeq && !loading
	})

	p.mu.Lock()
	var gotAhead int
	found := false
	for _, b := range p.branches {
		if b.Name == "main" {
			gotAhead = b.Ahead
			found = true
			break
		}
	}
	p.mu.Unlock()
	if !found || gotAhead != 0 {
		t.Fatalf("Git 面板刷新后 main Ahead = %d（found=%v），期望 0", gotAhead, found)
	}
}
