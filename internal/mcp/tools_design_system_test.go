package mcp

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func callDesignSystem(t *testing.T, srv *Server, args map[string]any) (string, bool) {
	t.Helper()
	b, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params":  map[string]any{"name": designSystemToolName, "arguments": args},
	})
	if err != nil {
		t.Fatalf("marshal request failed: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+srv.Token())
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("tools/call 状态码期望 200, 实际为 %d", rec.Code)
	}
	var res map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal response failed: %v", err)
	}
	text, isError, _ := parseToolText(t, res)
	return text, isError
}

func TestDesignSystemToolRegisteredReadOnly(t *testing.T) {
	t.Parallel()
	srv, _, _ := setupTestMCP(t)
	tool, ok := srv.registry.Get(designSystemToolName)
	if !ok {
		t.Fatalf("工具 %s 未注册", designSystemToolName)
	}
	if tool.IsWrite {
		t.Errorf("%s 应为只读工具", designSystemToolName)
	}
}

func TestDesignSystemToolReturnsSpec(t *testing.T) {
	t.Parallel()
	srv, _, _ := setupTestMCP(t)
	text, isError := callDesignSystem(t, srv, map[string]any{"query": "SaaS dashboard"})
	if isError {
		t.Fatalf("正常查询返回错误: %s", text)
	}
	for _, want := range []string{"--color-primary: #2563EB;", "Glassmorphism", "system-ui, -apple-system, sans-serif"} {
		if !strings.Contains(text, want) {
			t.Errorf("输出缺少 %q:\n%s", want, text)
		}
	}

	dark, isError := callDesignSystem(t, srv, map[string]any{"query": "SaaS dashboard", "mode": "dark"})
	if isError || !strings.Contains(dark, "--color-background: #0F172A;") {
		t.Errorf("mode=dark 应得到暗色背景: isError=%v\n%s", isError, dark)
	}
}

func TestDesignSystemToolRejectsBadInput(t *testing.T) {
	t.Parallel()
	srv, _, _ := setupTestMCP(t)
	cases := []struct {
		name string
		args map[string]any
	}{
		{"empty query", map[string]any{"query": "   "}},
		{"missing query", map[string]any{}},
		{"invalid mode", map[string]any{"query": "SaaS dashboard", "mode": "sepia"}},
		{"unknown product", map[string]any{"query": "xyzzy foo bar"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if text, isError := callDesignSystem(t, srv, tc.args); !isError {
				t.Fatalf("%s 预期报错，实际成功: %q", tc.name, text)
			}
		})
	}
}
