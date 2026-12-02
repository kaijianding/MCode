package openartifact

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"mcode/internal/procattr"
)

// npmViewRunner 执行 npm 查询并返回 stdout 与 stderr；测试可替换。
var npmViewRunner = func(ctx context.Context, bin string, env []string) (stdout, stderr []byte, err error) {
	cmd := procattr.HideWindow(exec.CommandContext(ctx, bin, "view", "@open-artifact/cli", "version"))
	if env != nil {
		cmd.Env = env
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err = cmd.Run()
	return outBuf.Bytes(), errBuf.Bytes(), err
}

// parseVersion 解析严格的 x.y.z 数字版本；不合法时 ok 为 false。
func parseVersion(v string) (parts [3]int, ok bool) {
	segs := strings.Split(v, ".")
	if len(segs) != 3 {
		return parts, false
	}
	for i, s := range segs {
		if s == "" {
			return parts, false
		}
		for _, r := range s {
			if r < '0' || r > '9' {
				return parts, false
			}
		}
		n, err := strconv.Atoi(s)
		if err != nil {
			return parts, false
		}
		parts[i] = n
	}
	return parts, true
}

// EffectiveCLIVersion 返回实际使用的 @open-artifact/cli 版本：
// configured 是合法 x.y.z 且高于内置 CLIVersion 时用它，否则用内置版本。
// 应用升级抬高内置版本后，较旧的配置版本因此自动失效。
func EffectiveCLIVersion(configured string) string {
	configured = strings.TrimSpace(configured)
	if IsNewerVersion(configured, CLIVersion) {
		return configured
	}
	return CLIVersion
}

// IsNewerVersion 报告 candidate 是否按语义版本严格大于 base；任一方不是合法 x.y.z 时返回 false。
func IsNewerVersion(candidate, base string) bool {
	c, ok1 := parseVersion(candidate)
	b, ok2 := parseVersion(base)
	if !ok1 || !ok2 {
		return false
	}
	for i := range c {
		if c[i] != b[i] {
			return c[i] > b[i]
		}
	}
	return false
}

// LatestCLIVersion 通过 `npm view @open-artifact/cli version` 查询最新版本。
// 走 npm 而不是直接请求 registry，以遵守用户 .npmrc 中的镜像配置。
func LatestCLIVersion(ctx context.Context, nodeBinDir string, env []string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	fullEnv := buildEnv(env, nodeBinDir)
	bin := resolveCommandInEnv("npm", fullEnv)
	stdout, stderr, err := npmViewRunner(ctx, bin, fullEnv)
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("openartifact: 查询最新版本被取消: %w", ctx.Err())
		}
		msg := strings.TrimSpace(string(stderr))
		if len(msg) > 300 {
			msg = msg[:300] + "…"
		}
		if msg == "" {
			return "", fmt.Errorf("openartifact: 查询最新版本失败: %w", err)
		}
		return "", fmt.Errorf("openartifact: 查询最新版本失败: %w: %s", err, msg)
	}
	version := strings.TrimSpace(string(stdout))
	if _, ok := parseVersion(version); !ok {
		return "", fmt.Errorf("openartifact: npm 返回了无法识别的版本号: %q", version)
	}
	return version, nil
}
