package openartifact

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCacheRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "cache.json")
	want := Cache{
		Version: "0.17.0",
		Tools: []ToolDefinition{
			{Name: "Artifact", Description: "d", InputSchema: json.RawMessage(`{"type":"object"}`), RemoteActions: []string{"a"}},
		},
		Skill: "skill body",
	}
	if err := SaveCache(path, want); err != nil {
		t.Fatalf("SaveCache 失败: %v", err)
	}
	got, ok := LoadCache(path)
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("往返不一致: ok=%v got=%+v want=%+v", ok, got, want)
	}

	// 覆盖写入后不残留临时文件。
	want.Skill = "v2"
	if err := SaveCache(path, want); err != nil {
		t.Fatalf("覆盖 SaveCache 失败: %v", err)
	}
	if got, _ := LoadCache(path); got.Skill != "v2" {
		t.Fatalf("覆盖后读到旧内容: %+v", got)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("目录里应只有缓存文件, 实际 %d 项", len(entries))
	}
}

func TestCacheLoadMissingOrCorrupt(t *testing.T) {
	dir := t.TempDir()
	if _, ok := LoadCache(filepath.Join(dir, "none.json")); ok {
		t.Fatal("文件不存在应返回 false")
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := LoadCache(bad); ok {
		t.Fatal("解析失败应返回 false")
	}
}
