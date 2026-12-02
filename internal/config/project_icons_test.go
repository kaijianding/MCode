package config

import (
	"os"
	"testing"
)

// 旧 config.json 没有 appearance.project_icons 键时，加载结果仍是开启。
func TestProjectIconsDefaultOnWhenKeyMissing(t *testing.T) {
	if !Defaults().Appearance.ProjectIcons {
		t.Fatal("Defaults().Appearance.ProjectIcons 应为 true")
	}
	dir := t.TempDir()
	if err := os.WriteFile(ConfigPath(dir), []byte(`{"appearance":{"sidebar_compact":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Appearance.ProjectIcons {
		t.Fatal("缺少 project_icons 键时应保持默认开启")
	}

	if err := os.WriteFile(ConfigPath(dir), []byte(`{"appearance":{"project_icons":false}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Appearance.ProjectIcons {
		t.Fatal("显式 false 应被保留")
	}
}
