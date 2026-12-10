package mcodeui

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mcode/internal/config"
	"mcode/internal/testenv"
)

func clearStewardTestDefaults(st *SettingsState) {
	st.cfg.Orchestration.Steward.Name = ""
	st.cfg.Orchestration.Steward.Avatar = ""
	st.cfg.Orchestration.Steward.QuietStart = ""
	st.cfg.Orchestration.Steward.QuietEnd = ""
}

func newStewardSettingsTester(t *testing.T, st *SettingsState, _ bool) *ui.Tester {
	t.Helper()
	return ui.NewTester(func() { renderPageSteward(st) }, 1000, 4000)
}

func TestStewardSettingsModelCatalogExcludesCLI(t *testing.T) {
	cat := modelPickerCatalog{Providers: []ProviderInfo{
		{ID: "claude", Name: "Claude"}, {ID: "codex", Name: "Codex"},
		{ID: "openai", Name: "OpenAI"}, {ID: "anthropic", Name: "Anthropic"},
	}}
	got := frontdeskModelPickerCatalog(cat, config.Config{})
	if len(got.Providers) != 2 || got.Providers[0].ID != "openai" || got.Providers[1].ID != "anthropic" {
		t.Fatalf("前台候选不正确: %+v", got.Providers)
	}
}

func TestStewardSettingsModelLegacySelection(t *testing.T) {
	s := newChatState(NewFakeClient())
	t.Cleanup(s.close)
	s.providers = []ProviderInfo{{ID: "openai", Name: "OpenAI", Models: []ModelInfo{{ID: "gpt-test", Name: "GPT Test"}}}}
	st := NewSettingsState(t.TempDir(), nil, s)
	st.cfg.Orchestration.Steward.Provider = "pi"
	st.cfg.Orchestration.Steward.Model = "magpie-jp/auto/deepseek-v4.1-flash"
	tt := ui.NewTester(func() { renderStewardModelControl(st) }, 1000, 700)
	waitFor(t, tt, func() bool { return hasText(tt, "GPT Test") })
	if hasText(tt, "自动") || hasText(tt, "pi") || hasText(tt, st.cfg.Orchestration.Steward.Model) {
		t.Fatalf("旧来源应显示自动解析出的模型: %v", tt.Texts())
	}
	if st.cfg.Orchestration.Steward.Provider != "pi" || st.cfg.Orchestration.Steward.Model != "magpie-jp/auto/deepseek-v4.1-flash" {
		t.Fatal("显示旧来源时不应修改配置")
	}
	st.cfg.Orchestration.Steward.Provider = "openai"
	st.cfg.Orchestration.Steward.Model = "gpt-test"
	waitFor(t, tt, func() bool { return hasText(tt, "GPT Test") })
}

func TestStewardSettings_Disabled(t *testing.T) {
	st := NewSettingsState(settingsTestDir(t), nil, newChatState(NewFakeClient()))
	st.cfg.Orchestration.Steward.Enabled = false
	tt := newStewardSettingsTester(t, st, false)
	if !hasText(tt, "启用总管") {
		t.Fatalf("未启用时缺少总开关: %v", tt.Texts())
	}
	for _, text := range []string{"前台模型", "启用安静时段", "无进展提醒", "方案模型", "尚未启用"} {
		if hasText(tt, text) {
			t.Fatalf("未启用时不应显示 %q", text)
		}
	}
	if err := tt.Click("切换启用总管"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, text := range []string{"前台模型", "启用安静时段", "无进展提醒"} {
		if !hasText(tt, text) {
			t.Fatalf("启用后缺少 %q: %v", text, tt.Texts())
		}
	}
}

func TestStewardSettings_NoProgress(t *testing.T) {
	st := NewSettingsState(settingsTestDir(t), nil, nil)
	st.cfg.Orchestration.Steward.Enabled = true
	st.cfg.Orchestration.Steward.NoProgressOff = false
	st.cfg.Orchestration.Steward.NoProgressMinutes = 0
	tt := newStewardSettingsTester(t, st, false)
	if !hasText(tt, "45 分钟") {
		t.Fatalf("默认应显示 45 分钟: %v", tt.Texts())
	}
	if err := tt.Click("无进展提醒"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	if !st.cfg.Orchestration.Steward.NoProgressOff {
		t.Fatal("选择关闭后提醒仍然开启")
	}
	if err := tt.Click("无进展提醒"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("30 分钟"); err != nil {
		t.Fatal(err)
	}
	if st.cfg.Orchestration.Steward.NoProgressOff || st.cfg.Orchestration.Steward.NoProgressMinutes != 30 {
		t.Fatalf("选择 30 分钟后配置不正确: %+v", st.cfg.Orchestration.Steward)
	}
	st.cfg.Orchestration.Steward.NoProgressMinutes = 37
	st.publish(settingsDomainCfg)
	tt.Frame()
	if !hasText(tt, "37 分钟") {
		t.Fatalf("自定义值应显示在选择框中: %v", tt.Texts())
	}
}

func TestStewardSettings_NotInSwarm(t *testing.T) {
	for _, section := range pageSwarm.Sections {
		for _, row := range section.Rows {
			if row.ID == "row-steward-open" {
				t.Fatal("编排页仍包含总管入口")
			}
		}
	}
}

func TestStewardNav_Searchable(t *testing.T) {
	var swarm *settingsNavDef
	pages := settingsPages()
	for i := range pages {
		if pages[i].id == "swarm" {
			swarm = &pages[i]
		}
	}
	if swarm == nil || swarm.title != "编排与总管" {
		t.Fatalf("设置导航缺少编排与总管页")
	}
	for _, q := range []string{"默默", "昵称", "总管", "steward"} {
		matched := strings.Contains(strings.ToLower(swarm.title), strings.ToLower(q)) || strings.Contains(strings.ToLower(swarm.id), strings.ToLower(q))
		for _, kw := range swarm.keywords {
			matched = matched || strings.Contains(strings.ToLower(kw), strings.ToLower(q))
		}
		if !matched {
			t.Fatalf("设置导航搜索 %q 未命中总管相关关键词，关键词为 %v", q, swarm.keywords)
		}
	}
}

func TestStewardSettings_QuietHours(t *testing.T) {
	st := NewSettingsState(settingsTestDir(t), nil, newChatState(NewFakeClient()))
	clearStewardTestDefaults(st)
	st.cfg.Orchestration.Steward.Enabled = true
	tt := newStewardSettingsTester(t, st, false)
	if !hasText(tt, "启用安静时段") || hasText(tt, "时间范围") {
		t.Fatalf("关闭时只显示开关: %v", tt.Texts())
	}
	if err := tt.Click("切换启用安静时段"); err != nil {
		t.Fatalf("打开安静时段失败: %v", err)
	}
	tt.Frame()
	if st.cfg.Orchestration.Steward.QuietStart != stewardQuietDefaultStart || st.cfg.Orchestration.Steward.QuietEnd != stewardQuietDefaultEnd {
		t.Fatalf("打开后应写入默认时段")
	}
	if !hasText(tt, "时间范围") {
		t.Fatalf("打开后应显示时间范围: %v", tt.Texts())
	}
	for _, label := range []string{"安静时段开始", "安静时段结束"} {
		if _, ok := tt.AccessByRole(ui.RolePopUpButton, label); !ok {
			t.Fatalf("缺少 %q 选择框: %v", label, tt.Texts())
		}
	}
	if err := tt.Click("切换启用安静时段"); err != nil {
		t.Fatalf("关闭安静时段失败: %v", err)
	}
	tt.Frame()
	if st.cfg.Orchestration.Steward.QuietStart != "" || st.cfg.Orchestration.Steward.QuietEnd != "" {
		t.Fatalf("关闭后应清空时段")
	}
}

func TestStewardQuietClockOptions(t *testing.T) {
	options := stewardQuietClockOptions("23:30")
	if len(options) != 48 || options[0] != "00:00" || options[47] != "23:30" {
		t.Fatalf("默认选项不对: %v", options)
	}
	options = stewardQuietClockOptions("07:15")
	if len(options) != 49 || options[15] != "07:15" {
		t.Fatalf("未知时刻应按序插入: %v", options)
	}
}

func TestStewardSettings_NameAndAvatar(t *testing.T) {
	st := NewSettingsState(settingsTestDir(t), nil, newChatState(NewFakeClient()))
	clearStewardTestDefaults(st)
	st.cfg.Orchestration.Steward.Enabled = true
	tt := newStewardSettingsTester(t, st, false)
	if err := tt.Click("编辑昵称"); err != nil {
		t.Fatalf("聚焦昵称输入失败: %v", err)
	}
	tt.Type("  小助  ")
	if st.cfg.Orchestration.Steward.Name != "小助" {
		t.Fatalf("昵称应去空白后写入配置")
	}
	if err := tt.Click("编辑头像"); err != nil {
		t.Fatalf("聚焦头像输入失败: %v", err)
	}
	tt.Type("🤖🤖🤖")
	if st.cfg.Orchestration.Steward.Avatar != "🤖🤖" {
		t.Fatalf("头像只应保留前 2 个 rune")
	}
}

func TestStewardSettings_MovedRows(t *testing.T) {
	st := NewSettingsState(settingsTestDir(t), nil, newChatState(NewFakeClient()))
	st.cfg.Orchestration.Steward.Enabled = true
	foundHome := false
	for _, sec := range pageSteward.Sections {
		for _, row := range sec.Rows {
			foundHome = foundHome || row.ID == "row-steward-home-dir"
		}
	}
	if !foundHome {
		t.Fatal("总管设置页缺少主目录")
	}
}

func TestSettingsSteward_PageOperations(t *testing.T) {
	testenv.TempHome(t)
	st := NewSettingsState(settingsTestDir(t), nil, nil)
	if err := config.Update(st.dataDir, func(cfg *config.Config) error {
		cfg.Orchestration.Steward.Enabled = false
		cfg.Orchestration.Steward.EnabledChoice = false
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	st.OpenPage("steward")
	tt := ui.NewTester(func() { renderPageSwarm(st) }, 1000, 4000)
	if id, _ := settingsTreeSheetState(st); st.currentPage != "swarm" || id != "" {
		t.Fatalf("页面或面板不正确: %s/%s", st.currentPage, id)
	}
	waitFor(t, tt, func() bool { return hasText(tt, "切换启用总管") })
	if err := tt.Click("切换启用总管"); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(st.dataDir)
	if err != nil || !cfg.Orchestration.Steward.Enabled || !cfg.Orchestration.Steward.EnabledChoice {
		t.Fatalf("总管开关未落盘: %+v, %v", cfg.Orchestration.Steward, err)
	}
	if err := tt.Click("切换启用总管"); err != nil {
		t.Fatal(err)
	}
	cfg, err = config.Load(st.dataDir)
	if err != nil || cfg.Orchestration.Steward.Enabled || !cfg.Orchestration.Steward.EnabledChoice {
		t.Fatalf("关闭总管未落盘: %+v, %v", cfg.Orchestration.Steward, err)
	}
}

// TestStewardEffort_ModelCapsules 验证前台模型与任务模型胶囊的推理强度选择、写入与清空行为。
func TestStewardEffort_ModelCapsules(t *testing.T) {
	testenv.TempHome(t)
	s := newChatState(NewFakeClient())
	t.Cleanup(s.close)
	s.providers = []ProviderInfo{{
		ID:        "openai",
		Name:      "OpenAI",
		Available: true,
		Models: []ModelInfo{{
			ID:            "gpt-test",
			Name:          "GPT Test",
			Efforts:       []string{"low", "medium", "high"},
			DefaultEffort: "medium",
		}},
	}}
	st := NewSettingsState(settingsTestDir(t), nil, s)
	st.cfg.Providers.OpenAI.Enabled = true
	st.cfg.Orchestration.Steward.Provider = "openai"
	st.cfg.Orchestration.Steward.Model = "gpt-test"
	st.cfg.Orchestration.Steward.Effort = "low"
	st.cfg.Orchestration.Steward.TaskProvider = "openai"
	st.cfg.Orchestration.Steward.TaskModel = "gpt-test"
	st.cfg.Orchestration.Steward.TaskEffort = "low"

	t.Cleanup(func() {
		for _, k := range []string{"steward-model-steward-model", "steward-task-model-steward-task-model", "composer-steward-model-composer-steward-model"} {
			modelPickerStatesMu.Lock()
			delete(modelPickerStates, k)
			modelPickerStatesMu.Unlock()
		}
	})

	// 1. 设置页「前台模型」胶囊通过 OnEffort 写入 Steward.Effort，点「自动」一并清空。
	ttFront := ui.NewTester(func() { renderStewardModelControl(st) }, 1000, 700)
	if err := ttFront.Click("选择前台模型"); err != nil {
		t.Fatalf("打开前台模型胶囊失败: %v", err)
	}
	ttFront.Advance(time.Second)
	ttFront.Frame()
	clickEffortSlider(t, ttFront, 1)
	if st.cfg.Orchestration.Steward.Effort != "high" {
		t.Fatalf("前台模型推理强度未写入配置: %+v", st.cfg.Orchestration.Steward)
	}
	modelPickerStateFor("steward-model-steward-model").setMenuOpen(false)
	ttFront.Frame()
	if err := ttFront.Click("自动"); err != nil {
		t.Fatalf("点击前台模型自动按钮失败: %v", err)
	}
	if st.cfg.Orchestration.Steward.Provider != "" || st.cfg.Orchestration.Steward.Model != "" || st.cfg.Orchestration.Steward.Effort != "" {
		t.Fatalf("清空前台模型时应一并清空 Effort: %+v", st.cfg.Orchestration.Steward)
	}

	// 2. 设置页「任务模型」胶囊通过 OnEffort 写入 TaskEffort，点「自动」一并清空。
	ttTask := ui.NewTester(func() { renderStewardTaskModelControl(st) }, 1000, 700)
	if err := ttTask.Click("选择任务模型"); err != nil {
		t.Fatalf("打开任务模型胶囊失败: %v", err)
	}
	ttTask.Advance(time.Second)
	ttTask.Frame()
	clickEffortSlider(t, ttTask, 1)
	if st.cfg.Orchestration.Steward.TaskEffort != "high" {
		t.Fatalf("任务模型推理强度未写入配置: %+v", st.cfg.Orchestration.Steward)
	}
	modelPickerStateFor("steward-task-model-steward-task-model").setMenuOpen(false)
	ttTask.Frame()
	if err := ttTask.Click("自动"); err != nil {
		t.Fatalf("点击任务模型自动按钮失败: %v", err)
	}
	if st.cfg.Orchestration.Steward.TaskProvider != "" || st.cfg.Orchestration.Steward.TaskModel != "" || st.cfg.Orchestration.Steward.TaskEffort != "" {
		t.Fatalf("清空任务模型时应一并清空 TaskEffort: %+v", st.cfg.Orchestration.Steward)
	}

	// 3. 输入区前台模型胶囊同样读取并保存 Steward.Effort。
	setChatSettings(s, st)
	t.Cleanup(func() { setChatSettings(s, nil) })
	st.cfg.Orchestration.Steward.Provider = "openai"
	st.cfg.Orchestration.Steward.Model = "gpt-test"
	st.cfg.Orchestration.Steward.Effort = "low"
	ttComp := ui.NewTester(func() { renderStewardComposerModel(s) }, 1000, 700)
	if err := ttComp.Click("选择前台模型"); err != nil {
		t.Fatalf("打开输入区前台模型胶囊失败: %v", err)
	}
	ttComp.Advance(time.Second)
	ttComp.Frame()
	clickEffortSlider(t, ttComp, 1)
	if st.cfg.Orchestration.Steward.Effort != "high" {
		t.Fatalf("输入区前台模型推理强度未写入配置: %+v", st.cfg.Orchestration.Steward)
	}
}
