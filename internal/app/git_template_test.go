package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// 模板仓只在进程内建一次，每个测试拷一份：真实 git init/config/commit/push 在并发全量测试里
// 占了大部分准备时间，而这些步骤的结果对所有测试都一样。
// 模板根目录由 TestMain 在结束时通过 removeGitTemplates 删除。

var (
	gitTemplateRootDir   = sync.OnceValues(func() (string, error) { return os.MkdirTemp("", "mcode-app-git-template-") })
	emptyRepoTpl         = newGitTemplate("empty", buildEmptyRepoTemplate)
	baseRepoTpl          = newGitTemplate("base", buildBaseRepoTemplate)
	originRepoTpl        = newGitTemplate("origin", buildOriginRepoTemplate)
	commitMessageRepoTpl = newGitTemplate("commit-message", buildCommitMessageRepoTemplate)
)

// gitTemplate 的目录里，仓库固定在 repo/，带远端时裸仓在 origin.git/。
type gitTemplate struct {
	name  string
	build func(dir string) error
	once  func() (string, error)
}

func newGitTemplate(name string, build func(dir string) error) *gitTemplate {
	g := &gitTemplate{name: name, build: build}
	g.once = sync.OnceValues(func() (string, error) {
		root, err := gitTemplateRootDir()
		if err != nil {
			return "", err
		}
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		if err := build(dir); err != nil {
			return "", fmt.Errorf("构建 git 模板 %s: %w", name, err)
		}
		return dir, nil
	})
	return g
}

// copyTo 把模板内容拷进 dst（可以是已存在的空目录）。
func (g *gitTemplate) copyTo(dst string) error {
	src, err := g.once()
	if err != nil {
		return err
	}
	return os.CopyFS(dst, os.DirFS(src))
}

// copyForTest 拷到 t.TempDir() 并返回该目录。
func (g *gitTemplate) copyForTest(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	if err := g.copyTo(dst); err != nil {
		t.Fatalf("拷贝 git 模板 %s: %v", g.name, err)
	}
	return dst
}

func removeGitTemplates() {
	if root, err := gitTemplateRootDir(); err == nil {
		_ = os.RemoveAll(root)
	}
}

func templateGit(dir string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %v: %w: %s", args, err, out)
	}
	return nil
}

func templateGitOutput(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	return string(out), err
}

// 与 newClientRevertEnv 原先逐步执行的 init + config 一致：空仓库，没有任何提交。
func buildEmptyRepoTemplate(dir string) error {
	repo := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		return err
	}
	if err := templateGit(repo, "init"); err != nil {
		return err
	}
	for _, args := range [][]string{
		{"config", "user.name", "mcode tests"},
		{"config", "user.email", "mcode-tests@example.invalid"},
		{"config", "core.autocrlf", "false"},
	} {
		if err := templateGit(repo, args...); err != nil {
			return err
		}
	}
	return nil
}

// 与 branchClient 原先在空仓库上追加的步骤一致：改用户名并提交 file.txt。
func buildBaseRepoTemplate(dir string) error {
	if err := emptyRepoTpl.copyTo(dir); err != nil {
		return err
	}
	repo := filepath.Join(dir, "repo")
	if err := templateGit(repo, "config", "user.name", "测试"); err != nil {
		return err
	}
	if err := templateGit(repo, "config", "user.email", "test@example.com"); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(repo, "file.txt"), []byte("base\n"), 0o644); err != nil {
		return err
	}
	if err := templateGit(repo, "add", "file.txt"); err != nil {
		return err
	}
	return templateGit(repo, "commit", "-m", "base")
}

// 在 base 仓库上加本地裸远端 origin，并只推送当前分支；其余分支由各测试按需再推。
// remote.origin.url 写的是模板内的绝对路径，拷贝后必须由 setOriginURL 改写。
func buildOriginRepoTemplate(dir string) error {
	if err := baseRepoTpl.copyTo(dir); err != nil {
		return err
	}
	repo, bare := filepath.Join(dir, "repo"), filepath.Join(dir, "origin.git")
	if err := templateGit(repo, "init", "--bare", bare); err != nil {
		return err
	}
	if err := templateGit(repo, "remote", "add", "origin", bare); err != nil {
		return err
	}
	base, err := templateGitOutput(repo, "branch", "--show-current")
	if err != nil {
		return err
	}
	return templateGit(repo, "push", "origin", "HEAD:refs/heads/"+strings.TrimSpace(base))
}

// 与 initCommitMessageDiffRepo 原先的步骤一致；仓库直接位于模板目录根。
func buildCommitMessageRepoTemplate(dir string) error {
	for _, args := range [][]string{
		{"init"},
		{"config", "user.name", "Test"},
		{"config", "user.email", "test@example.com"},
	} {
		if err := templateGit(dir, args...); err != nil {
			return err
		}
	}
	for name, content := range map[string]string{"a.txt": "a0\n", "b.txt": "b0\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			return err
		}
	}
	if err := templateGit(dir, "add", "a.txt", "b.txt"); err != nil {
		return err
	}
	return templateGit(dir, "commit", "-m", "init")
}
