// Package repocache 维护外部 Git 仓库的共享 bare mirror，并提供只读命令执行能力。
package repocache

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"mcode/internal/filelock"
	"mcode/internal/procattr"
)

const (
	cloneTimeout  = 120 * time.Second
	fetchTimeout  = 120 * time.Second
	queryTimeout  = 30 * time.Second
	fetchTTL      = 10 * time.Minute
	stampName     = "mcode-fetched"
	usedStampName = "mcode-used"
	maxArgs       = 64
)

// ErrInvalidInput 表示仓库标识或 git 参数校验失败。
var ErrInvalidInput = errors.New("repocache: invalid input")

var repoSegmentRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

var allowedSubcommands = map[string]bool{
	"log":          true,
	"show":         true,
	"diff":         true,
	"grep":         true,
	"ls-tree":      true,
	"rev-parse":    true,
	"rev-list":     true,
	"cat-file":     true,
	"blame":        true,
	"shortlog":     true,
	"for-each-ref": true,
	"show-ref":     true,
}

var forbiddenArgPrefixes = []string{
	"--output",
	"--exec",
	"--upload-pack",
	"--git-dir",
	"--work-tree",
	"--open-files-in-pager",
	"-O",
	"--ext-diff",
	"--textconv",
	"--no-index",
	"--contents",
	"--orderfile",
	"--ignore-revs-file",
	"--pathspec-from-file",
	"--file",
}

// 工具在沙箱外运行，不能让参数读到 mirror 以外的文件。
var forbiddenPathArgRe = regexp.MustCompile(`(^|[=:,]|^-[A-Za-z0-9]+)([/~\\]|[A-Za-z]:[/\\])`)

type Cache struct {
	Root      string
	Git       string
	RemoteURL func(host, path string) string
}

// ParseRepo 解析并严格校验外部仓库标识，接受 host/owner/repo 或 https://host/owner/repo[.git]。
func ParseRepo(raw string) (host, path string, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", fmt.Errorf("%w: repo must not be empty", ErrInvalidInput)
	}
	if idx := strings.Index(s, "://"); idx >= 0 {
		scheme := s[:idx]
		if scheme != "https" {
			return "", "", fmt.Errorf("%w: unsupported scheme %q", ErrInvalidInput, scheme)
		}
		s = s[idx+3:]
	} else if strings.ContainsAny(s, ":@") {
		return "", "", fmt.Errorf("%w: invalid repo %q", ErrInvalidInput, raw)
	}

	s = strings.TrimRight(s, "/")
	s = strings.TrimSuffix(s, ".git")
	if strings.HasSuffix(s, "/") {
		return "", "", fmt.Errorf("%w: invalid repo %q", ErrInvalidInput, raw)
	}

	parts := strings.Split(s, "/")
	if len(parts) < 3 || len(parts) > 5 {
		return "", "", fmt.Errorf("%w: repo must contain host and 2 to 4 path segments", ErrInvalidInput)
	}

	host = parts[0]
	if !strings.Contains(host, ".") || strings.Contains(host, "..") || !repoSegmentRe.MatchString(host) {
		return "", "", fmt.Errorf("%w: invalid host %q", ErrInvalidInput, host)
	}

	for _, seg := range parts[1:] {
		if strings.Contains(seg, "..") || !repoSegmentRe.MatchString(seg) {
			return "", "", fmt.Errorf("%w: invalid path segment %q", ErrInvalidInput, seg)
		}
	}
	return host, strings.Join(parts[1:], "/"), nil
}

// Run 确保共享 bare mirror 就绪后执行只读 git 查询命令并返回标准输出。
func (c *Cache) Run(ctx context.Context, repo string, args []string, forceFetch bool) ([]byte, error) {
	if c == nil || strings.TrimSpace(c.Root) == "" {
		return nil, errors.New("repocache: cache root is not configured")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	host, path, err := ParseRepo(repo)
	if err != nil {
		return nil, err
	}
	if err := validateGitArgs(args); err != nil {
		return nil, err
	}

	mirrorDir := filepath.Join(c.Root, host, filepath.FromSlash(path)+".git")
	fetchErrLine, err := c.ensureMirror(ctx, mirrorDir, c.remoteURL(host, path), forceFetch)
	if err != nil {
		return nil, err
	}

	queryCtx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()

	cmdArgs := make([]string, 0, len(args)+2)
	cmdArgs = append(cmdArgs, "--no-pager", "--git-dir="+mirrorDir)
	cmdArgs = append(cmdArgs, args...)

	out, err := c.execGit(queryCtx, mirrorDir, cmdArgs...)
	if err != nil {
		return nil, err
	}
	if fetchErrLine != "" {
		prefixed := make([]byte, 0, len(fetchErrLine)+len(out))
		prefixed = append(prefixed, fetchErrLine...)
		prefixed = append(prefixed, out...)
		return prefixed, nil
	}
	return out, nil
}

func validateGitArgs(args []string) error {
	if len(args) < 1 || len(args) > maxArgs {
		return fmt.Errorf("%w: args length must be between 1 and %d", ErrInvalidInput, maxArgs)
	}
	if !allowedSubcommands[args[0]] {
		return fmt.Errorf("%w: subcommand %q is not allowed", ErrInvalidInput, args[0])
	}
	for _, arg := range args {
		if arg == "-c" || arg == "-f" {
			return fmt.Errorf("%w: argument %q is not allowed", ErrInvalidInput, arg)
		}
		if forbiddenPathArgRe.MatchString(arg) || strings.Contains(arg, "../") || strings.Contains(arg, `..\`) {
			return fmt.Errorf("%w: argument %q is not allowed", ErrInvalidInput, arg)
		}
		for _, prefix := range forbiddenArgPrefixes {
			if strings.HasPrefix(arg, prefix) {
				return fmt.Errorf("%w: argument %q is not allowed", ErrInvalidInput, arg)
			}
		}
	}
	return nil
}

func (c *Cache) gitBin() string {
	if strings.TrimSpace(c.Git) != "" {
		return c.Git
	}
	return "git"
}

func (c *Cache) remoteURL(host, path string) string {
	if c.RemoteURL != nil {
		return c.RemoteURL(host, path)
	}
	return fmt.Sprintf("https://%s/%s.git", host, path)
}

func (c *Cache) ensureMirror(ctx context.Context, mirrorDir, remoteURL string, forceFetch bool) (string, error) {
	stampPath := filepath.Join(mirrorDir, stampName)
	usedPath := filepath.Join(mirrorDir, usedStampName)
	if mirrorExists(mirrorDir) && !isPartialMirror(mirrorDir) && !forceFetch && !stampExpired(stampPath) {
		_ = touchUsedStamp(usedPath)
		return "", nil
	}

	if err := os.MkdirAll(filepath.Dir(mirrorDir), 0o755); err != nil {
		return "", fmt.Errorf("create mirror parent dir: %w", err)
	}
	lock, err := filelock.Acquire(mirrorDir + ".lock")
	if err != nil {
		return "", fmt.Errorf("acquire mirror lock: %w", err)
	}
	defer func() { _ = lock.Close() }()

	if !mirrorExists(mirrorDir) {
		if err := c.cloneMirror(ctx, mirrorDir, remoteURL); err != nil {
			return "", err
		}
		if err := touchStamp(stampPath); err != nil {
			return "", fmt.Errorf("write fetch stamp: %w", err)
		}
		_ = touchUsedStamp(usedPath)
		return "", nil
	}

	if isPartialMirror(mirrorDir) {
		warn, err := c.replaceMirror(ctx, mirrorDir, remoteURL)
		if err != nil {
			return "", err
		}
		if warn != "" {
			_ = touchUsedStamp(usedPath)
			return warn, nil
		}
		if err := touchStamp(stampPath); err != nil {
			return "", fmt.Errorf("write fetch stamp: %w", err)
		}
		_ = touchUsedStamp(usedPath)
		return "", nil
	}

	if !forceFetch && !stampExpired(stampPath) {
		_ = touchUsedStamp(usedPath)
		return "", nil
	}

	if err := c.fetchMirror(ctx, mirrorDir); err != nil {
		_ = touchUsedStamp(usedPath)
		return "warning: fetch failed (using cached mirror): " + singleLineError(err) + "\n", nil
	}
	if err := touchStamp(stampPath); err != nil {
		return "", fmt.Errorf("write fetch stamp: %w", err)
	}
	_ = touchUsedStamp(usedPath)
	return "", nil
}

func (c *Cache) cloneMirror(ctx context.Context, mirrorDir, remoteURL string) error {
	tmpDir := fmt.Sprintf("%s.tmp-%d", mirrorDir, os.Getpid())
	if err := c.cloneMirrorTo(ctx, tmpDir, remoteURL); err != nil {
		return err
	}
	if err := os.Rename(tmpDir, mirrorDir); err != nil {
		_ = os.RemoveAll(tmpDir)
		return fmt.Errorf("rename mirror: %w", err)
	}
	return nil
}

// replaceMirror 将旧版 blob:none 稀疏镜像重拉为完整 bare 镜像，拉取失败时保留旧镜像并降级告警。
func (c *Cache) replaceMirror(ctx context.Context, mirrorDir, remoteURL string) (string, error) {
	tmpDir := fmt.Sprintf("%s.tmp-%d", mirrorDir, os.Getpid())
	if err := c.cloneMirrorTo(ctx, tmpDir, remoteURL); err != nil {
		return "warning: re-clone partial mirror failed (using cached mirror): " + singleLineError(err) + "\n", nil
	}

	backupDir := fmt.Sprintf("%s.old-%d", mirrorDir, os.Getpid())
	_ = os.RemoveAll(backupDir)
	if err := os.Rename(mirrorDir, backupDir); err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", fmt.Errorf("backup partial mirror: %w", err)
	}
	if err := os.Rename(tmpDir, mirrorDir); err != nil {
		_ = os.Rename(backupDir, mirrorDir)
		_ = os.RemoveAll(tmpDir)
		return "", fmt.Errorf("replace mirror: %w", err)
	}
	_ = os.RemoveAll(backupDir)
	return "", nil
}

func (c *Cache) cloneMirrorTo(ctx context.Context, targetDir, remoteURL string) error {
	cloneCtx, cancel := context.WithTimeout(ctx, cloneTimeout)
	defer cancel()

	_ = os.RemoveAll(targetDir)
	cleanup := func() {
		_ = os.RemoveAll(targetDir)
	}

	if _, err := c.execGit(cloneCtx, "", "clone", "--bare", remoteURL, targetDir); err != nil {
		cleanup()
		return err
	}
	if _, err := c.execGit(cloneCtx, "", "--git-dir="+targetDir, "config", "remote.origin.fetch", "+refs/heads/*:refs/heads/*"); err != nil {
		cleanup()
		return err
	}
	return nil
}

func (c *Cache) fetchMirror(ctx context.Context, mirrorDir string) error {
	fetchCtx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	_, err := c.execGit(fetchCtx, "", "--git-dir="+mirrorDir, "fetch", "--prune", "--tags", "origin")
	return err
}

func (c *Cache) execGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := procattr.HideWindow(exec.CommandContext(ctx, c.gitBin(), args...))
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = gitEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errText := strings.TrimSpace(stderr.String())
		if errText != "" {
			return nil, fmt.Errorf("git %s: %w: %s", args[0], err, errText)
		}
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return stdout.Bytes(), nil
}

func gitEnv() []string {
	overrides := map[string]string{
		"GIT_TERMINAL_PROMPT": "0",
		"GIT_PAGER":           "cat",
		"PAGER":               "cat",
		"GIT_CONFIG_NOSYSTEM": "1",
	}
	base := os.Environ()
	env := make([]string, 0, len(base)+len(overrides))
	for _, kv := range base {
		key, _, ok := strings.Cut(kv, "=")
		if ok {
			if _, replaced := overrides[key]; replaced {
				continue
			}
		}
		env = append(env, kv)
	}
	for k, v := range overrides {
		env = append(env, k+"="+v)
	}
	return env
}

func mirrorExists(mirrorDir string) bool {
	info, err := os.Stat(filepath.Join(mirrorDir, "HEAD"))
	return err == nil && !info.IsDir()
}

// isPartialMirror 检测已有镜像是否仍带有 partial clone / promisor 配置。
func isPartialMirror(mirrorDir string) bool {
	data, err := os.ReadFile(filepath.Join(mirrorDir, "config"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "[") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		val = strings.TrimSpace(val)
		if (key == "partialclonefilter" && val != "") || (key == "promisor" && strings.EqualFold(val, "true")) {
			return true
		}
	}
	return false
}

func stampExpired(stampPath string) bool {
	info, err := os.Stat(stampPath)
	if err != nil {
		return true
	}
	return info.ModTime().Before(time.Now().Add(-fetchTTL))
}

func touchStamp(stampPath string) error {
	now := time.Now()
	if err := os.WriteFile(stampPath, []byte(now.UTC().Format(time.RFC3339Nano)+"\n"), 0o644); err != nil {
		return err
	}
	return os.Chtimes(stampPath, now, now)
}

func touchUsedStamp(stampPath string) error {
	now := time.Now()
	if err := os.Chtimes(stampPath, now, now); err == nil {
		return nil
	}
	return touchStamp(stampPath)
}

func singleLineError(err error) string {
	s := strings.ReplaceAll(err.Error(), "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}
