package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReviewFilesBatchSizes(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	run := func(input string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = root
		cmd.Stdin = strings.NewReader(input)
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run("", "init")
	write("mod.txt", "12345\n")
	write("del.txt", "abc\n")
	run("", "add", ".")
	run("", "commit", "-m", "base")
	write("mod.txt", "1234567890\n")
	write("add.txt", "xy\n")
	if err := os.Remove(filepath.Join(root, "del.txt")); err != nil {
		t.Fatal(err)
	}
	run("", "add", "-A")
	run("", "commit", "-m", "head")

	r := NewRunner("git", 2)
	files, err := r.ReviewFiles(ctx, root, "HEAD~1", "HEAD", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][2]int64{"mod.txt": {6, 11}, "add.txt": {0, 3}, "del.txt": {4, 0}}
	if len(files) != len(want) {
		t.Fatalf("文件数: %+v", files)
	}
	for _, f := range files {
		w, ok := want[f.Path]
		if !ok || f.OldSize != w[0] || f.NewSize != w[1] || f.Missing || f.TooLarge {
			t.Fatalf("大小不符 %s: %+v 期望 %v", f.Path, f, w)
		}
	}

	base := run("", "rev-parse", "HEAD")
	head := run("100644 blob "+strings.Repeat("1", 40)+"\tmissing.txt\n", "mktree", "--missing")
	files, err = r.ReviewFiles(ctx, root, base, head, nil)
	if err != nil {
		t.Fatal(err)
	}
	var missing bool
	for _, f := range files {
		if f.Path == "missing.txt" {
			missing = f.Missing
		}
	}
	if !missing {
		t.Fatalf("缺 blob 未标记: %+v", files)
	}
}
