package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

func refSecretPath(target string) bool {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return true
	}
	target, err = canonical(target)
	if err != nil {
		return true
	}
	for _, base := range secretBases(home) {
		rel, err := filepath.Rel(base, target)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
			return true
		}
	}
	return false
}

// TestSecretPathOracleAndGlobProp 验证 zero-alloc SecretPath 与原 filepath.Rel 引用实现 100% 等价，
// 且兄弟前缀目录（如 .ssh-other）绝不误报、compileGlob 与 globMatch 完全等价。
func TestSecretPathOracleAndGlobProp(t *testing.T) {
	t.Parallel()
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("no user home dir")
	}
	ws := t.TempDir()

	rapid.Check(t, func(rt *rapid.T) {
		cand := rapid.SampledFrom([]string{
			filepath.Join(home, ".ssh"),
			filepath.Join(home, ".ssh", "id_rsa"),
			filepath.Join(home, ".ssh-other", "id_rsa"),
			filepath.Join(home, ".aws", "credentials"),
			filepath.Join(home, ".mcode", "config.json"),
			filepath.Join(home, ".mcode", "config.json.bak"),
			filepath.Join(home, ".mcode", "other.json"),
			filepath.Join(ws, "src", "main.go"),
			filepath.Join(ws, ".env"),
		}).Draw(rt, "cand")
		got := SecretPath(cand)
		want := refSecretPath(cand)
		if got != want {
			rt.Fatalf("SecretPath(%q) = %v, want %v (ref)", cand, got, want)
		}

		// compileGlob vs globMatch 等价性
		pat := rapid.SampledFrom([]string{"*.go", "**/*.go", "src/?.go", "docs/*.md", "*"}).Draw(rt, "pat")
		rel := rapid.SampledFrom([]string{"main.go", "src/a.go", "src/sub/b.go", "docs/readme.md", "other.txt"}).Draw(rt, "rel")
		cg, err1 := compileGlob(pat)
		ok2, err2 := globMatch(pat, rel)
		if (err1 != nil) != (err2 != nil) {
			rt.Fatalf("glob compile err mismatch: %v vs %v", err1, err2)
		}
		if err1 == nil && cg.match(rel) != ok2 {
			rt.Fatalf("compileGlob(%q).match(%q) = %v, want %v", pat, rel, cg.match(rel), ok2)
		}
	})
}
