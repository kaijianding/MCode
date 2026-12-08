package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"mcode/internal/agentconf"
	"mcode/internal/config"
	"mcode/internal/locale"
)

func TestMain(m *testing.M) {
	// 界面文案固定为 zh-Hans：mygo 会缓存首次解析的语言，所以用 SetLocaleFunc 而不是环境变量。
	locale.SetLocaleFunc(func() string { return "zh-Hans" })
	if got := locale.T("commonCancel"); got != "取消" {
		panic("测试语言未固定为 zh-Hans：" + got)
	}
	if runFakeProvider() {
		os.Exit(0)
	}
	agentconf.SetSecretStore(config.NewMemorySecretStore())
	// 隔离 HOME/USERPROFILE 与数据目录，避免测试读取开发者真实的 ~/.agents/skills 技能清单、
	// ~/.mcode 配置（agentconf 会读 MCODE_DATA 或回退到 ~/.mcode），污染 prompt 与用例结果。
	root, err := os.MkdirTemp("", "mcode-app-test-home-")
	if err == nil {
		_ = os.Setenv("HOME", root)
		_ = os.Setenv("USERPROFILE", root)
		_ = os.Setenv("MCODE_DATA", filepath.Join(root, "mcode-data"))
		// 固定轻量 /bin/sh，避免 loginenv 拉起慢速交互式 zsh/fish 配置。
		_ = os.Setenv("SHELL", "/bin/sh")
		_ = os.Unsetenv("ZDOTDIR")
	}

	// 测试中禁用自动标题的真实模型调用，避免拉起真实的 claude/codex CLI 发送标题生成请求。
	autoTitleGenerateText = func(ctx context.Context, cfg config.Config, secrets config.SecretStore, provider, model, effort, prompt string) (string, error) {
		return "", errors.New("auto title disabled in tests")
	}

	code := m.Run()

	removeGitTemplates()
	if err == nil {
		_ = os.RemoveAll(root)
	}
	os.Exit(code)
}
