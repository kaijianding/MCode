package git

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestPRRebaseOntoBase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("成功", func(t *testing.T) {
		t.Parallel()
		runner, dir, bare := initSyncRemote(t)

		// 在另一个检出构造 fork PR 的原始提交并推到 refs/pull/10/head。
		other := initSecondaryCheckout(t, bare)
		runTestGit(t, other, "checkout", "-qb", "fork-pr")
		writeTestFile(t, other, "pr.txt", "from pr\n")
		runTestGit(t, other, "add", "pr.txt")
		runTestGit(t, other, "commit", "-qm", "fork pr commit")
		runTestGit(t, other, "push", "-q", "origin", "HEAD:refs/pull/10/head")

		// 在 worktree 检出 fork PR 并追加一个本地提交。
		wtPath := filepath.Join(t.TempDir(), "pr-10")
		if err := runner.PRCheckoutWorktree(ctx, dir, wtPath, ForgeGitHub, 10, "", true); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, wtPath, "followup.txt", "followup\n")
		runTestGit(t, wtPath, "add", "followup.txt")
		runTestGit(t, wtPath, "commit", "-qm", "agent followup")

		// 模拟远端 main 已合并该 PR（含 pr.txt）。
		runTestGit(t, other, "checkout", "-q", "--detach", "origin/main")
		writeTestFile(t, other, "pr.txt", "from pr\n")
		runTestGit(t, other, "add", "pr.txt")
		runTestGit(t, other, "commit", "-qm", "merged pr 10")
		runTestGit(t, other, "push", "-q", "origin", "HEAD:refs/heads/main")

		if err := runner.PRRebaseOntoBase(ctx, wtPath, 10, "main"); err != nil {
			t.Fatalf("PRRebaseOntoBase 失败: %v", err)
		}

		remoteLog := runTestGit(t, bare, "log", "-n", "1", "--format=%s", "refs/heads/main")
		if remoteLog != "agent followup" {
			t.Fatalf("远端 main 最新提交 = %q，期望 %q", remoteLog, "agent followup")
		}
	})

	t.Run("冲突时回滚", func(t *testing.T) {
		t.Parallel()
		runner, dir, bare := initSyncRemote(t)

		other := initSecondaryCheckout(t, bare)
		runTestGit(t, other, "checkout", "-qb", "fork-pr")
		writeTestFile(t, other, "conflict.txt", "pr line\n")
		runTestGit(t, other, "add", "conflict.txt")
		runTestGit(t, other, "commit", "-qm", "fork pr commit")
		runTestGit(t, other, "push", "-q", "origin", "HEAD:refs/pull/11/head")

		wtPath := filepath.Join(t.TempDir(), "pr-11")
		if err := runner.PRCheckoutWorktree(ctx, dir, wtPath, ForgeGitHub, 11, "", true); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, wtPath, "conflict.txt", "agent line\n")
		runTestGit(t, wtPath, "commit", "-qam", "agent change")
		origHead := runTestGit(t, wtPath, "rev-parse", "HEAD")

		// 远端 main 对同一文件同一行写入不同内容，制造 rebase 冲突。
		runTestGit(t, other, "checkout", "-q", "--detach", "origin/main")
		writeTestFile(t, other, "conflict.txt", "base line\n")
		runTestGit(t, other, "add", "conflict.txt")
		runTestGit(t, other, "commit", "-qm", "advance main")
		runTestGit(t, other, "push", "-q", "origin", "HEAD:refs/heads/main")

		err := runner.PRRebaseOntoBase(ctx, wtPath, 11, "main")
		if err == nil || !strings.Contains(err.Error(), "冲突") {
			t.Fatalf("err = %v，期望包含“冲突”", err)
		}
		if curHead := runTestGit(t, wtPath, "rev-parse", "HEAD"); curHead != origHead {
			t.Fatalf("HEAD = %s，期望回滚到 %s", curHead, origHead)
		}
		if status := runTestGit(t, wtPath, "status", "--porcelain"); status != "" {
			t.Fatalf("冲突中止后工作区不干净: %q", status)
		}
	})
}
