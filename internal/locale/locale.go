// Package locale 提供界面文案：messages/<module>.<tag>.json 在 init 时按语言合并成
// 一个 i18n 目录，T 按当前界面语言取文案。源语言是 zh-Hans，其他语言缺译时回退到中文。
package locale

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
	"testing/fstest"

	"github.com/egoist/mygo/i18n"
	_ "github.com/egoist/mygo/locales/zh-Hans" // mygo 自带控件的中文包
)

const sourceTag = "zh-Hans"

//go:embed messages/*.json
var embedded embed.FS

// 语言标签只有这两个；增加语言时在这里和 messages/ 里同时加。
var tags = []string{"zh-Hans", "en"}

var (
	merged  = mustMerge(mustSub(embedded, "messages"))
	catalog = mustCatalog(merged)
)

func init() { i18n.Register(catalog) }

func mustSub(fsys fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(fsys, dir)
	if err != nil {
		panic(err)
	}
	return sub
}

func mustCatalog(merged map[string]fstest.MapFS) *i18n.Catalog {
	all := fstest.MapFS{}
	for _, fsys := range merged {
		for name, f := range fsys {
			all[name] = f
		}
	}
	c, err := i18n.NewCatalog(all, sourceTag)
	if err != nil {
		panic("locale: " + err.Error())
	}
	return c
}

// mustMerge 把 fsys 根目录下形如 <module>.<tag>.json 的文件按 tag 合并成 <tag>.json。
// 两个模块出现同一个键时 panic。
func mustMerge(fsys fs.FS) map[string]fstest.MapFS {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		panic("locale: " + err.Error())
	}
	owner := map[string]map[string]string{} // tag -> key -> 文件名
	out := map[string]fstest.MapFS{}
	texts := map[string]map[string]json.RawMessage{}
	for _, tag := range tags {
		owner[tag] = map[string]string{}
		texts[tag] = map[string]json.RawMessage{}
	}
	for _, e := range entries {
		name := e.Name()
		stem, ok := strings.CutSuffix(name, ".json")
		i := strings.LastIndex(stem, ".")
		if !ok || i <= 0 {
			panic(fmt.Sprintf("locale: 文件名 %q 不符合 <module>.<tag>.json", name))
		}
		tag := stem[i+1:]
		if _, known := texts[tag]; !known {
			panic(fmt.Sprintf("locale: 文件 %q 的语言 %q 不在 %v 中", name, tag, tags))
		}
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			panic("locale: " + err.Error())
		}
		var kvs map[string]json.RawMessage
		if err := json.Unmarshal(data, &kvs); err != nil {
			panic(fmt.Sprintf("locale: 解析 %s: %v", name, err))
		}
		for key, v := range kvs {
			if key == "@@locale" {
				continue
			}
			if prev, dup := owner[tag][key]; dup {
				panic(fmt.Sprintf("locale: 键 %q 同时出现在 %s 和 %s", key, prev, name))
			}
			owner[tag][key] = name
			texts[tag][key] = v
		}
	}
	for _, tag := range tags {
		texts[tag]["@@locale"], _ = json.Marshal(tag)
		data, err := json.Marshal(texts[tag])
		if err != nil {
			panic("locale: " + err.Error())
		}
		out[tag] = fstest.MapFS{tag + ".json": {Data: data}}
	}
	return out
}

// T 按当前界面语言（i18n.Locale）取文案。kv 是成对出现的占位名和值，如 T("menuChatN", "n", 3)。
// 键不存在时返回键名本身。
func T(key string, kv ...any) string { return format(catalog, i18n.Locale(), key, kv) }

// SetLocaleFunc 替换当前语言的解析函数，供不得依赖 mygo 的包（如 internal/remote 的测试）固定语言。
func SetLocaleFunc(fn func() string) { i18n.SetLocaleFunc(fn) }

// Current 返回当前生效的界面语言标签，供不得依赖 mygo 的包使用。
func Current() string { return i18n.Locale() }

// Lang 是固定语言的取文案入口。
type Lang struct{ tag string }

// In 返回指定语言的取文案入口，供设置搜索的双语匹配和测试使用。
func In(tag string) Lang { return Lang{tag: tag} }

// T 按 l 的语言取文案，规则同包级 T。
func (l Lang) T(key string, kv ...any) string { return format(catalog, l.tag, key, kv) }

func format(c *i18n.Catalog, tag, key string, kv []any) string {
	var args map[string]any
	if len(kv) > 0 {
		args = make(map[string]any, len(kv)/2)
		for i := 0; i+1 < len(kv); i += 2 {
			name, _ := kv[i].(string)
			args[name] = kv[i+1]
		}
	}
	return c.Format(tag, key, args)
}
