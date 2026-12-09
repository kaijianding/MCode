package git

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestDiffBinaryAndDiffNames_CheckpointAndBinary(t *testing.T) {
	t.Parallel()
	runner, dir := newRevertTestRepo(t)
	ctx := context.Background()

	writeTestFile(t, dir, "a.txt", "alpha\n")
	runTestGit(t, dir, "add", "a.txt")
	runTestGit(t, dir, "commit", "-q", "-m", "base")

	startRef := CheckpointRef("th-bin", "turn-1") + "/start"
	endRef := CheckpointRef("th-bin", "turn-1") + "/end"
	startSHA, err := runner.Checkpoint(ctx, dir, startRef, "start")
	if err != nil {
		t.Fatalf("Checkpoint start: %v", err)
	}

	writeTestFile(t, dir, "a.txt", "alpha\nbeta\n")
	binBytes := []byte{0x00, 0x01, 0x02, 0xfe, 0xff, 0x10}
	if err := os.WriteFile(filepath.Join(dir, "img.bin"), binBytes, 0o644); err != nil {
		t.Fatalf("write binary: %v", err)
	}
	endSHA, err := runner.Checkpoint(ctx, dir, endRef, "end")
	if err != nil {
		t.Fatalf("Checkpoint end: %v", err)
	}

	names, err := runner.DiffNames(ctx, dir, startSHA, endSHA, nil)
	if err != nil {
		t.Fatalf("DiffNames: %v", err)
	}
	if strings.Join(names, ",") != "a.txt,img.bin" {
		t.Fatalf("DiffNames = %v, want [a.txt img.bin]", names)
	}

	patch, err := runner.DiffBinary(ctx, dir, startSHA, endSHA, []string{"img.bin"})
	if err != nil {
		t.Fatalf("DiffBinary: %v", err)
	}
	if !bytes.Contains(patch, []byte("GIT binary patch")) {
		t.Fatalf("期望包含 GIT binary patch，实得:\n%s", string(patch))
	}

	// 将二进制补丁提交到 HEAD，不改动工作区其它文件。
	res, err := runner.CommitPatchesOnHead(ctx, dir, [][]byte{patch}, "add binary")
	if err != nil {
		t.Fatalf("CommitPatchesOnHead binary: %v", err)
	}
	if res.SHA == "" {
		t.Fatal("期望生成包含二进制文件的提交")
	}
	if len(res.Paths) != 1 || res.Paths[0] != "img.bin" {
		t.Fatalf("res.Paths = %v, want [img.bin]", res.Paths)
	}
}

func TestCommitPatchesOnHeadWithOptions_FoldAndRevert(t *testing.T) {
	t.Parallel()
	runner, dir := newRevertTestRepo(t)
	ctx := context.Background()

	// 初始提交：a.txt 三行，b.txt 待用户暂存。
	writeTestFile(t, dir, "a.txt", "line 1: base\nline 2: base\nline 3: base\n")
	writeTestFile(t, dir, "b.txt", "b0\n")
	runTestGit(t, dir, "add", "a.txt", "b.txt")
	runTestGit(t, dir, "commit", "-q", "-m", "base commit")
	baseHead := runTestGit(t, dir, "rev-parse", "HEAD")

	// 用户预先在 b.txt 暂存了改动，并在 a.txt 第 1 行留有未提交修改。
	writeTestFile(t, dir, "b.txt", "b-staged\n")
	runTestGit(t, dir, "add", "b.txt")
	writeTestFile(t, dir, "a.txt", "line 1: user-dirty\nline 2: base\nline 3: base\n")

	// 第 1 轮：start 检查点 -> 代理修改 a.txt 第 3 行 -> end 检查点。
	start1, err := runner.Checkpoint(ctx, dir, CheckpointRef("th-fold", "t1")+"/start", "s1")
	if err != nil {
		t.Fatalf("Checkpoint s1: %v", err)
	}
	writeTestFile(t, dir, "a.txt", "line 1: user-dirty\nline 2: base\nline 3: agent-1\n")
	end1, err := runner.Checkpoint(ctx, dir, CheckpointRef("th-fold", "t1")+"/end", "e1")
	if err != nil {
		t.Fatalf("Checkpoint e1: %v", err)
	}
	patch1, err := runner.DiffBinary(ctx, dir, start1, end1, []string{"a.txt"})
	if err != nil {
		t.Fatalf("DiffBinary t1: %v", err)
	}

	// LockHead 并发加锁不与内部 repoLocks 死锁。
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			unlock := LockHead(dir)
			_, _ = runner.RevParse(ctx, dir, "HEAD")
			unlock()
		}()
	}
	wg.Wait()

	unlock := LockHead(dir)
	res1, err := runner.CommitPatchesOnHeadWithOptions(ctx, dir, [][]byte{patch1}, "feat: turn 1", CommitPatchOptions{})
	unlock()
	if err != nil {
		t.Fatalf("CommitPatchesOnHeadWithOptions t1: %v", err)
	}
	if res1.SHA == "" || len(res1.Conflicts) > 0 {
		t.Fatalf("t1 提交异常: %+v", res1)
	}
	if got := runTestGit(t, dir, "cat-file", "-p", res1.SHA+":a.txt"); got != "line 1: base\nline 2: base\nline 3: agent-1" {
		t.Fatalf("t1 提交内容意外包含用户未提交第 1 行:\n%s", got)
	}

	// 第 2 轮：代理继续改第 3 行为 agent-2，折叠进基线 baseHead。
	start2, err := runner.Checkpoint(ctx, dir, CheckpointRef("th-fold", "t2")+"/start", "s2")
	if err != nil {
		t.Fatalf("Checkpoint s2: %v", err)
	}
	writeTestFile(t, dir, "a.txt", "line 1: user-dirty\nline 2: base\nline 3: agent-2\n")
	end2, err := runner.Checkpoint(ctx, dir, CheckpointRef("th-fold", "t2")+"/end", "e2")
	if err != nil {
		t.Fatalf("Checkpoint e2: %v", err)
	}
	patch2, err := runner.DiffBinary(ctx, dir, start2, end2, []string{"a.txt"})
	if err != nil {
		t.Fatalf("DiffBinary t2: %v", err)
	}
	res2, err := runner.CommitPatchesOnHeadWithOptions(ctx, dir, [][]byte{patch2}, "feat: folded", CommitPatchOptions{FoldParent: baseHead})
	if err != nil {
		t.Fatalf("CommitPatchesOnHeadWithOptions t2: %v", err)
	}
	if res2.SHA == "" || res2.FoldedReverted {
		t.Fatalf("t2 期望折叠提交成功，实得 %+v", res2)
	}
	if parents, err := runner.CommitParents(ctx, dir, res2.SHA); err != nil || len(parents) != 1 || parents[0] != baseHead {
		t.Fatalf("t2 折叠提交父节点 = %v, want [%s] (err=%v)", parents, baseHead, err)
	}
	if got := runTestGit(t, dir, "cat-file", "-p", res2.SHA+":a.txt"); got != "line 1: base\nline 2: base\nline 3: agent-2" {
		t.Fatalf("t2 提交内容不符合预期:\n%s", got)
	}
	// 用户未提交第 1 行和暂存区 b.txt 均保持原样。
	if got := readTestFile(t, dir, "a.txt"); got != "line 1: user-dirty\nline 2: base\nline 3: agent-2\n" {
		t.Fatalf("工作区 a.txt 被改写:\n%s", got)
	}
	if cached := runTestGit(t, dir, "diff", "--cached", "b.txt"); !strings.Contains(cached, "b-staged") {
		t.Fatalf("b.txt 暂存区丢失: %s", cached)
	}

	// 第 3 轮：代理把第 3 行改回 base，与 baseHead 树一致时回退到 baseHead。
	start3, err := runner.Checkpoint(ctx, dir, CheckpointRef("th-fold", "t3")+"/start", "s3")
	if err != nil {
		t.Fatalf("Checkpoint s3: %v", err)
	}
	writeTestFile(t, dir, "a.txt", "line 1: user-dirty\nline 2: base\nline 3: base\n")
	end3, err := runner.Checkpoint(ctx, dir, CheckpointRef("th-fold", "t3")+"/end", "e3")
	if err != nil {
		t.Fatalf("Checkpoint e3: %v", err)
	}
	patch3, err := runner.DiffBinary(ctx, dir, start3, end3, []string{"a.txt"})
	if err != nil {
		t.Fatalf("DiffBinary t3: %v", err)
	}
	res3, err := runner.CommitPatchesOnHeadWithOptions(ctx, dir, [][]byte{patch3}, "feat: reverted", CommitPatchOptions{FoldParent: baseHead})
	if err != nil {
		t.Fatalf("CommitPatchesOnHeadWithOptions t3: %v", err)
	}
	if !res3.FoldedReverted || res3.SHA != "" {
		t.Fatalf("t3 期望 FoldedReverted=true 且 SHA 空，实得 %+v", res3)
	}
	if headNow := runTestGit(t, dir, "rev-parse", "HEAD"); headNow != baseHead {
		t.Fatalf("t3 HEAD = %s, want %s", headNow, baseHead)
	}
	if cached := runTestGit(t, dir, "diff", "--cached", "b.txt"); !strings.Contains(cached, "b-staged") {
		t.Fatalf("t3 后 b.txt 暂存区丢失: %s", cached)
	}
}

func TestCommitPatchesOnHead_CheckpointWithBinarySelfContained(t *testing.T) {
	t.Parallel()
	runner, dir := newRevertTestRepo(t)
	ctx := context.Background()

	writeTestFile(t, dir, "a.txt", "line 1: base\nline 2: base\nline 3: base\n")
	runTestGit(t, dir, "add", "a.txt")
	runTestGit(t, dir, "commit", "-q", "-m", "base")

	// 用户预先修改第 1 行（仍在 -U3 上下文内，直接 apply 会失败，必须借助检查点 blob 做三方合并）。
	writeTestFile(t, dir, "a.txt", "line 1: user-dirty\nline 2: base\nline 3: base\n")

	startSHA, err := runner.Checkpoint(ctx, dir, CheckpointRef("th-adj", "t1")+"/start", "s1")
	if err != nil {
		t.Fatalf("Checkpoint start: %v", err)
	}
	writeTestFile(t, dir, "a.txt", "line 1: user-dirty\nline 2: base\nline 3: agent-edit\n")
	if err := os.WriteFile(filepath.Join(dir, "asset.bin"), []byte{0x00, 0x7f, 0x80, 0xff}, 0o644); err != nil {
		t.Fatalf("write binary: %v", err)
	}
	endSHA, err := runner.Checkpoint(ctx, dir, CheckpointRef("th-adj", "t1")+"/end", "e1")
	if err != nil {
		t.Fatalf("Checkpoint end: %v", err)
	}
	patch, err := runner.DiffBinary(ctx, dir, startSHA, endSHA, []string{"a.txt", "asset.bin"})
	if err != nil {
		t.Fatalf("DiffBinary: %v", err)
	}

	res, err := runner.CommitPatchesOnHead(ctx, dir, [][]byte{patch}, "feat: non-adjacent edit + binary")
	if err != nil {
		t.Fatalf("CommitPatchesOnHead: %v", err)
	}
	if res.SHA == "" || len(res.Conflicts) > 0 {
		t.Fatalf("期望干净三方提交成功，实得 %+v", res)
	}
	if got := runTestGit(t, dir, "cat-file", "-p", res.SHA+":a.txt"); got != "line 1: base\nline 2: base\nline 3: agent-edit" {
		t.Fatalf("三方合并结果不对:\n%s", got)
	}

	// 删除独立检查点仓库后，主仓库对象库必须完全自足，git fsck 通过。
	if err := os.RemoveAll(filepath.Join(dir, ".git", "mcode")); err != nil {
		t.Fatalf("remove checkpoints store: %v", err)
	}
	runTestGit(t, dir, "fsck", "--strict")
}
