package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestMigrateV11ToV12SkipsDefaultsAndExisting(t *testing.T) {
	for _, input := range []string{
		`{}`, `{"appearance":"invalid"}`, `{"appearance":{}}`,
		`{"appearance":{"text_scale":100,"code_font_size":12},"workbench":{"terminal_font_size":13,"editor_font_size":12}}`,
		`{"appearance":{"text_scale":0,"code_font_size":"big"},"workbench":{"editor_font_size":-1}}`,
		`{"appearance":{"text_scale":130,"themes":[]}}`,
		`{"appearance":{"text_scale":130,"themes":[{"id":"custom","base":"dark","name":"自定义"}]}}`,
	} {
		var raw, before map[string]any
		if err := json.Unmarshal([]byte(input), &raw); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(input), &before); err != nil {
			t.Fatal(err)
		}
		out, err := migrateV11ToV12(raw)
		if err != nil || !reflect.DeepEqual(out, before) {
			t.Errorf("应保持原样：%s, got=%v, err=%v", input, out, err)
		}
	}
}

func TestLoadMigratesV11ThemeFonts(t *testing.T) {
	dir := t.TempDir()
	data := []byte(`{"version":11,"appearance":{"text_scale":130,"code_font_size":14},"workbench":{"terminal_font_size":13,"editor_font_size":16}}`)
	if err := os.WriteFile(ConfigPath(dir), data, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Version != Version || len(cfg.Appearance.Themes) != 2 {
		t.Fatalf("迁移结果：%+v", cfg.Appearance)
	}
	want := map[string]int{"sidebar": 130, "conversation": 130, "code": 14, "editor": 16}
	for _, id := range []string{ThemeLight, ThemeDark} {
		theme, ok := cfg.Appearance.ThemeByID(id)
		if !ok || !reflect.DeepEqual(theme.Fonts, want) {
			t.Fatalf("字号迁移错误：%v", theme.Fonts)
		}
	}
	backup, err := os.ReadFile(filepath.Join(dir, "config.json.bak"))
	if err != nil || string(backup) != string(data) {
		t.Fatalf("迁移备份不一致：%s, %v", backup, err)
	}
	if err := Save(dir, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(dir)
	if err != nil || !reflect.DeepEqual(loaded.Appearance.Themes, cfg.Appearance.Themes) {
		t.Fatalf("保存加载不一致：%v", err)
	}
}
