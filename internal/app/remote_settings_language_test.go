package app

import (
	"context"
	"encoding/json"
	"testing"

	"mcode/internal/config"
	"mcode/internal/remote"
)

func TestRemoteSettingsAppearanceLanguage(t *testing.T) {
	client := newRemoteSettingsTestClient(t, nil)
	svc := remoteSettingsService{client: client}

	snapshot, err := svc.Get(context.Background())
	if err != nil {
		t.Fatalf("读取快照失败: %v", err)
	}
	if got := string(snapshot.Values[remote.SettingsKeyAppearanceLanguage]); got != `""` {
		t.Fatalf("默认快照 appearance.language = %s，期望 \"\"", got)
	}

	snapshot, err = svc.Set(context.Background(), remoteSettingsValues(t, map[string]any{remote.SettingsKeyAppearanceLanguage: "en"}))
	if err != nil {
		t.Fatalf("写入 en 失败: %v", err)
	}
	if got := string(snapshot.Values[remote.SettingsKeyAppearanceLanguage]); got != `"en"` {
		t.Fatalf("写入后快照 appearance.language = %s，期望 \"en\"", got)
	}
	if cfg := loadRemoteSettingsTestConfig(t, client.dataDir); cfg.Appearance.Language != config.LanguageEn {
		t.Fatalf("落盘 language = %q，期望 en", cfg.Appearance.Language)
	}

	if _, err := svc.Set(context.Background(), map[string]json.RawMessage{remote.SettingsKeyAppearanceLanguage: json.RawMessage(`"fr"`)}); err == nil {
		t.Fatal("写入 fr 应报错")
	}
	if cfg := loadRemoteSettingsTestConfig(t, client.dataDir); cfg.Appearance.Language != config.LanguageEn {
		t.Fatalf("非法值不应落盘，language = %q", cfg.Appearance.Language)
	}
}
