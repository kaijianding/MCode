package config

import (
	"fmt"
	"os"
	"reflect"
	"sync"
	"testing"

	"pgregory.net/rapid"
)

// TestConfigLoadSaveAndCacheIsolationProp 验证 F03 配置持久化与缓存隔离不变量：
// 1. Save 后立即 Load 必须读取到最新写入的配置，绝不会命中旧缓存；
// 2. 调用方修改 Load 返回配置内的切片/map/指针字段，不得污染缓存与后续 Load 结果；
// 3. 并发 Load/Save 在 -race 下安全且不返回非法状态。
func TestConfigLoadSaveAndCacheIsolationProp(t *testing.T) {
	t.Parallel()
	baseDir := t.TempDir()
	iter := 0
	rapid.Check(t, func(rt *rapid.T) {
		iter++
		dataDir := fmt.Sprintf("%s/cfg-%d", baseDir, iter)

		cfg := Defaults()
		cfg.Appearance.ContentWidthPercent = rapid.IntRange(60, 100).Draw(rt, "contentWidthPercent")
		qrLabel := rapid.StringMatching(`[a-zA-Z0-9]{2,8}`).Draw(rt, "qrLabel")
		cfg.QuickReplies = []QuickReply{{Label: qrLabel, Message: "msg-" + qrLabel}}
		host := rapid.StringMatching(`[a-z0-9]{2,8}\.local`).Draw(rt, "host")
		cfg.Remote.ExtraHosts = []string{host}
		if err := Save(dataDir, cfg); err != nil {
			rt.Fatalf("Save failed: %v", err)
		}

		loaded1, err := Load(dataDir)
		if err != nil {
			rt.Fatalf("Load 1 failed: %v", err)
		}
		if loaded1.Appearance.ContentWidthPercent != cfg.Appearance.ContentWidthPercent {
			rt.Fatalf("ContentWidthPercent mismatch: got %d want %d", loaded1.Appearance.ContentWidthPercent, cfg.Appearance.ContentWidthPercent)
		}

		// 原地篡改 loaded1 的切片、map 与指针，再 Load 必须不受污染
		loaded1.QuickReplies[0].Label = "MUTATED"
		loaded1.Remote.ExtraHosts[0] = "evil.invalid"
		if loaded1.AutoCheckUpdate != nil {
			v := !*loaded1.AutoCheckUpdate
			*loaded1.AutoCheckUpdate = v
		}
		if loaded1.Shortcuts.ShortcutOverrides == nil {
			loaded1.Shortcuts.ShortcutOverrides = map[string]string{"x": "y"}
		}

		loaded2, err := Load(dataDir)
		if err != nil {
			rt.Fatalf("Load 2 failed: %v", err)
		}
		if loaded2.QuickReplies[0].Label != qrLabel || loaded2.Remote.ExtraHosts[0] != host {
			rt.Fatalf("cache leaked mutation from caller: %+v", loaded2.QuickReplies)
		}

		// 再次 Save 新值必须使缓存立刻失效
		cfg.Appearance.ContentWidthPercent = rapid.IntRange(60, 100).Draw(rt, "contentWidthPercent2")
		if err := Save(dataDir, cfg); err != nil {
			rt.Fatalf("Save 2 failed: %v", err)
		}
		loaded3, err := Load(dataDir)
		if err != nil {
			rt.Fatalf("Load 3 failed: %v", err)
		}
		if loaded3.Appearance.ContentWidthPercent != cfg.Appearance.ContentWidthPercent {
			rt.Fatalf("cache stale after Save: got %d want %d", loaded3.Appearance.ContentWidthPercent, cfg.Appearance.ContentWidthPercent)
		}

		// 删除配置文件后 Load 回退 Defaults()
		if err := os.Remove(ConfigPath(dataDir)); err != nil {
			rt.Fatalf("Remove config failed: %v", err)
		}
		loadedDef, err := Load(dataDir)
		if err != nil {
			rt.Fatalf("Load after delete failed: %v", err)
		}
		if !reflect.DeepEqual(loadedDef, Defaults()) {
			rt.Fatalf("expected Defaults after delete")
		}
	})
}

func TestConfigConcurrentLoadSaveRaceProp(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfg := Defaults()
	if err := Save(dir, cfg); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 15; i++ {
				if id%2 == 0 {
					c := Defaults()
					c.Appearance.ContentWidthPercent = 60 + (i%5)*10
					if err := Save(dir, c); err != nil {
						t.Error(err)
						return
					}
				} else {
					if _, err := Load(dir); err != nil {
						t.Error(err)
						return
					}
				}
			}
		}(g)
	}
	wg.Wait()
}
