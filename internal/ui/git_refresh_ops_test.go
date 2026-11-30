package mcodeui

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"mcode/internal/git"
	"mcode/internal/testenv"
)

type gitPRMergeRefreshFake struct {
	*gitPaneFakeClient
	mergeCalls atomic.Int32
	onMerge    func()
}

func (f *gitPRMergeRefreshFake) GitPRThreadState(_ context.Context, _ string) (git.PRThreadState, bool, error) {
	return git.PRThreadState{Number: 42, LocalCommits: 1}, true, nil
}

func (f *gitPRMergeRefreshFake) GitPRMergeFlow(_ context.Context, _ string, _ int, _, _ string, onStep func(step string)) (string, error) {
	f.mergeCalls.Add(1)
	if f.onMerge != nil {
		f.onMerge()
	}
	for _, step := range composerPRMergeSteps {
		if onStep != nil {
			onStep(step.key)
		}
	}
	return "", nil
}

type gitStashRefreshFake struct {
	*gitPaneFakeClient
	mu          sync.Mutex
	entries     []git.StashEntry
	statusCalls atomic.Int32
	popHook     func()
}

func (f *gitStashRefreshFake) GitStatusEntries(ctx context.Context, threadID string) ([]git.StatusEntry, error) {
	f.statusCalls.Add(1)
	return f.gitPaneFakeClient.GitStatusEntries(ctx, threadID)
}

func (f *gitStashRefreshFake) GitStashList(_ context.Context, _ string) ([]git.StashEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]git.StashEntry, len(f.entries))
	copy(out, f.entries)
	return out, nil
}

func (f *gitStashRefreshFake) GitStashApply(_ context.Context, _ string, _ int) error {
	return nil
}

func (f *gitStashRefreshFake) GitStashDrop(_ context.Context, _ string, _ int) error {
	return nil
}

func (f *gitStashRefreshFake) GitStashPopAt(_ context.Context, _ string, index int) error {
	f.mu.Lock()
	if index >= 0 && index < len(f.entries) {
		f.entries = append(f.entries[:index], f.entries[index+1:]...)
	}
	f.mu.Unlock()
	if f.popHook != nil {
		f.popHook()
	}
	return nil
}

func TestPRMergeFlowRefreshesGit(t *testing.T) {
	testenv.TempHome(t)
	const tid = "pr-merge-refresh-test"

	var stateCalls atomic.Int32
	base := &gitPaneFakeClient{
		FakeClient: NewFakeClient(),
		state:      GitState{Branch: "feature/pr", WorkDir: "/repo", HasUpstream: true, Ahead: 2},
	}
	base.stateHook = func(context.Context) (GitState, error) {
		stateCalls.Add(1)
		base.paneMu.Lock()
		defer base.paneMu.Unlock()
		return base.state, nil
	}
	client := &gitPRMergeRefreshFake{
		gitPaneFakeClient: base,
		onMerge: func() {
			base.paneMu.Lock()
			base.state = GitState{Branch: "main", WorkDir: "/repo", HasUpstream: true, Ahead: 0}
			base.paneMu.Unlock()
		},
	}

	s := newChatState(client)
	s.mu.Lock()
	s.selectedThreadID = tid
	s.threads = []Thread{{ID: tid, ProjectID: "p1"}}
	s.mu.Unlock()
	t.Cleanup(func() {
		composerPRBarMu.Lock()
		delete(composerPRBarStates, s)
		composerPRBarMu.Unlock()
		s.close()
	})

	s.loadGitState(tid)
	gitPaneWait(t, func() bool {
		return stateCalls.Load() >= 1 && s.headerGitState(tid).Branch == "feature/pr"
	})

	hs := getChatHeaderState(s)
	chatHeaderMu.Lock()
	prevGitSeq := hs.gitSeq[tid]
	chatHeaderMu.Unlock()
	prevStateCalls := stateCalls.Load()

	startComposerPRMergeFlow(s, tid, 42, "squash", "")

	gitPaneWait(t, func() bool {
		snap := snapshotComposerPRThread(s, tid)
		chatHeaderMu.Lock()
		gotSeq := hs.gitSeq[tid]
		chatHeaderMu.Unlock()
		return snap.merged &&
			!snap.merging &&
			gotSeq > prevGitSeq &&
			stateCalls.Load() > prevStateCalls &&
			s.headerGitState(tid).Branch == "main"
	})

	if client.mergeCalls.Load() != 1 {
		t.Fatalf("GitPRMergeFlow 调用次数 = %d，期望 1", client.mergeCalls.Load())
	}
}

func TestStashActionRefreshesGitPane(t *testing.T) {
	testenv.TempHome(t)
	const tid = "stash-refresh-pane-test"

	base := &gitPaneFakeClient{
		FakeClient: NewFakeClient(),
		state:      GitState{Branch: "main", WorkDir: "/repo", HasStash: true, Changes: 1},
	}
	client := &gitStashRefreshFake{
		gitPaneFakeClient: base,
		entries: []git.StashEntry{
			{Index: 0, Ref: "stash@{0}", Message: "wip", Branch: "main"},
		},
		popHook: func() {
			base.paneMu.Lock()
			base.state = GitState{Branch: "main", WorkDir: "/repo", HasStash: false, Changes: 3}
			base.paneMu.Unlock()
		},
	}

	s := newChatState(client)
	s.mu.Lock()
	s.selectedThreadID = tid
	s.threads = []Thread{{ID: tid}}
	s.mu.Unlock()
	t.Cleanup(s.close)

	ps := getGitPaneState(s)
	s.loadGitState(tid)
	ps.requestRefresh()
	gitPaneWait(t, func() bool {
		ps.mu.Lock()
		refreshing := ps.refreshing
		changes := ps.state.Changes
		ps.mu.Unlock()
		return !refreshing && changes == 1 && s.headerGitState(tid).Changes == 1
	})

	d := &gitStashDialog{s: s, threadID: tid}
	d.openStashDialog()
	gitPaneWait(t, func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		return !d.loading && len(d.entries) == 1
	})

	hs := getChatHeaderState(s)
	chatHeaderMu.Lock()
	prevGitSeq := hs.gitSeq[tid]
	chatHeaderMu.Unlock()
	prevStatusCalls := client.statusCalls.Load()

	d.popStash(0)

	gitPaneWait(t, func() bool {
		ps.mu.Lock()
		refreshing := ps.refreshing
		paneChanges := ps.state.Changes
		ps.mu.Unlock()
		chatHeaderMu.Lock()
		gotSeq := hs.gitSeq[tid]
		chatHeaderMu.Unlock()
		return recallTestToast(s) == "已弹出贮藏" &&
			gotSeq > prevGitSeq &&
			client.statusCalls.Load() > prevStatusCalls &&
			!refreshing &&
			paneChanges == 3 &&
			s.headerGitState(tid).Changes == 3
	})
}
