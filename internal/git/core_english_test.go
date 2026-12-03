package git

import (
	"context"
	"fmt"
	"testing"

	"mcode/internal/locale"
)

func TestCoreErrorsEnglish(t *testing.T) {
	t.Cleanup(func() { locale.SetLocaleFunc(func() string { return "" }) })

	ctx := context.Background()
	runner := &Runner{}
	forge := &ForgeClient{}
	dir := t.TempDir()

	check := func(lang string) {
		locale.SetLocaleFunc(func() string { return lang })

		f := ClassifyError(fmt.Errorf("fatal: have diverged"))
		errCommitMsg := runner.CommitSelected(ctx, dir, nil, "")
		errCommitPaths := runner.CommitSelected(ctx, dir, nil, "msg")
		errPurgeRoot := runner.PurgeWorktree(ctx, "", WorktreeScanItem{}, false)
		_, errPRNum := runner.PRDetail(ctx, dir, 0)
		errMergeMethod := forge.MergePullRequest(ctx, dir, ForgeGitHub, "1", "invalid")
		errStash := runner.StashApply(ctx, dir, -1)
		errSnap := runner.RestoreSnapshot(ctx, nil)
		_, errLineSel := PartialPatch(nil, []LineSel{{Start: 0, End: 1}}, false)

		if lang == "en" {
			assertEq(t, "ClassifyError.Title", f.Title, "Local and remote have diverged")
			assertEq(t, "ClassifyError.Hint", f.Hint, "Pull using rebase or merge")
			assertErrEq(t, "CommitSelected(empty msg)", errCommitMsg, "Commit message cannot be empty")
			assertErrEq(t, "CommitSelected(empty paths)", errCommitPaths, "Commit paths cannot be empty")
			assertErrEq(t, "PurgeWorktree(empty root)", errPurgeRoot, "Repository root is empty")
			assertErrEq(t, "PRDetail(0)", errPRNum, "Invalid PR number: 0")
			assertErrEq(t, "MergePullRequest(invalid)", errMergeMethod, "Invalid merge method: invalid")
			assertErrEq(t, "StashApply(-1)", errStash, "Invalid stash index: -1")
			assertErrEq(t, "RestoreSnapshot(nil)", errSnap, "Snapshot cannot be empty")
			assertErrEq(t, "PartialPatch(invalid sel)", errLineSel, "Selected line numbers must start at 1 with a valid range")
		} else {
			assertEq(t, "ClassifyError.Title", f.Title, "本地与远端已分叉")
			assertEq(t, "ClassifyError.Hint", f.Hint, "选择变基或合并来拉取")
			assertErrEq(t, "CommitSelected(empty msg)", errCommitMsg, "提交信息不能为空")
			assertErrEq(t, "CommitSelected(empty paths)", errCommitPaths, "提交路径不能为空")
			assertErrEq(t, "PurgeWorktree(empty root)", errPurgeRoot, "仓库根目录为空")
			assertErrEq(t, "PRDetail(0)", errPRNum, "无效的 PR 编号: 0")
			assertErrEq(t, "MergePullRequest(invalid)", errMergeMethod, "无效的合并方式: invalid")
			assertErrEq(t, "StashApply(-1)", errStash, "无效的贮藏序号: -1")
			assertErrEq(t, "RestoreSnapshot(nil)", errSnap, "快照不能为空")
			assertErrEq(t, "PartialPatch(invalid sel)", errLineSel, "选择行号必须从 1 开始且范围有效")
		}
	}

	check("en")
	check("zh-Hans")
}

func assertEq(t *testing.T, label, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %q, want %q", label, got, want)
	}
}

func assertErrEq(t *testing.T, label string, err error, want string) {
	t.Helper()
	if err == nil || err.Error() != want {
		t.Errorf("%s err = %v, want %q", label, err, want)
	}
}
