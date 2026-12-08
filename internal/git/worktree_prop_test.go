package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"pgregory.net/rapid"
)

// TestWorktreeLifecycleInvariantsProp 验证 F07 Worktree 生命周期与路径守卫不变量：
// 1. 相对路径必定被拒绝且不污染仓库状态；
// 2. 合法 WorktreeAdd 后 WorktreeList 可见，存在未提交改动时非 force Remove 拒绝删除，force Remove 清理彻底。
func TestWorktreeLifecycleInvariantsProp(t *testing.T) {
	t.Parallel()
	runner, dir := setupTestRepo(t)
	ctx := context.Background()

	iter := 0
	rapid.Check(t, func(rt *rapid.T) {
		iter++
		rel := rapid.StringMatching(`[a-z0-9]{1,8}`).Draw(rt, "rel")
		if err := runner.WorktreeAdd(ctx, dir, rel, "br-"+rel, ""); err == nil {
			rt.Fatalf("expected error for relative path %q", rel)
		}

		wtDir := filepath.Join(t.TempDir(), fmt.Sprintf("wt-%d", iter))
		branch := fmt.Sprintf("prop-%d-%s", iter, rapid.StringMatching(`[a-z]{2,6}`).Draw(rt, "br"))
		if err := runner.WorktreeAdd(ctx, dir, wtDir, branch, ""); err != nil {
			rt.Fatalf("WorktreeAdd failed: %v", err)
		}

		normWT := normalizePath(t, wtDir)
		list, err := runner.WorktreeList(ctx, dir)
		if err != nil {
			rt.Fatalf("WorktreeList: %v", err)
		}
		found := false
		for _, wt := range list {
			if normalizePath(t, wt.Path) == normWT && wt.Branch == branch {
				found = true
				break
			}
		}
		if !found {
			rt.Fatalf("worktree %s (%s) missing after add", wtDir, branch)
		}

		if rapid.Bool().Draw(rt, "dirty") {
			if err := os.WriteFile(filepath.Join(wtDir, "uncommitted.txt"), []byte("dirty\n"), 0644); err != nil {
				rt.Fatalf("write dirty file: %v", err)
			}
			if err := runner.WorktreeRemove(ctx, dir, wtDir, false); err == nil {
				rt.Fatalf("expected non-force remove of dirty worktree to fail")
			}
		}

		if err := runner.WorktreeRemove(ctx, dir, wtDir, true); err != nil {
			rt.Fatalf("WorktreeRemove(force=true) failed: %v", err)
		}
		listAfter, err := runner.WorktreeList(ctx, dir)
		if err != nil {
			rt.Fatalf("WorktreeList after remove: %v", err)
		}
		for _, wt := range listAfter {
			if normalizePath(t, wt.Path) == normWT {
				rt.Fatalf("worktree %s remained after force remove", wtDir)
			}
		}
	})
}
