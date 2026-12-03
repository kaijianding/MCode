// 供 mcode -p 与 mcode models 命令行使用，只使用内置引擎（mcode）。
package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"mcode/internal/apisource"
	"mcode/internal/config"
	"mcode/internal/providers/magpie"
)

// promptSecretStore 返回命令行一次性文本生成使用的凭据存储，测试可替换。
var promptSecretStore = func() config.SecretStore {
	return config.NewSecretStore("mcode")
}

func loadPromptRuntime(dataDir string) (config.Config, config.SecretStore, error) {
	cfg, err := config.Load(dataDir)
	if err != nil {
		return config.Config{}, nil, fmt.Errorf("load config: %w", err)
	}
	config.ApplyEnv(&cfg, os.LookupEnv)

	secrets := promptSecretStore()
	setPiMagpieRuntime(dataDir, secrets)
	setMcodeAgentRuntime(dataDir, secrets)
	registerMcodeTextGenerator(cfg, secrets)
	return cfg, secrets, nil
}

func loadMcodePromptRuntime(dataDir string) (config.Config, config.SecretStore, error) {
	cfg, secrets, err := loadPromptRuntime(dataDir)
	if err != nil {
		return config.Config{}, nil, err
	}
	if !cfg.Providers.Mcode.Enabled {
		return config.Config{}, nil, errors.New("built-in engine (mcode) is disabled in settings")
	}
	return cfg, secrets, nil
}

func warmPromptMagpieCatalog(ctx context.Context, cfg config.Config, secrets config.SecretStore) {
	for _, target := range apisource.MagpieTargets(cfg, secrets) {
		if ctx.Err() != nil {
			break
		}
		if strings.TrimSpace(target.APIKey) == "" {
			continue
		}
		if _, hit := magpie.CachedModels(target.BaseURL, target.APIKey); hit {
			continue
		}
		loadCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		_, err := warmMagpieFetch(loadCtx, target.BaseURL, target.APIKey)
		cancel()
		if err != nil {
			log.Printf("warm magpie models (%s): %v", target.Endpoint, err)
		}
	}
}

// GeneratePromptText 使用数据目录配置与可选内置引擎模型执行一次性文本生成。
func GeneratePromptText(ctx context.Context, dataDir, model, prompt string) (string, error) {
	cfg, secrets, err := loadMcodePromptRuntime(dataDir)
	if err != nil {
		return "", err
	}
	warmPromptMagpieCatalog(ctx, cfg, secrets)

	out, err := mcodeGenerateText(ctx, cfg, secrets, strings.TrimSpace(model), "", prompt)
	if err != nil {
		return "", err
	}

	trimmed := strings.TrimSpace(out)
	if trimmed == "" {
		return "", errors.New("empty generated text")
	}
	return trimmed, nil
}

// ListPromptModels 列出当前可用的内置引擎模型 ID（按顺序去重）。
func ListPromptModels(ctx context.Context, dataDir string) ([]string, error) {
	cfg, secrets, err := loadMcodePromptRuntime(dataDir)
	if err != nil {
		return nil, err
	}
	warmPromptMagpieCatalog(ctx, cfg, secrets)

	var models []string
	seen := make(map[string]bool)
	for _, row := range mcodeModelsForConfig(cfg, secrets) {
		id := strings.TrimSpace(row.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		models = append(models, id)
	}
	return models, nil
}
