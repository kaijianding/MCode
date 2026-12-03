package mcodeui

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

type chineseLiteralHit struct {
	relPath string
	line    int
	value   string
}

type i18nAllowKey struct {
	relPath string
	value   string
}

func TestNoNewChineseUILiterals(t *testing.T) {
	t.Run("当前代码", func(t *testing.T) {
		repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
		if err != nil {
			t.Fatalf("解析仓库根目录失败: %v", err)
		}

		allowlistPath := filepath.Join("testdata", "i18n_literal_allowlist.txt")
		allowOrder, allowSet := loadI18nLiteralAllowlist(t, allowlistPath)

		hits := scanChineseLiteralsInDirs(t, repoRoot, []string{"internal/ui", "internal/native", "cmd/mcode"})

		seen := make(map[i18nAllowKey]bool, len(hits))
		var unexpected []string
		for _, h := range hits {
			key := i18nAllowKey{relPath: h.relPath, value: h.value}
			seen[key] = true
			if !allowSet[key] {
				unexpected = append(unexpected, fmt.Sprintf("%s:%d %s", h.relPath, h.line, strconv.Quote(h.value)))
			}
		}

		var stale []string
		for _, key := range allowOrder {
			if !seen[key] {
				stale = append(stale, fmt.Sprintf("%s\t%s", key.relPath, strconv.Quote(key.value)))
			}
		}

		if len(unexpected) > 0 {
			t.Errorf("发现未登记的中文字面量（界面文案请用 locale.T 并在 internal/locale/messages 加键；确实不面向用户的加到 testdata/i18n_literal_allowlist.txt）：\n%s", strings.Join(unexpected, "\n"))
		}
		if len(stale) > 0 {
			t.Errorf("testdata/i18n_literal_allowlist.txt 中以下条目在代码里已不存在，请删除以保证白名单只减不增：\n%s", strings.Join(stale, "\n"))
		}
	})

	t.Run("扫描器自检", func(t *testing.T) {
		const src = `package probe

import "log"

func probe() string {
	uiText := "界面文案"
	log.Printf("中文")
	enText := "plain english"
	return uiText + enText
}
`
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "probe.go", src, 0)
		if err != nil {
			t.Fatalf("解析内存源码失败: %v", err)
		}
		hits := scanChineseLiteralsInFile(fset, file, "probe.go")
		if len(hits) != 1 || hits[0].value != "界面文案" {
			t.Fatalf("期望只检出 1 条普通中文字面量 %q，实际=%+v", "界面文案", hits)
		}
	})
}

func loadI18nLiteralAllowlist(t *testing.T, path string) ([]i18nAllowKey, map[i18nAllowKey]bool) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取白名单 %s 失败: %v", path, err)
	}

	var order []i18nAllowKey
	set := make(map[i18nAllowKey]bool)
	lines := strings.Split(string(raw), "\n")
	for idx, line := range lines {
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		relPath, quoted, ok := strings.Cut(line, "\t")
		if !ok || relPath == "" {
			t.Fatalf("%s:%d 格式无效，期望 <相对路径>\\t<strconv.Quote(字面量)>: %q", path, idx+1, line)
		}
		val, err := strconv.Unquote(quoted)
		if err != nil {
			t.Fatalf("%s:%d 字面量解析失败: %v", path, idx+1, err)
		}
		key := i18nAllowKey{relPath: filepath.ToSlash(relPath), value: val}
		if !set[key] {
			set[key] = true
			order = append(order, key)
		}
	}
	return order, set
}

func scanChineseLiteralsInDirs(t *testing.T, repoRoot string, relDirs []string) []chineseLiteralHit {
	t.Helper()
	var hits []chineseLiteralHit
	for _, relDir := range relDirs {
		absDir := filepath.Join(repoRoot, relDir)
		err := filepath.WalkDir(absDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			name := d.Name()
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return fmt.Errorf("解析 %s: %w", path, err)
			}
			rel, err := filepath.Rel(repoRoot, path)
			if err != nil {
				return err
			}
			hits = append(hits, scanChineseLiteralsInFile(fset, file, filepath.ToSlash(rel))...)
			return nil
		})
		if err != nil {
			t.Fatalf("扫描目录 %s 失败: %v", relDir, err)
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].relPath != hits[j].relPath {
			return hits[i].relPath < hits[j].relPath
		}
		if hits[i].line != hits[j].line {
			return hits[i].line < hits[j].line
		}
		return hits[i].value < hits[j].value
	})
	return hits
}

func scanChineseLiteralsInFile(fset *token.FileSet, file *ast.File, relPath string) []chineseLiteralHit {
	skipLits := make(map[*ast.BasicLit]bool)
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || !isSkippedChineseCall(call) {
			return true
		}
		for _, arg := range call.Args {
			if lit, ok := arg.(*ast.BasicLit); ok {
				skipLits[lit] = true
			}
		}
		return true
	})

	var hits []chineseLiteralHit
	ast.Inspect(file, func(n ast.Node) bool {
		if _, ok := n.(*ast.ImportSpec); ok {
			return false
		}
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING || skipLits[lit] {
			return true
		}
		val, err := strconv.Unquote(lit.Value)
		if err != nil || !containsHan(val) {
			return true
		}
		hits = append(hits, chineseLiteralHit{
			relPath: relPath,
			line:    fset.Position(lit.Pos()).Line,
			value:   val,
		})
		return true
	})
	return hits
}

func isSkippedChineseCall(call *ast.CallExpr) bool {
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		id, ok := fun.X.(*ast.Ident)
		return ok && (id.Name == "log" || id.Name == "slog")
	case *ast.Ident:
		return fun.Name == "panic"
	}
	return false
}

func containsHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}
