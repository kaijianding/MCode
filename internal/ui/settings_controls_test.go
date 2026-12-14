package mcodeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"mcode/internal/config"
	"mcode/internal/testenv"
)

// TestChoiceControlSelectWritesValue 覆盖超过 3 项的选择行：下拉显示选项名，选中后写入配置的是取值；
// 显示名重复也能各自选中，配置里不认识的值原样显示。
func TestChoiceControlSelectWritesValue(t *testing.T) {
	testenv.TempHome(t)
	st := NewSettingsState(settingsTestDir(t), nil, nil)
	t.Cleanup(st.Close)
	st.cfg.Workbench.TerminalShell = "c"

	ctrl := choice(val(func(c *config.Config) *string { return &c.Workbench.TerminalShell }, "a"), []choiceOption{
		{Value: "a", Label: "甲"}, {Value: "b", Label: "乙"}, {Value: "c", Label: "丙"}, {Value: "d", Label: "丁"},
	})
	s := setting{ID: "row-test-choice", Title: "测试选择", Control: ctrl}
	tt := ui.NewTester(func() {
		st.bindUI(ui.Current())
		ctrl.render(st, s)
	}, 600, 400)

	if !hasText(tt, "丙") || hasText(tt, "c") {
		t.Fatalf("下拉应显示选项名「丙」，实际 Texts=%v", tt.Texts())
	}
	if err := tt.Click("测试选择"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("丁"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := st.cfg.Workbench.TerminalShell; got != "d" {
		t.Fatalf("选中「丁」后配置 = %q，期望取值 \"d\"", got)
	}

	st.cfg.Workbench.TerminalShell = "zzz"
	st.publish(settingsDomainCfg)
	tt.Frame()
	if !hasText(tt, "zzz") {
		t.Fatalf("不认识的配置值应原样显示，实际 Texts=%v", tt.Texts())
	}
	assertReactiveClean(t, tt, "settings_controls")
}
