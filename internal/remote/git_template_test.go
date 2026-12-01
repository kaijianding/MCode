package remote

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// 模板仓在进程内每种只建一次，测试拷贝使用：每次重建仓库要起 5~7 个 git 子进程，
// 并发全量测试时这部分开销被放大。模板里不放 worktree、remote、alternates，
// 因为这些会写绝对路径，拷贝后会指向模板目录。
var (
	gitTemplateRoot = sync.OnceValues(func() (string, error) {
		return os.MkdirTemp("", "mcode-remote-git-template-")
	})
	gitTemplates sync.Map // 模板名 -> func() (string, error)
)

// removeGitTemplates 供 TestMain 在全部测试结束后清理模板目录。
func removeGitTemplates() {
	if root, err := gitTemplateRoot(); err == nil {
		_ = os.RemoveAll(root)
	}
}

// templateGit 在 dir 内依次执行 git 命令，任一失败即返回。
func templateGit(dir string, cmds ...[]string) error {
	for _, args := range cmds {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		c := exec.CommandContext(ctx, "git", args...)
		c.Dir = dir
		c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
		out, err := c.CombinedOutput()
		cancel()
		if err != nil {
			return fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, out)
		}
	}
	return nil
}

// copyGitTemplate 返回 t.TempDir() 下 name 模板的一份独立拷贝；首次调用时用 build 在模板目录内建仓。
func copyGitTemplate(t *testing.T, name string, build func(dir string) error) string {
	t.Helper()
	v, _ := gitTemplates.LoadOrStore(name, sync.OnceValues(func() (string, error) {
		root, err := gitTemplateRoot()
		if err != nil {
			return "", err
		}
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		return dir, build(dir)
	}))
	src, err := v.(func() (string, error))()
	if err != nil {
		t.Fatalf("建立 git 模板仓 %s 失败: %v", name, err)
	}
	dst := t.TempDir()
	if err := copyTree(src, dst); err != nil {
		t.Fatalf("拷贝 git 模板仓 %s 失败: %v", name, err)
	}
	return dst
}

// copyTree 递归拷贝并保留权限位（os.CopyFS 会丢掉 git 对象的只读位）。
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm()|0o700)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
}

// 带一次提交（base.txt）并切到 main-test 分支的仓库，供 setupGitOpsBackend / setupGitWorkDirBackend 使用。
func gitOpsRepoDir(t *testing.T) string {
	t.Helper()
	return copyGitTemplate(t, "git-ops", func(dir string) error {
		if err := templateGit(dir,
			[]string{"init"},
			[]string{"config", "user.name", "test-user"},
			[]string{"config", "user.email", "test@localhost"},
		); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "base.txt"), []byte("baseline\n"), 0o644); err != nil {
			return err
		}
		return templateGit(dir,
			[]string{"add", "base.txt"},
			[]string{"commit", "-m", "initial commit"},
			[]string{"checkout", "-b", "main-test"},
		)
	})
}

// reviewRepoDir 返回审阅测试用仓库：born 时带 a.go 的 base 提交；revert 时再多一次 "hunk base" 提交（a.go 为 reviewRevertOld）。
func reviewRepoDir(t *testing.T, name string, born, revert bool) string {
	t.Helper()
	return copyGitTemplate(t, name, func(dir string) error {
		if err := templateGit(dir,
			[]string{"init"},
			[]string{"config", "user.name", "review"},
			[]string{"config", "user.email", "review@localhost"},
		); err != nil || !born {
			return err
		}
		write := func(text string) error {
			return os.WriteFile(filepath.Join(dir, "a.go"), []byte(text), 0o600)
		}
		if err := write("package old\n"); err != nil {
			return err
		}
		if err := templateGit(dir, []string{"add", "--", "."}, []string{"commit", "-m", "base"}); err != nil || !revert {
			return err
		}
		if err := write(reviewRevertOld); err != nil {
			return err
		}
		return templateGit(dir, []string{"add", "--", "a.go"}, []string{"commit", "-m", "hunk base"})
	})
}
