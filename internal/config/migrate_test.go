package config

import (
	"os"
	"reflect"
	"testing"
)

func TestMigrateV14ToV15ThemeDefaults(t *testing.T) {
	dir := t.TempDir()
	data := []byte(`{"version":14,"appearance":{"theme":"old","themes":[` +
		`{"id":"old","name":"旧多彩","base":"colorful-dark","colors":{"accent":"#112233"}},` +
		`{"id":"dark","base":"dark","colors":{"accent":"#445566"}}]}}`)
	if err := os.WriteFile(ConfigPath(dir), data, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, warnings, err := LoadWithWarnings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("迁移后的配置不应有告警：%v", warnings)
	}
	old, _ := cfg.Appearance.ThemeByID("old")
	want, _ := BuiltinThemeColors(ThemeColorfulDark)
	if cfg.Version != Version || old.Base != ThemeDark || !reflect.DeepEqual(old.Defaults, want) ||
		!reflect.DeepEqual(old.Colors, map[string]string{"accent": "#112233"}) {
		t.Fatalf("旧自定义主题迁移错误：%+v", old)
	}
	// 内置主题条目不动，不写 defaults。
	if builtin, _ := cfg.Appearance.ThemeByID(ThemeDark); builtin.Defaults != nil || builtin.Colors["accent"] != "#445566" {
		t.Fatalf("内置主题条目被改动：%+v", builtin)
	}
	// 迁移结果已落盘到内存之外：再次加载同样没有告警。
	if _, warnings, err := LoadWithWarnings(dir); err != nil || len(warnings) != 0 {
		t.Fatalf("再次加载：warnings=%v err=%v", warnings, err)
	}
}
