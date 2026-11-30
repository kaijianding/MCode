package mcodeui

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"mcode/internal/git"
	"mcode/internal/testenv"
)

type gitRefreshFakeClient struct {
	*branchPopoverRefreshFake
	pushHook func(context.Context) error
}

func (f *gitRefreshFakeClient) GitPush(ctx context.Context, threadID string) error {
	f.record("push")
	if f.pushHook != nil {
		return f.pushHook(ctx)
	}
	return nil
}

func TestGitChangedRefreshesGitViews(t *testing.T) {
	testenv.TempHome(t)
	const tid = "git-refresh-test"

	var stateCalls atomic.Int32
	base := &gitPaneFakeClient{
		FakeClient: NewFakeClient(),
		state:      GitState{Branch: "main", HasUpstream: true, Ahead: 6},
	}
	base.stateHook = func(context.Context) (GitState, error) {
		stateCalls.Add(1)
		base.paneMu.Lock()
		defer base.paneMu.Unlock()
		return base.state, nil
	}
	client := &gitRefreshFakeClient{
		branchPopoverRefreshFake: &branchPopoverRefreshFake{gitPaneFakeClient: base},
	}
	client.setBranches([]git.BranchInfo{{Name: "main", Head: true, Ahead: 6}})

	s := newChatState(client)
	s.mu.Lock()
	s.selectedThreadID = tid
	s.threads = []Thread{{ID: tid}}
	s.mu.Unlock()
	t.Cleanup(func() {
		gitBranchPopups.Delete(branchPopoverKey(s, tid))
		s.close()
	})

	ps := getGitPaneState(s)
	openBranchPopover(s, tid)
	p := branchPopoverFor(s, tid)
	gitPaneWait(t, func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.loaded && !p.loading
	})

	p.mu.Lock()
	prevPopoverSeq := p.seq
	p.mu.Unlock()

	hs := getChatHeaderState(s)
	chatHeaderMu.Lock()
	prevGitSeq := hs.gitSeq[tid]
	chatHeaderMu.Unlock()

	threadChangeStatsMu.Lock()
	threadChangeStatsStates[s] = &threadChangeStats{
		byThread: map[string]*threadChangeStatsEntry{
			tid: {
				additions: 12,
				deletions: 3,
				files:     2,
				loadedAt:  time.Now(),
			},
		},
	}
	threadChangeStatsMu.Unlock()

	base.paneMu.Lock()
	base.state = GitState{Branch: "main", HasUpstream: true, Ahead: 2}
	base.paneMu.Unlock()
	client.setBranches([]git.BranchInfo{{Name: "main", Head: true, Ahead: 2}})
	prevStateCalls := stateCalls.Load()

	s.gitChanged(tid)

	chatHeaderMu.Lock()
	gotGitSeq := hs.gitSeq[tid]
	chatHeaderMu.Unlock()
	if gotGitSeq <= prevGitSeq {
		t.Fatalf("gitChanged 后 gitSeq[%q] = %d，期望 > %d", tid, gotGitSeq, prevGitSeq)
	}

	threadChangeStatsMu.Lock()
	loadedAtZero := threadChangeStatsStates[s].byThread[tid].loadedAt.IsZero()
	threadChangeStatsMu.Unlock()
	if !loadedAtZero {
		t.Fatal("gitChanged 后改动统计 loadedAt 应被清零")
	}

	gitPaneWait(t, func() bool {
		ps.mu.Lock()
		refreshing, paneAhead := ps.refreshing, ps.state.Ahead
		ps.mu.Unlock()
		p.mu.Lock()
		popoverSeq, popoverLoading := p.seq, p.loading
		p.mu.Unlock()
		return !refreshing &&
			paneAhead == 2 &&
			stateCalls.Load() > prevStateCalls &&
			s.headerGitState(tid).Ahead == 2 &&
			popoverSeq > prevPopoverSeq &&
			!popoverLoading
	})

	p.mu.Lock()
	gotAhead := -1
	for _, b := range p.branches {
		if b.Name == "main" {
			gotAhead = b.Ahead
			break
		}
	}
	p.mu.Unlock()
	if gotAhead != 2 {
		t.Fatalf("gitChanged 后分支浮层 main Ahead = %d，期望 2", gotAhead)
	}
}

func TestGitPaneRunRefreshesHeader(t *testing.T) {
	testenv.TempHome(t)
	const tid = "git-run-refresh-test"

	base := &gitPaneFakeClient{
		FakeClient: NewFakeClient(),
		state:      GitState{Branch: "main", HasUpstream: true, Ahead: 6, Behind: 1},
	}
	client := &gitRefreshFakeClient{
		branchPopoverRefreshFake: &branchPopoverRefreshFake{gitPaneFakeClient: base},
		pushHook: func(context.Context) error {
			base.paneMu.Lock()
			base.state = GitState{Branch: "main", HasUpstream: true, Ahead: 0, Behind: 0}
			base.paneMu.Unlock()
			return nil
		},
	}

	s := newChatState(client)
	s.mu.Lock()
	s.selectedThreadID = tid
	s.threads = []Thread{{ID: tid}}
	s.mu.Unlock()
	t.Cleanup(func() {
		gitBranchPopups.Delete(branchPopoverKey(s, tid))
		s.close()
	})

	ps := getGitPaneState(s)
	s.loadGitState(tid)
	ps.requestRefresh()
	gitPaneWait(t, func() bool {
		ps.mu.Lock()
		refreshing := ps.refreshing
		ps.mu.Unlock()
		return !refreshing && s.headerGitState(tid).Ahead == 6
	})

	_, action := gitPaneSyncAction(ps.state)
	ps.run(action)

	gitPaneWait(t, func() bool {
		ps.mu.Lock()
		syncing, refreshing := ps.syncing, ps.refreshing
		ps.mu.Unlock()
		return !syncing && !refreshing && s.headerGitState(tid).Ahead == 0
	})

	if got := s.headerGitState(tid).Ahead; got != 0 {
		t.Fatalf("同步后 header Ahead = %d，期望 0", got)
	}
}
