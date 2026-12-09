package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResetModes(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"soft", "mixed", "hard"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			r, dir := setupTestRepo(t)
			ctx := context.Background()
			p := filepath.Join(dir, "README.md")
			if err := os.WriteFile(p, []byte("changed\n"), 0644); err != nil {
				t.Fatal(err)
			}
			runGitOutput(t, r, dir, "commit", "-am", "change")
			if err := r.Reset(ctx, dir, "HEAD~1", mode); err != nil {
				t.Fatal(err)
			}
			out := runGitOutput(t, r, dir, "status", "--porcelain")
			if (mode == "hard") != (out == "") {
				t.Fatalf("状态：%q", out)
			}
			if mode == "soft" && !strings.HasPrefix(out, "M ") {
				t.Fatalf("状态：%q", out)
			}
			if mode == "mixed" && !strings.HasPrefix(out, " M") {
				t.Fatalf("状态：%q", out)
			}
		})
	}
	r, dir := setupTestRepo(t)
	if r.Reset(context.Background(), dir, "HEAD", "bad") == nil {
		t.Fatal("应拒绝非法模式")
	}
}

func TestSkipOpRebase(t *testing.T) {
	t.Parallel()
	r, dir := setupTestRepo(t)
	ctx := context.Background()
	branch := strings.TrimSpace(runGitOutput(t, r, dir, "branch", "--show-current"))
	runGitOutput(t, r, dir, "checkout", "-b", "side")
	p := filepath.Join(dir, "README.md")
	if err := os.WriteFile(p, []byte("side\n"), 0644); err != nil {
		t.Fatal(err)
	}
	runGitOutput(t, r, dir, "commit", "-am", "side")
	runGitOutput(t, r, dir, "checkout", branch)
	if err := os.WriteFile(p, []byte("main\n"), 0644); err != nil {
		t.Fatal(err)
	}
	runGitOutput(t, r, dir, "commit", "-am", "main")
	if err := r.Rebase(ctx, dir, "side"); err == nil {
		t.Fatal("应当冲突")
	}
	if err := r.SkipOp(ctx, dir); err != nil {
		t.Fatal(err)
	}
	state, err := r.OpState(ctx, dir)
	if err != nil || state.Kind != "" {
		t.Fatalf("跳过后状态：%+v %v", state, err)
	}
}
