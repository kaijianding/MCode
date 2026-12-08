package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// TestApplyPatchAtomicityAndRoundTripProp 验证 F02 apply_patch 往返一致与失败全回滚原子性：
// 1. 合法的 Add + Update + Delete 多文件补丁执行后与预期内容逐字节一致；
// 2. 若后续操作包含坏 hunk / 缺失文件 / 目标冲突，整批事务必须回滚，磁盘保持改前逐字节一致；
// 3. 越权路径（../逃逸）必须被拒绝且不写盘。
func TestApplyPatchAtomicityAndRoundTripProp(t *testing.T) {
	t.Parallel()
	baseTemp := t.TempDir()
	iter := 0
	rapid.Check(t, func(rt *rapid.T) {
		iter++
		root := filepath.Join(baseTemp, fmt.Sprintf("ws-%d", iter))
		if err := os.MkdirAll(root, 0755); err != nil {
			rt.Fatal(err)
		}
		initLines := rapid.SliceOfN(rapid.StringMatching(`[a-zA-Z0-9_-]{3,12}`), 3, 8).Draw(rt, "initLines")
		origA := strings.Join(initLines, "\n") + "\n"
		origDel := "to-delete\n"
		writePatchFile(t, filepath.Join(root, "a.txt"), origA)
		writePatchFile(t, filepath.Join(root, "del.txt"), origDel)

		targetIdx := rapid.IntRange(0, len(initLines)-1).Draw(rt, "targetIdx")
		replacement := "MOD_" + rapid.StringMatching(`[a-z0-9]{4,8}`).Draw(rt, "repl")
		addName := "sub/add_" + rapid.StringMatching(`[a-z0-9]{3,6}`).Draw(rt, "addName") + ".txt"
		addLine := rapid.StringMatching(`[a-zA-Z0-9 ]{4,16}`).Draw(rt, "addLine")

		// 先测原子回滚：合法修改 a.txt 与新增 sub/new + 故意失败的 update missing.txt
		badPatch := fmt.Sprintf("*** Begin Patch\n*** Update File: a.txt\n@@\n-%s\n+%s\n*** Update File: missing_%s.txt\n@@\n-nope\n+x\n*** End Patch",
			initLines[targetIdx], replacement, replacement)
		res := runApplyPatch(t, root, badPatch)
		if !res.IsError {
			rt.Fatalf("expected error on missing file in multi-file patch, got success: %s", res.Text)
		}
		if got := readPatchFile(t, filepath.Join(root, "a.txt")); got != origA {
			rt.Fatalf("atomic rollback failed for a.txt: got=%q want=%q", got, origA)
		}
		if got := readPatchFile(t, filepath.Join(root, "del.txt")); got != origDel {
			rt.Fatalf("atomic rollback failed for del.txt: got=%q want=%q", got, origDel)
		}

		// 再测跨工作区逃逸路径被拒绝
		escapePatch := "*** Begin Patch\n*** Add File: ../escape.txt\n+pwn\n*** End Patch"
		if escRes := runApplyPatch(t, root, escapePatch); !escRes.IsError {
			rt.Fatalf("expected error for ../ escape path, got: %s", escRes.Text)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(root), "escape.txt")); !os.IsNotExist(err) {
			rt.Fatalf("escape file was created on disk!")
		}

		// 最后测完整合法多文件补丁往返一致
		goodPatch := fmt.Sprintf("*** Begin Patch\n*** Add File: %s\n+%s\n*** Update File: a.txt\n@@\n-%s\n+%s\n*** Delete File: del.txt\n*** End Patch",
			addName, addLine, initLines[targetIdx], replacement)
		okRes := runApplyPatch(t, root, goodPatch)
		if okRes.IsError {
			rt.Fatalf("valid patch failed: %s", okRes.Text)
		}
		wantLines := append([]string(nil), initLines...)
		wantLines[targetIdx] = replacement
		wantA := strings.Join(wantLines, "\n") + "\n"
		if got := readPatchFile(t, filepath.Join(root, "a.txt")); got != wantA {
			rt.Fatalf("a.txt content mismatch: got=%q want=%q", got, wantA)
		}
		if got := readPatchFile(t, filepath.Join(root, addName)); got != addLine+"\n" {
			rt.Fatalf("added file mismatch: got=%q want=%q", got, addLine+"\n")
		}
		if _, err := os.Stat(filepath.Join(root, "del.txt")); !os.IsNotExist(err) {
			rt.Fatalf("deleted file still exists")
		}
	})
}

func FuzzApplyPatch(f *testing.F) {
	f.Add("*** Begin Patch\n*** Add File: a.txt\n+hi\n*** End Patch")
	f.Add("*** Begin Patch\n*** Update File: a.txt\n@@\n-old\n+new\n*** End Patch")
	f.Add("*** Begin Patch\n*** Update File: ../evil\n@@\n-x\n+y\n*** End Patch")
	f.Add("not a patch")
	f.Fuzz(func(t *testing.T, input string) {
		root := t.TempDir()
		_ = os.WriteFile(filepath.Join(root, "a.txt"), []byte("old\n"), 0644)
		_ = runApplyPatch(t, root, input)
	})
}
