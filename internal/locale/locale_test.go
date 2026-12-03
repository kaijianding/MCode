package locale

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/egoist/mygo/i18n"
)

func testCatalog(t *testing.T) {
	t.Helper()
	old := catalog
	catalog = mustCatalog(mustMerge(fstest.MapFS{
		"t.zh-Hans.json": {Data: []byte(`{"onlyZh":"仅中文","files":"{count, plural, other {# 个文件}}","hello":"你好 {name}"}`)},
		"t.en.json":      {Data: []byte(`{"files":"{count, plural, one {# file} other {# files}}","hello":"Hello {name}"}`)},
	}))
	t.Cleanup(func() { catalog = old })
}

func TestT(t *testing.T) {
	// 本包不链接 mygo，i18n.Locale 默认返回 ""（源语言）；用 SetLocaleFunc 切换，结束后恢复成同样的默认。
	setLocale := func(t *testing.T, tag string) {
		i18n.SetLocaleFunc(func() string { return tag })
		t.Cleanup(func() { i18n.SetLocaleFunc(func() string { return "" }) })
	}
	t.Run("zh-Hans", func(t *testing.T) {
		setLocale(t, "zh-Hans")
		if got := T("commonCancel"); got != "取消" {
			t.Fatalf("T(commonCancel) = %q，期望 取消", got)
		}
	})
	t.Run("en", func(t *testing.T) {
		setLocale(t, "en")
		if got := T("commonCancel"); got != "Cancel" {
			t.Fatalf("T(commonCancel) = %q，期望 Cancel", got)
		}
	})
	t.Run("plural and placeholder", func(t *testing.T) {
		testCatalog(t)
		l := In("en")
		if got := l.T("files", "count", 1); got != "1 file" {
			t.Fatalf("en count=1: %q", got)
		}
		if got := l.T("files", "count", 3); got != "3 files" {
			t.Fatalf("en count=3: %q", got)
		}
		if got := l.T("hello", "name", "Ann"); got != "Hello Ann" {
			t.Fatalf("en hello: %q", got)
		}
		if got := In("zh-Hans").T("files", "count", 3); got != "3 个文件" {
			t.Fatalf("zh-Hans count=3: %q", got)
		}
	})
	t.Run("fallback", func(t *testing.T) {
		testCatalog(t)
		if got := In("en").T("onlyZh"); got != "仅中文" {
			t.Fatalf("en 缺失的键应回退到中文，得到 %q", got)
		}
		if got := In("en").T("noSuchKey"); got != "noSuchKey" {
			t.Fatalf("不存在的键应返回键名，得到 %q", got)
		}
	})
}

func TestIn(t *testing.T) {
	if got := In("en").T("commonSave"); got != "Save" {
		t.Fatalf("In(en) = %q", got)
	}
	if got := In("zh-Hans").T("commonSave"); got != "保存" {
		t.Fatalf("In(zh-Hans) = %q", got)
	}
}

func mergedKeys(t *testing.T, tag string) map[string]bool {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(merged[tag][tag+".json"].Data, &m); err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	for k := range m {
		if !strings.HasPrefix(k, "@") {
			keys[k] = true
		}
	}
	return keys
}

func TestMessageKeys(t *testing.T) {
	zh, en := mergedKeys(t, "zh-Hans"), mergedKeys(t, "en")
	for k := range zh {
		if !en[k] {
			t.Errorf("键 %q 缺 en 文案", k)
		}
	}
	for k := range en {
		if !zh[k] {
			t.Errorf("键 %q 缺 zh-Hans 文案", k)
		}
	}

	// 测试在包目录运行；runtime.Caller 在 -trimpath 下给不出绝对路径，所以用相对路径。
	root := filepath.Join("..", "..")
	re := regexp.MustCompile(`(?:\blocale\.T|\blocale\.In\([^)]*\)\.T)\("([A-Za-z][A-Za-z0-9_]*)"`)
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "graphify-out" {
				return fs.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") {
				return nil
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, m := range re.FindAllSubmatch(src, -1) {
				if key := string(m[1]); !zh[key] {
					rel, _ := filepath.Rel(root, path)
					t.Errorf("%s 引用了不存在的文案键 %q", rel, key)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestDuplicateKeys(t *testing.T) {
	defer func() {
		r := recover()
		msg, _ := r.(string)
		if !strings.Contains(msg, `"dup"`) || !strings.Contains(msg, "a.en.json") || !strings.Contains(msg, "b.en.json") {
			t.Fatalf("应因重复键 panic 并写明键名与两个文件名，得到 %v", r)
		}
	}()
	mustMerge(fstest.MapFS{
		"a.en.json": {Data: []byte(`{"dup":"A"}`)},
		"b.en.json": {Data: []byte(`{"dup":"B"}`)},
	})
}
