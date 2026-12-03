// 供 mcode -p 与 mcode models 命令行使用。
package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"

	"mcode/internal/config"
	"mcode/internal/providers/claude"
	"mcode/internal/providers/codex"
	"mcode/internal/providers/loginenv"
	"mcode/internal/providers/pi"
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

func validatePromptProvider(cfg config.Config, secrets config.SecretStore, provider string) error {
	switch strings.ToLower(provider) {
	case "claude", "codex", "pi", "memory", "mcode":
		return nil
	default:
		_, ok, err := resolveTextgenSource(cfg, secrets, provider)
		if ok {
			return err
		}
		return fmt.Errorf("unknown provider %q, run \"mcode models\" to list available models", provider)
	}
}

// GeneratePromptText 使用数据目录配置与可选模型覆盖执行一次性文本生成。
func GeneratePromptText(ctx context.Context, dataDir, modelSpec, prompt string) (string, error) {
	cfg, secrets, err := loadPromptRuntime(dataDir)
	if err != nil {
		return "", err
	}

	var provider, model, effort string
	if spec := strings.TrimSpace(modelSpec); spec != "" {
		provider, model, _ = strings.Cut(spec, "/")
		provider = strings.TrimSpace(provider)
		model = strings.TrimSpace(model)
		if err := validatePromptProvider(cfg, secrets, provider); err != nil {
			return "", err
		}
	} else {
		provider, model, effort = textgenModelSelection(cfg)
		ctx = withTextgenGlobalSelection(ctx, cfg)
	}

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

// ListPromptModels 列出当前可用的 provider/model 列表（按固定顺序并去重）。
func ListPromptModels(ctx context.Context, dataDir string) ([]string, error) {
	cfg, secrets, err := loadPromptRuntime(dataDir)
	if err != nil {
		return nil, err
	}

	var models []string
	seen := make(map[string]bool)
	add := func(provider, model string) {
		provider = strings.TrimSpace(provider)
		model = strings.TrimSpace(model)
		if provider == "" || model == "" || strings.EqualFold(model, "default") {
			return
		}
		full := provider + "/" + model
		if seen[full] {
			return
		}
		seen[full] = true
		models = append(models, full)
	}

	if cliTextgenAvailable(cfg, "claude") {
		if err := claude.RefreshModels(ctx, textgenBin(cfg, "claude")); err != nil {
			log.Printf("list models: claude: %v", err)
		} else {
			for _, m := range claude.CachedModels() {
				add("claude", m.ID)
			}
		}
	}

	if cliTextgenAvailable(cfg, "codex") {
		if err := codex.RefreshModels(ctx, textgenBin(cfg, "codex")); err != nil {
			log.Printf("list models: codex: %v", err)
		} else {
			for _, m := range codex.CachedModels() {
				add("codex", m.ID)
			}
		}
	}

	if cliTextgenAvailable(cfg, "pi") {
		bin := textgenBin(cfg, "pi")
		if bin == "" {
			bin = pi.DefaultBinary
		}
		env := make(map[string]string)
		for _, kv := range loginenv.Environ() {
			if k, v, ok := strings.Cut(kv, "="); ok {
				env[k] = v
			}
		}
		bridge, magpieEnv := textgenPiMagpieInjection()
		piModels, err := pi.ListModelsWith(ctx, bin, env, loginenv.HomeDirectory(), strings.TrimSpace(bridge), strings.TrimSpace(magpieEnv))
		if err != nil {
			log.Printf("list models: pi: %v", err)
		} else {
			for _, m := range piModels {
				add("pi", m.ID)
			}
		}
	}

	if cfg.Providers.Mcode.Enabled {
		for _, row := range mcodeModelsForConfig(cfg, secrets) {
			add(config.ProviderMcode, row.ID)
		}
	}

	for _, candidate := range collectTextgenCandidates(ctx, cfg, secrets, "") {
		add(candidate.source.Kind, candidate.model)
	}

	return models, nil
}
