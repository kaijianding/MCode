package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"mcode/internal/config"
	"mcode/internal/providers/magpie"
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

func setupPromptCLIMock(t *testing.T) (string, *map[string]any, *int) {
	t.Helper()
	testenv.TempHome(t)
	resetTextgenCLIRuntime(t)
	t.Setenv("ANTHROPIC_API_KEY", "")

	var lastBody map[string]any
	modelHits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/models":
			modelHits++
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"plain-model","display_name":"Plain Model"},{"id":"unselected-model","display_name":"Unselected Model"}]}`)
		case "/chat/completions":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode: %v", err)
			}
			lastBody = body
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, mcodeTextgenStream)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	cfg := mcodeTestConfig(config.CustomEndpointConfig{
		ID:      "edge",
		Name:    "Magpie",
		Enabled: true,
		Magpie:  true,
		BaseURL: server.URL,
	})
	cfg.Providers.Mcode.Enabled = true
	cfg.Providers.MagpieAgents = map[string]config.MagpieAgentConfig{
		config.ProviderMcode: {
			Selections: []config.MagpieSelection{{
				EndpointID: "edge",
				Models:     []string{"plain-model"},
			}},
		},
	}

	dir := t.TempDir()
	if err := config.Save(dir, cfg); err != nil {
		t.Fatalf("保存测试配置失败: %v", err)
	}

	secrets := mcodeTestSecrets(map[string]string{
		config.CustomEndpointSecretAccount("edge"): "gateway-key",
	})
	origStore := promptSecretStore
	promptSecretStore = func() config.SecretStore { return secrets }
	t.Cleanup(func() { promptSecretStore = origStore })

	origFetch := warmMagpieFetch
	warmMagpieFetch = func(ctx context.Context, baseURL, apiKey string) ([]magpie.Model, error) {
		return origFetch(ctx, baseURL, apiKey)
	}
	t.Cleanup(func() { warmMagpieFetch = origFetch })

	return dir, &lastBody, &modelHits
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
	if _, err := ListPromptModels(context.Background(), dir); err == nil {
		t.Fatal("非法 config.json 时 ListPromptModels 应返回错误")
	}
}

func TestGeneratePromptTextMcodeDisabled(t *testing.T) {
	testenv.TempHome(t)
	resetTextgenCLIRuntime(t)

	dir := t.TempDir()
	cfgJSON := `{"providers":{"mcode":{"enabled":false}}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfgJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := GeneratePromptText(context.Background(), dir, "", "hello")
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "disabled") {
		t.Fatalf("关闭内置引擎时 GeneratePromptText 错误 = %v，期望包含 disabled", err)
	}
	_, err = ListPromptModels(context.Background(), dir)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "disabled") {
		t.Fatalf("关闭内置引擎时 ListPromptModels 错误 = %v，期望包含 disabled", err)
	}
}

func TestListPromptModelsColdCache(t *testing.T) {
	dir, _, modelHits := setupPromptCLIMock(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := ListPromptModels(ctx, dir)
	if err != nil {
		t.Fatalf("ListPromptModels 返回错误: %v", err)
	}
	if *modelHits != 1 {
		t.Fatalf("冷缓存应同步请求一次 /models，实际 %d 次", *modelHits)
	}
	if !slices.Equal(got, []string{"magpie-mcode/plain-model"}) {
		t.Fatalf("ListPromptModels = %v，期望 [magpie-mcode/plain-model]", got)
	}
}

func TestGeneratePromptTextModel(t *testing.T) {
	dir, lastBody, _ := setupPromptCLIMock(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	models, err := ListPromptModels(ctx, dir)
	if err != nil {
		t.Fatalf("ListPromptModels 返回错误: %v", err)
	}
	if len(models) == 0 {
		t.Fatal("ListPromptModels 返回空列表")
	}

	out, err := GeneratePromptText(ctx, dir, models[0], "给这段对话起标题")
	if err != nil {
		t.Fatalf("GeneratePromptText 指定模型返回错误: %v", err)
	}
	if out != "会话标题" {
		t.Fatalf("GeneratePromptText = %q，期望 %q", out, "会话标题")
	}
	if (*lastBody)["model"] != "plain-model" {
		t.Fatalf("请求模型 = %v，期望 plain-model", (*lastBody)["model"])
	}

	*lastBody = nil
	out, err = GeneratePromptText(ctx, dir, "", "给这段对话起标题")
	if err != nil {
		t.Fatalf("GeneratePromptText 默认模型返回错误: %v", err)
	}
	if out != "会话标题" {
		t.Fatalf("GeneratePromptText 默认模型 = %q，期望 %q", out, "会话标题")
	}
	if (*lastBody)["model"] != "plain-model" {
		t.Fatalf("默认请求模型 = %v，期望 plain-model", (*lastBody)["model"])
	}
}
