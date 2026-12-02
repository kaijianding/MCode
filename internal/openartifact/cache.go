package openartifact

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Cache 保存某个 @open-artifact/cli 版本的工具定义与入口 skill，用于避免每次启动都拉起桥接进程。
type Cache struct {
	Version string           `json:"version"`
	Tools   []ToolDefinition `json:"tools"`
	Skill   string           `json:"skill"`
}

// LoadCache 读取缓存文件；文件不存在或解析失败时返回 false。
func LoadCache(path string) (Cache, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Cache{}, false
	}
	var c Cache
	if err := json.Unmarshal(data, &c); err != nil {
		return Cache{}, false
	}
	return c, true
}

// SaveCache 先写临时文件再 rename，避免写到一半的缓存被读到。
func SaveCache(path string, c Cache) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}
