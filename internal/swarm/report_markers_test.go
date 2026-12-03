package swarm

import (
	"strings"
	"testing"
	"time"
	"unicode"
)

// TestSwarmReportMarkers 验证 BuildReport 用新的英文前缀与字段标签：
// 任务和总结都是 ASCII 时，整份汇报不含汉字，主代理只会看到一种语言。
func TestSwarmReportMarkers(t *testing.T) {
	t.Parallel()
	started := time.Now().Add(-time.Minute)
	finished := time.Now()
	worktree := t.TempDir()
	failed := Bee{
		Name: "Aria", ThreadID: "bee-aria", Task: "fix parser", Status: StatusFailed,
		Tier: "deep", Provider: "anthropic", Model: "opus", DirectModel: true,
		Credibility:       &Credibility{Cited: 2, Verified: 1, Unverified: []string{"a.go:1"}, ReadChecked: true, NotRead: []string{"b.go"}},
		ReadOnlyViolation: true, WritePaths: []string{"docs"}, DiscardedPaths: []string{"x.go"},
		ChangedFiles: []string{"a.go"}, ConflictFiles: []string{"a.go"}, WorktreePath: worktree,
		LinesAdded: 2, ToolCalls: 3, StartedAt: started, FinishedAt: &finished,
		MergeError:  acceptanceFailedMarker + " go test ./... (exit code 1), " + patchSavedMarker + "/tmp/p.patch",
		ReviewLayer: "l2", ReviewState: ReviewRejected, ReviewReason: "missing test", ReviewPatchPath: "/tmp/p.patch",
		ReviewConcerns: []string{"no check in a.go", acceptancePassedConcern(1)}, ReviewTokens: 3200, ReviewTokensEstimated: true,
		FinalizeRequested: true, DesignFiles: []string{"docs/a.html"}, Summary: "boom",
	}
	disputed := Bee{
		Name: "Bram", ThreadID: "bee-bram", Task: "update docs", Status: StatusCompleted, Merged: true,
		ChangedFiles: []string{"a.go"}, ReviewReason: acceptanceDisputedMarker + " wrong command",
		MergeError: acceptanceDisputedMarker + " wrong command, " + patchSavedMarker + "/tmp/q.patch",
		Summary:    "done",
	}
	report := BuildReport([]Bee{failed, disputed})

	if !strings.HasPrefix(report, "[Swarm] Bee report: Aria, Bram finished.\n") {
		t.Fatalf("report header = %q", strings.SplitN(report, "\n", 2)[0])
	}
	if !IsReport(report) || !IsNotice(report) {
		t.Fatalf("IsReport/IsNotice should accept the new report:\n%s", report)
	}
	for _, want := range []string{
		"## Aria: fix parser (failed)\n- Merge: failed\n",
		"- Finalized by user:", "- Review: L2 rejected (~3.2k tokens)", "- Review concern: no check in a.go",
		"- Review comment: missing test", "- Patch: not merged, saved at /tmp/p.patch",
		"- Tier: deep · model: anthropic/opus · user-chosen model\n",
		"- Credibility: cited 1/2 verified, unverifiable: a.go:1, cited without reading: b.go\n", "- Out-of-scope writes:", "- Hint: to retry",
		"- Changed files: [\"a.go\"]\n- Conflict files: [\"a.go\"]\n", "- Partial work: 1 files changed", "- Stats: {",
		"- Failure reason: Acceptance failed: go test ./...", "- Conflict handling:", "- Patch not merged, redo needed: bee Aria",
		"- Patch changed files: a.go", "- Patch conflicting or dirty paths: a.go", "- Patch failure reason:", "- Patch guidance:",
		"- Rerun acceptance:", "- Design files: `docs/a.html`\n", "- Summary: boom",
		"## Bram: update docs (completed)\n- Merge: failed\n", "- Hint: the bee believes the acceptance command is wrong",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("report misses %q:\n%s", want, report)
		}
	}
	// 验收通过闸门记录只在内部流转，不展示。
	if strings.Contains(report, "Acceptance passed") {
		t.Errorf("report must not show the acceptance gate record:\n%s", report)
	}
	for i, line := range strings.Split(report, "\n") {
		if strings.IndexFunc(line, func(r rune) bool { return unicode.Is(unicode.Han, r) }) >= 0 {
			t.Errorf("line %d has Han characters: %q", i+1, line)
		}
	}

	if got := BuildReport(nil); got != "[Swarm] Bee report: no finished bee tasks." {
		t.Errorf("empty report = %q", got)
	}
	// 合并结果取值：全部英文。
	for bee, want := range map[string]string{
		"merged": "merged", "reviewed": "merged (review passed)", "abandoned": "abandoned",
		"pending": "pending review", "conflicts": "conflicts", "none": "not merged",
	} {
		h := Bee{Status: StatusCompleted}
		switch bee {
		case "merged":
			h.Merged = true
		case "reviewed":
			h.Merged, h.ReviewState = true, ReviewApproved
		case "abandoned":
			h.MergeDiscarded = true
		case "pending":
			h.PendingMerge = true
		case "conflicts":
			h.ConflictFiles = []string{"a.go"}
		}
		if got := mergeStateText(h); got != want {
			t.Errorf("mergeStateText(%s) = %q, want %q", bee, got, want)
		}
	}
}

// 验收与补丁标记新旧两种写法都要识别：历史汇报与归档里的 MergeError 永远是旧的中文写法。
func TestSwarmReportMarkersAcceptLegacyText(t *testing.T) {
	t.Parallel()
	for _, reason := range []string{"验收存疑：命令错", "验收命令失败：x（退出码 1）", acceptanceDisputedMarker + " x", acceptanceFailedMarker + " x"} {
		if !isAcceptanceFailureReason(reason) {
			t.Errorf("isAcceptanceFailureReason(%q) = false", reason)
		}
	}
	for _, reason := range []string{"验收存疑：命令错", acceptanceDisputedMarker + " x"} {
		if !isAcceptanceDisputed(reason) {
			t.Errorf("isAcceptanceDisputed(%q) = false", reason)
		}
	}
	if isAcceptanceFailureReason("merge conflict") || isAcceptanceDisputed(acceptanceFailedMarker+" x") {
		t.Error("unrelated reasons must not match")
	}
	for _, concerns := range [][]string{{acceptancePassedConcern(2)}, {"验收命令通过：2 条"}} {
		if !hasAcceptancePassedConcernFor(concerns, 2) || hasAcceptancePassedConcernFor(concerns, 3) {
			t.Errorf("hasAcceptancePassedConcernFor(%v)", concerns)
		}
		if got := DisplayReviewConcerns(append([]string{"real concern"}, concerns...)); len(got) != 1 || got[0] != "real concern" {
			t.Errorf("DisplayReviewConcerns(%v) = %v", concerns, got)
		}
	}
	for _, mergeError := range []string{"conflict, " + patchSavedMarker + "/tmp/a.patch", "冲突，补丁已保存到 /tmp/a.patch"} {
		if got := savedPatchPath(Bee{MergeError: mergeError}); got != "/tmp/a.patch" {
			t.Errorf("savedPatchPath(%q) = %q", mergeError, got)
		}
	}
	for _, mergeError := range []string{"wait timeout (" + dirtyCauseMarker + "a.go, b.go)", "超时（本次不落地，稍后重试: a.go、b.go）"} {
		if got := patchBlockedPaths(Bee{MergeError: mergeError}); strings.Join(got, "|") != "a.go|b.go" {
			t.Errorf("patchBlockedPaths(%q) = %v", mergeError, got)
		}
	}
	for _, summary := range []string{"Acceptance disputed: wrong path\nmore", "验收存疑：wrong path\nmore", "验收存疑: wrong path"} {
		if reason, ok := acceptanceDisputeReason(summary); !ok || reason != "wrong path" {
			t.Errorf("acceptanceDisputeReason(%q) = %q, %v", summary, reason, ok)
		}
	}
}
