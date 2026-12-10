package mcodeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"mcode/internal/agentconf"
	"mcode/internal/testenv"
)

func TestSettingsPageMCP_Tree(t *testing.T) {
	testenv.TempHome(t)
	original := scanMCP
	t.Cleanup(func() { scanMCP = original })
	scanMCP = func(agentconf.Options) ([]agentconf.MCPServer, error) {
		return []agentconf.MCPServer{
			{Agent: "claude", Scope: "global", Name: "tree-first-service", Transport: "stdio", Command: "node"},
			{Agent: "claude", Scope: "global", Name: "tree-second-service", Transport: "stdio", Command: "node"},
		}, nil
	}
	dir := settingsTestDir(t)
	st := NewSettingsState(dir, nil, nil)
	st.selectSettingsPage("mcp")
	tt := ui.NewTester(func() { renderPageExtensions(st) }, 1000, 2000)
	waitFor(t, tt, func() bool { return hasText(tt, "tree-first-service") && hasText(tt, "tree-second-service") })
	for _, title := range []string{"MCP 服务", "claude"} {
		if !hasText(tt, title) {
			t.Errorf("缺少标题 %s", title)
		}
	}
	first, ok := tt.Find("tree-first-service")
	if !ok {
		t.Fatal("缺少第一个服务")
	}
	second, ok := tt.Find("tree-second-service")
	if !ok {
		t.Fatal("缺少第二个服务")
	}
	if second.Y <= first.Y || second.X != first.X {
		t.Errorf("服务未纵向排列：%v，%v", first, second)
	}
}
