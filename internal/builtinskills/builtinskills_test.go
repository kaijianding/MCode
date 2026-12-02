package builtinskills

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mcode/internal/projctx"
)

func TestBuiltinInstallAndIdempotent(t *testing.T) {
	t.Cleanup(func() { projctx.SetBuiltinSkillsDir("") })

	if err := Install(""); err != nil {
		t.Fatalf("Install(\"\") = %v, want nil", err)
	}

	dataDir := t.TempDir()
	if err := Install(dataDir); err != nil {
		t.Fatalf("first Install: %v", err)
	}

	target := filepath.Join(Dir(dataDir), "design-mockup", "SKILL.md")
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read installed SKILL.md: %v", err)
	}
	want, err := skillsFS.ReadFile("skills/design-mockup/SKILL.md")
	if err != nil {
		t.Fatalf("read embedded SKILL.md: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("installed content mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}

	infoBefore, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat before second Install: %v", err)
	}
	if err := Install(dataDir); err != nil {
		t.Fatalf("second Install: %v", err)
	}
	infoAfter, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat after second Install: %v", err)
	}
	if !infoBefore.ModTime().Equal(infoAfter.ModTime()) {
		t.Fatalf("idempotent Install rewrote file: before=%v after=%v", infoBefore.ModTime(), infoAfter.ModTime())
	}

	// 磁盘内容被篡改时应恢复为内置版本。
	if err := os.WriteFile(target, []byte("stale"), 0o644); err != nil {
		t.Fatalf("corrupt target: %v", err)
	}
	if err := Install(dataDir); err != nil {
		t.Fatalf("repair Install: %v", err)
	}
	repaired, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read repaired SKILL.md: %v", err)
	}
	if !bytes.Equal(repaired, want) {
		t.Fatalf("repaired content mismatch")
	}
}

func TestBuiltinDesignMockupFrontmatter(t *testing.T) {
	data, err := skillsFS.ReadFile("skills/design-mockup/SKILL.md")
	if err != nil {
		t.Fatalf("read embedded SKILL.md: %v", err)
	}
	content := string(data)
	lines := strings.Split(content, "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != "---" {
		t.Fatalf("missing frontmatter header in embedded SKILL.md")
	}
	var name string
	closed := false
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "---" {
			closed = true
			break
		}
		if key, val, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(key) == "name" {
			name = strings.Trim(strings.TrimSpace(val), `"'`)
		}
	}
	if !closed {
		t.Fatalf("unclosed frontmatter in embedded SKILL.md")
	}
	if name != "design-mockup" {
		t.Fatalf("frontmatter name = %q, want %q", name, "design-mockup")
	}
}

func TestBuiltinDesignMockupUXChecklist(t *testing.T) {
	t.Cleanup(func() { projctx.SetBuiltinSkillsDir("") })

	dataDir := t.TempDir()
	if err := Install(dataDir); err != nil {
		t.Fatalf("Install: %v", err)
	}

	target := filepath.Join(Dir(dataDir), "design-mockup", "references", "ux-checklist.md")
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read installed ux-checklist.md: %v", err)
	}
	want, err := skillsFS.ReadFile("skills/design-mockup/references/ux-checklist.md")
	if err != nil {
		t.Fatalf("read embedded ux-checklist.md: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("installed ux-checklist.md mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}

	skillData, err := skillsFS.ReadFile("skills/design-mockup/SKILL.md")
	if err != nil {
		t.Fatalf("read embedded SKILL.md: %v", err)
	}
	if !strings.Contains(string(skillData), "references/ux-checklist.md") {
		t.Fatalf("embedded SKILL.md does not reference references/ux-checklist.md")
	}
}

func TestBuiltinDesignData(t *testing.T) {
	fsys, err := DesignData()
	if err != nil {
		t.Fatalf("DesignData: %v", err)
	}
	for _, name := range []string{"products.csv", "colors.csv", "styles.csv", "typography.csv", "ui-reasoning.csv"} {
		data, err := fs.ReadFile(fsys, name)
		if err != nil || len(data) == 0 {
			t.Errorf("read %s: len=%d err=%v", name, len(data), err)
		}
	}
}

func TestBuiltinDesignMockupDesignData(t *testing.T) {
	t.Cleanup(func() { projctx.SetBuiltinSkillsDir("") })

	dataDir := t.TempDir()
	if err := Install(dataDir); err != nil {
		t.Fatalf("Install: %v", err)
	}

	csvFiles := []string{
		"products.csv",
		"colors.csv",
		"styles.csv",
		"typography.csv",
		"ui-reasoning.csv",
	}
	for _, name := range csvFiles {
		target := filepath.Join(Dir(dataDir), "design-mockup", "references", "design-data", name)
		got, err := os.ReadFile(target)
		if err != nil {
			t.Fatalf("read installed %s: %v", name, err)
		}
		want, err := skillsFS.ReadFile("skills/design-mockup/references/design-data/" + name)
		if err != nil {
			t.Fatalf("read embedded %s: %v", name, err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("installed %s mismatch", name)
		}
	}

	skillData, err := skillsFS.ReadFile("skills/design-mockup/SKILL.md")
	if err != nil {
		t.Fatalf("read embedded SKILL.md: %v", err)
	}
	for _, want := range []string{"design_system", "references/design-data/"} {
		if !strings.Contains(string(skillData), want) {
			t.Fatalf("embedded SKILL.md does not mention %q", want)
		}
	}

	if err := fs.WalkDir(skillsFS, "skills", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() && d.Name() == "google-fonts.csv" {
			t.Fatalf("unexpected google-fonts.csv in embedded skills at %s", path)
		}
		return nil
	}); err != nil {
		t.Fatalf("walk embedded skills: %v", err)
	}
}
