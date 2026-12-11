package mcodeui

import (
	"os"
	"path/filepath"
	"testing"
)

// TestTerminalLinkURLTail 验证 URL 尾部的标点、未配对的右括号都不算进链接。
func TestTerminalLinkURLTail(t *testing.T) {
	cases := []struct {
		name string
		line string
		want string
	}{
		{"逗号结尾", "见 https://example.com/a?b=1, 后继续", "https://example.com/a?b=1"},
		{"括号包裹", "(https://x.dev/y).", "https://x.dev/y"},
		{"分号结尾与大写协议", "打开 HTTP://Example.COM/z; 结束", "HTTP://Example.COM/z"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := terminalURLPattern.FindString(tc.line)
			if kind, ok := classifyTerminalLink(raw); !ok || kind != terminalLinkURL {
				t.Fatalf("%q 应识别为 URL，实际 (%v,%v)", raw, kind, ok)
			}
			if got := trimTerminalLinkTail(raw); got != tc.want {
				t.Fatalf("链接原文 = %q，想要 %q", got, tc.want)
			}
		})
	}
}

// TestTerminalLinkPathWithLineCol 验证 a/b.go:12:3 被整体识别，并解析出行列号。
func TestTerminalLinkPathWithLineCol(t *testing.T) {
	const raw = "a/b.go:12:3"
	if kind, ok := classifyTerminalLink(raw); !ok || kind != terminalLinkPath {
		t.Fatalf("想要路径类型，实际 (%v,%v)", kind, ok)
	}
	body, lineNo, col := splitTerminalLinkPos(raw)
	if body != "a/b.go" || lineNo != 12 || col != 3 {
		t.Fatalf("解析结果 = (%q,%d,%d)，想要 (a/b.go,12,3)", body, lineNo, col)
	}

	cwd := t.TempDir()
	target := filepath.Join(cwd, "a", "b.go")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("package a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path, gotLine, gotCol, ok := resolveTerminalLinkTarget(cwd, raw)
	if !ok {
		t.Fatalf("相对路径应当能解析到已存在的文件")
	}
	if path != target || gotLine != 12 || gotCol != 3 {
		t.Fatalf("解析结果 = (%q,%d,%d)，想要 (%q,12,3)", path, gotLine, gotCol, target)
	}
}

// TestTerminalLinkParenPath 验证 x.ts:5) 去掉未配对的右括号后只剩 x.ts:5。
func TestTerminalLinkParenPath(t *testing.T) {
	raw := trimTerminalLinkTail("x.ts:5)")
	if raw != "x.ts:5" {
		t.Fatalf("链接 = %q，想要 x.ts:5", raw)
	}

	body, lineNo, col := splitTerminalLinkPos(raw)
	if body != "x.ts" || lineNo != 5 || col != 0 {
		t.Fatalf("解析结果 = (%q,%d,%d)，想要 (x.ts,5,0)", body, lineNo, col)
	}

	cwd := t.TempDir()
	target := filepath.Join(cwd, "x.ts")
	if err := os.WriteFile(target, []byte("export {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path, gotLine, _, ok := resolveTerminalLinkTarget(cwd, raw)
	if !ok || path != target || gotLine != 5 {
		t.Fatalf("解析结果 = (%q,%d,%v)，想要 (%q,5,true)", path, gotLine, ok, target)
	}
}

// TestResolveTerminalLinkTargetRejects 验证不存在文件、URL 与纯单词都不算可点击目标。
func TestResolveTerminalLinkTargetRejects(t *testing.T) {
	cwd := t.TempDir()
	cases := []string{
		"./missing.go:1",
		"https://example.com/a",
		"main.go",
		"v1.2",
		"",
	}
	for _, raw := range cases {
		if path, _, _, ok := resolveTerminalLinkTarget(cwd, raw); ok {
			t.Fatalf("%q 不该解析成功，得到 %q", raw, path)
		}
	}
}

// TestClassifyTerminalLink 验证 URL 与路径的分类：OpenLink 回调要靠它决定是否交回 mygo。
func TestClassifyTerminalLink(t *testing.T) {
	if kind, ok := classifyTerminalLink("https://example.com/x"); !ok || kind != terminalLinkURL {
		t.Fatalf("URL 分类 = (%v,%v)", kind, ok)
	}
	if kind, ok := classifyTerminalLink("./internal/ui/terminal.go:12:3"); !ok || kind != terminalLinkPath {
		t.Fatalf("路径分类 = (%v,%v)", kind, ok)
	}
	if _, ok := classifyTerminalLink("随便一段话"); ok {
		t.Fatal("普通文本不该被识别成链接")
	}
}
