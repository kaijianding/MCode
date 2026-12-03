// 供 mcode -p 命令行一次性生成文本。
package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"mcode/internal/config"
)

// GeneratePromptText 使用数据目录配置与提交信息模型选择执行一次性文本生成。
func GeneratePromptText(ctx context.Context, dataDir, prompt string) (string, error) {
	cfg, err := config.Load(dataDir)
	if err != nil {
		return "", fmt.Errorf("load config: %w", err)
	}
	config.ApplyEnv(&cfg, os.LookupEnv)

	secrets := config.NewSecretStore("mcode")
	setPiMagpieRuntime(dataDir, secrets)
	setMcodeAgentRuntime(dataDir, secrets)
	registerMcodeTextGenerator(cfg, secrets)

	provider, model, effort := textgenModelSelection(cfg)
	ctx = withTextgenGlobalSelection(ctx, cfg)
	out, err := generateText(ctx, cfg, secrets, provider, model, effort, prompt)
	if err != nil {
		return "", err
	}

	trimmed := strings.TrimSpace(out)
	if trimmed == "" {
		return "", errors.New("empty generated text")
	}
	return trimmed, nil
}
