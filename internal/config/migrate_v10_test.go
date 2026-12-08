package config

import (
	"os"
	"reflect"
	"testing"
)

func TestMigrateV9ToV10TierPrompts(t *testing.T) {
	for _, sectionKey := range []string{"orchestration"} {
		t.Run(sectionKey, func(t *testing.T) {
			tiers := []any{
				map[string]any{"id": "read"},
				map[string]any{"id": "chore", "system_prompt": " \t"},
				map[string]any{"id": "edit", "system_prompt": "自定义提示词"},
				map[string]any{"id": "deep", "system_prompt": ""},
				map[string]any{"id": "custom"},
				map[string]any{"id": "custom2", "system_prompt": ""},
				"invalid",
			}
			raw := map[string]any{sectionKey: map[string]any{"tiers": tiers}}
			if _, err := migrateV9ToV10(raw); err != nil {
				t.Fatal(err)
			}
			for i, want := range []string{readTierSystemPrompt, choreTierSystemPrompt, "自定义提示词", deepTierSystemPrompt} {
				if got := tiers[i].(map[string]any)["system_prompt"]; got != want {
					t.Errorf("档位 %d 的提示词 = %v，期望 %q", i, got, want)
				}
			}
			if _, exists := tiers[4].(map[string]any)["system_prompt"]; exists {
				t.Fatal("非内置档不应补提示词")
			}
			if got := tiers[5].(map[string]any)["system_prompt"]; got != "" {
				t.Fatalf("非内置档的空提示词被修改：%v", got)
			}
		})
	}
}

func TestMigrateV9ToV10SkipsInvalidSections(t *testing.T) {
	for _, raw := range []map[string]any{
		{"version": 9},
		{"orchestration": "invalid"},
		{"orchestration": map[string]any{}},
		{"orchestration": map[string]any{"tiers": "invalid"}},
	} {
		before := make(map[string]any, len(raw))
		for k, v := range raw {
			before[k] = v
		}
		out, err := migrateV9ToV10(raw)
		if err != nil || !reflect.DeepEqual(out, before) {
			t.Errorf("异常输入应原样返回：%v，错误：%v", out, err)
		}
	}
}

func TestLoadV10KeepsClearedTierPrompts(t *testing.T) {
	dir := t.TempDir()
	data := []byte(`{"version":10,"orchestration":{"tiers":[
		{"id":"read","name":"只读","read_only":true},
		{"id":"edit","name":"执行","system_prompt":""}
	]}}`)
	if err := os.WriteFile(ConfigPath(dir), data, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, tier := range cfg.Orchestration.Tiers {
		if tier.ID == "design" {
			continue
		}
		if tier.SystemPrompt != "" {
			t.Errorf("%s 档的空提示词被回填：%q", tier.ID, tier.SystemPrompt)
		}
	}
	if err := Save(dir, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, tier := range loaded.Orchestration.Tiers {
		if tier.ID == "design" {
			continue
		}
		if tier.SystemPrompt != "" {
			t.Errorf("%s 档的空提示词保存后被回填：%q", tier.ID, tier.SystemPrompt)
		}
	}
}
