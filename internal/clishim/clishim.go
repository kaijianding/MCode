package clishim

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"mcode/internal/providers/loginenv"
)

// Marker 是写入 shim 脚本第二行的固定标记，用于识别并允许覆盖由 MCode 安装的脚本。
const Marker = "# Installed by MCode"

// ErrCanceled 表示用户在系统授权弹窗中取消了操作。
var ErrCanceled = errors.New("clishim: authorization canceled")

var (
	userHomeDirFunc = os.UserHomeDir
	loginEnvFunc    = loginenv.Environ
	systemBinDir    = "/usr/local/bin"
	runPrivileged   = defaultRunPrivileged
)

// BundlePath 在 exe 形如 <...>/X.app/Contents/MacOS/<name> 时返回 bundle、bin 与 true。
func BundlePath(exe string) (bundle, bin string, ok bool) {
	if exe == "" || strings.HasSuffix(exe, "/") || strings.HasSuffix(exe, string(filepath.Separator)) {
		return "", "", false
	}
	clean := filepath.Clean(exe)
	macosDir := filepath.Dir(clean)
	if filepath.Base(macosDir) != "MacOS" {
		return "", "", false
	}
	contentsDir := filepath.Dir(macosDir)
	if filepath.Base(contentsDir) != "Contents" {
		return "", "", false
	}
	bundleDir := filepath.Dir(contentsDir)
	base := filepath.Base(bundleDir)
	if !strings.HasSuffix(base, ".app") || base == ".app" {
		return "", "", false
	}
	return bundleDir, exe, true
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Script 生成安装到 PATH 的 POSIX sh 脚本。
// 非 -p/models 的调用交给 LaunchServices，避免绕过单实例锁再启动一个 GUI 进程。
func Script(bundle, bin string) string {
	return strings.Join([]string{
		"#!/bin/sh",
		Marker,
		fmt.Sprintf(`case "$1" in -p|models) exec %s "$@" ;; esac`, shellSingleQuote(bin)),
		"# Hand off GUI launches to LaunchServices to preserve single-instance behavior.",
		fmt.Sprintf(`exec open -a %s --args "$@"`, shellSingleQuote(bundle)),
		"",
	}, "\n")
}

func pathHasDir(pathEnv, dir, home string) bool {
	if pathEnv == "" || dir == "" {
		return false
	}
	want := filepath.Clean(dir)
	for _, entry := range strings.Split(pathEnv, ":") {
		if entry == "" {
			continue
		}
		if filepath.Clean(expandHomePrefix(entry, home)) == want {
			return true
		}
	}
	return false
}

func expandHomePrefix(p, home string) string {
	if home == "" {
		return p
	}
	switch {
	case p == "~":
		return home
	case strings.HasPrefix(p, "~/"):
		return filepath.Join(home, p[2:])
	case p == "$HOME":
		return home
	case strings.HasPrefix(p, "$HOME/"):
		return filepath.Join(home, p[len("$HOME/"):])
	default:
		return p
	}
}

func envPATH(env []string) string {
	for _, item := range env {
		if v, ok := strings.CutPrefix(item, "PATH="); ok {
			return v
		}
	}
	return ""
}

// Install 将 mcode 命令脚本安装到登录 shell PATH 中的 ~/.local/bin 或 /usr/local/bin。
func Install(exe string) (string, error) {
	bundle, bin, ok := BundlePath(exe)
	if !ok {
		return "", fmt.Errorf("clishim: executable is not inside an app bundle: %s", exe)
	}

	home, err := userHomeDirFunc()
	if err != nil {
		return "", fmt.Errorf("clishim: resolve user home: %w", err)
	}

	pathEnv := envPATH(loginEnvFunc())
	script := Script(bundle, bin)

	localBinDir := filepath.Join(home, ".local", "bin")
	if home != "" && pathHasDir(pathEnv, localBinDir, home) {
		target := filepath.Join(localBinDir, "mcode")
		if err := ensureCanOverwrite(target); err != nil {
			return "", err
		}
		if err := writeUserShim(localBinDir, target, script); err != nil {
			return "", err
		}
		return target, nil
	}

	target := filepath.Join(systemBinDir, "mcode")
	if err := ensureCanOverwrite(target); err != nil {
		return "", err
	}
	if err := writePrivilegedShim(target, script); err != nil {
		return "", err
	}
	return target, nil
}

func ensureCanOverwrite(target string) error {
	info, err := os.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("clishim: inspect existing %s: %w", target, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("clishim: refusing to overwrite non-regular file at %s", target)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return fmt.Errorf("clishim: read existing %s: %w", target, err)
	}
	if !strings.Contains(string(data), Marker) {
		return fmt.Errorf("clishim: refusing to overwrite existing file at %s", target)
	}
	return nil
}

func writeUserShim(dir, target, script string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("clishim: create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".mcode-shim-*")
	if err != nil {
		return fmt.Errorf("clishim: create temp file in %s: %w", dir, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.WriteString(script); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("clishim: write temp file %s: %w", tmpPath, err)
	}
	if err := tmp.Chmod(0o755); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("clishim: chmod temp file %s: %w", tmpPath, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("clishim: close temp file %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return fmt.Errorf("clishim: install %s: %w", target, err)
	}
	cleanup = false
	return nil
}

func writePrivilegedShim(target, script string) error {
	tmp, err := os.CreateTemp("", "mcode-shim-*")
	if err != nil {
		return fmt.Errorf("clishim: create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()

	if _, err := tmp.WriteString(script); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("clishim: write temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("clishim: close temp file: %w", err)
	}
	return runPrivileged(tmpPath, target)
}

func defaultRunPrivileged(src, dst string) error {
	cmd := exec.Command(
		"osascript",
		"-e", "on run argv",
		"-e", `do shell script "mkdir -p /usr/local/bin && install -m 0755 " & quoted form of item 1 of argv & " " & quoted form of item 2 of argv with administrator privileges`,
		"-e", "end run",
		src, dst,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if strings.Contains(string(out), "-128") {
			return ErrCanceled
		}
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("clishim: osascript install failed: %s: %w", msg, err)
		}
		return fmt.Errorf("clishim: osascript install failed: %w", err)
	}
	return nil
}
