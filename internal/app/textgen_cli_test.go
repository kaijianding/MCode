package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"mcode/internal/apisource"
	"mcode/internal/config"
	"mcode/internal/testenv"
	"mcode/internal/textgen"
)

func resetTextgenCLIRuntime(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		setPiMagpieRuntime("", nil)
		setMcodeAgentRuntime("", nil)
		textgen.RegisterGenerator(config.ProviderMcode, nil)
	})
}

func TestGeneratePromptTextMemory(t *testing.T) {
	testenv.TempHome(t)
	resetTextgenCLIRuntime(t)

	dir := t.TempDir()
	cfgJSON := `{"source_control":{"commit_message_model":{"provider":"memory"}}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfgJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := GeneratePromptText(context.Background(), dir, "", "hello")
	if err != nil {
		t.Fatalf("GeneratePromptText 返回错误: %v", err)
	}
	if strings.TrimSpace(out) == "" {
		t.Fatal("GeneratePromptText 返回空文本")
	}
}

func TestGeneratePromptTextInvalidConfig(t *testing.T) {
	testenv.TempHome(t)
	resetTextgenCLIRuntime(t)

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := GeneratePromptText(context.Background(), dir, "", "hello"); err == nil {
		t.Fatal("非法 config.json 应返回错误")
	}
}

func TestGeneratePromptTextModelOverride(t *testing.T) {
	testenv.TempHome(t)
	resetTextgenCLIRuntime(t)

	dir := t.TempDir()
	cfgJSON := `{"source_control":{"commit_message_model":{"provider":"claude"}}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfgJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := GeneratePromptText(context.Background(), dir, "memory", "hello")
	if err != nil {
		t.Fatalf("GeneratePromptText 返回错误: %v", err)
	}
	if out != "测试生成的标题或文本" {
		t.Fatalf("GeneratePromptText = %q，期望 %q", out, "测试生成的标题或文本")
	}
}

func TestGeneratePromptTextUnknownProvider(t *testing.T) {
	testenv.TempHome(t)
	resetTextgenCLIRuntime(t)

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := GeneratePromptText(context.Background(), dir, "nosuch/x", "hello")
	if err == nil {
		t.Fatal("未知 provider 应返回错误")
	}
	if !strings.Contains(err.Error(), "mcode models") {
		t.Fatalf("错误信息 = %q，期望包含 %q", err.Error(), "mcode models")
	}
}

func TestListPromptModels(t *testing.T) {
	testenv.TempHome(t)
	resetTextgenCLIRuntime(t)

	restoreLookPath := textgen.SetLookPathForTest(func(string) (string, error) {
		return "", os.ErrNotExist
	})
	t.Cleanup(restoreLookPath)

	origFinder := providerBinaryFinder
	providerBinaryFinder = func([]string, []string) (string, bool) { return "", false }
	t.Cleanup(func() { providerBinaryFinder = origFinder })

	for _, envKey := range []string{
		"ANTHROPIC_API_KEY",
		"OPENAI_API_KEY",
		"DEEPSEEK_API_KEY",
		"ZAI_API_KEY",
		"MODEL_API_KEY",
		"MAGPIE_GATEWAY_KEY",
	} {
		t.Setenv(envKey, "")
	}

	memSecrets := config.NewMemorySecretStore()
	origStore := promptSecretStore
	promptSecretStore = func() config.SecretStore { return memSecrets }
	t.Cleanup(func() { promptSecretStore = origStore })

	prevCache := sourceModelCache
	sourceModelCache = newAPISourceModelCache()
	sourceModelCache.fetch = func(context.Context, *http.Client, apisource.Source, string) ([]string, error) {
		return nil, errors.New("network disabled in test")
	}
	t.Cleanup(func() { sourceModelCache = prevCache })

	t.Run("empty_config", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		got, err := ListPromptModels(ctx, dir)
		if err != nil {
			t.Fatalf("ListPromptModels 返回错误: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("ListPromptModels = %v，期望为空", got)
		}
	})

	t.Run("mcode_disabled", func(t *testing.T) {
		dir := t.TempDir()
		cfgJSON := `{"providers":{"mcode":{"enabled":false}}}`
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfgJSON), 0o600); err != nil {
			t.Fatal(err)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		got, err := ListPromptModels(ctx, dir)
		if err != nil {
			t.Fatalf("ListPromptModels 返回错误: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("ListPromptModels = %v，期望为空", got)
		}
	})

	t.Run("static_preset_source", func(t *testing.T) {
		dir := t.TempDir()
		cfgJSON := `{"providers":{"mcode":{"enabled":false},"presets":{"deepseek":{"enabled":true}}}}`
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfgJSON), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := memSecrets.Set("deepseek.apiKey", "test-key"); err != nil {
			t.Fatal(err)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		got, err := ListPromptModels(ctx, dir)
		if err != nil {
			t.Fatalf("ListPromptModels 返回错误: %v", err)
		}
		if !slices.Contains(got, "deepseek/deepseek-v4-pro") {
			t.Fatalf("ListPromptModels = %v，期望包含 %q", got, "deepseek/deepseek-v4-pro")
		}
	})
}
