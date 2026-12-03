package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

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

	out, err := GeneratePromptText(context.Background(), dir, "hello")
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

	if _, err := GeneratePromptText(context.Background(), dir, "hello"); err == nil {
		t.Fatal("非法 config.json 应返回错误")
	}
}
