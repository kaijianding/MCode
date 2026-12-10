package mcodeui

import (
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mcode/internal/config"
	"mcode/internal/reviewcheck"
	"mcode/internal/testenv"
)

func TestSwarmPairs_SaveUpdateDeletePersistence(t *testing.T) {
	testenv.TempHome(t)
	dataDir := settingsTestDir(t)
	st := NewSettingsState(dataDir, nil, nil)

	// 1. 新建配对
	effortHigh := "high"
	draft := config.SwarmPair{
		Name:           "Code Review Pair",
		LeadProvider:   config.ProviderClaude,
		LeadModel:      "claude-3-7-sonnet",
		LeadEffort:     &effortHigh,
		LeadFastMode:   true,
		WorkerProvider: config.ProviderCodex,
		WorkerModel:    "gpt-4o",
	}

	saved := swarmPairSave(st, draft, true)
	if saved.ID == "" {
		t.Fatalf("expected non-empty ID after swarmPairSave")
	}
	if len(st.cfg.Orchestration.Pairs) != 1 {
		t.Fatalf("expected 1 pair in state, got %d", len(st.cfg.Orchestration.Pairs))
	}

	// 重新从磁盘加载配置，验证持久化
	cfgDisk, err := config.Load(dataDir)
	if err != nil {
		t.Fatalf("config.Load failed: %v", err)
	}
	if len(cfgDisk.Orchestration.Pairs) != 1 {
		t.Fatalf("expected 1 pair persisted to disk, got %d", len(cfgDisk.Orchestration.Pairs))
	}
	if cfgDisk.Orchestration.Pairs[0].ID != saved.ID || cfgDisk.Orchestration.Pairs[0].Name != "Code Review Pair" {
		t.Fatalf("persisted pair mismatch: %+v", cfgDisk.Orchestration.Pairs[0])
	}

	// 2. 编辑配对
	saved.Name = "Updated Pair Name"
	saved.WorkerModel = "gpt-4o-mini"
	updated := swarmPairSave(st, saved, false)
	if updated.Name != "Updated Pair Name" || updated.WorkerModel != "gpt-4o-mini" {
		t.Fatalf("expected updated fields, got %+v", updated)
	}

	cfgDisk2, err := config.Load(dataDir)
	if err != nil {
		t.Fatalf("config.Load failed: %v", err)
	}
	if len(cfgDisk2.Orchestration.Pairs) != 1 || cfgDisk2.Orchestration.Pairs[0].Name != "Updated Pair Name" || cfgDisk2.Orchestration.Pairs[0].WorkerModel != "gpt-4o-mini" {
		t.Fatalf("persisted updated pair mismatch: %+v", cfgDisk2.Orchestration.Pairs[0])
	}

	// 3. 删除配对
	deleted := swarmPairDelete(st, saved.ID)
	if !deleted {
		t.Fatalf("expected swarmPairDelete to return true")
	}
	if len(st.cfg.Orchestration.Pairs) != 0 {
		t.Fatalf("expected 0 pairs in state after delete, got %d", len(st.cfg.Orchestration.Pairs))
	}

	cfgDisk3, err := config.Load(dataDir)
	if err != nil {
		t.Fatalf("config.Load failed: %v", err)
	}
	if len(cfgDisk3.Orchestration.Pairs) != 0 {
		t.Fatalf("expected 0 pairs persisted after delete, got %d", len(cfgDisk3.Orchestration.Pairs))
	}
}

func TestSwarmPairTitle(t *testing.T) {
	testenv.TempHome(t)
	providers := []ProviderInfo{
		{
			ID:   config.ProviderClaude,
			Name: "Claude",
			Models: []ModelInfo{
				{ID: "claude-3-7-sonnet", Name: "Claude 3.7 Sonnet"},
			},
		},
		{
			ID:   config.ProviderCodex,
			Name: "Codex",
			Models: []ModelInfo{
				{ID: "gpt-4o", Name: "GPT-4o"},
			},
		},
	}

	// 自定义名称
	p1 := config.SwarmPair{
		Name: "我的配对",
	}
	if got := swarmPairTitle(p1, providers); got != "我的配对" {
		t.Errorf("expected '我的配对', got %q", got)
	}

	// 自动拼接模型名
	p2 := config.SwarmPair{
		LeadProvider:   config.ProviderClaude,
		LeadModel:      "claude-3-7-sonnet",
		WorkerProvider: config.ProviderCodex,
		WorkerModel:    "gpt-4o",
	}
	if got := swarmPairTitle(p2, providers); got != "Claude 3.7 Sonnet + GPT-4o" {
		t.Errorf("expected 'Claude 3.7 Sonnet + GPT-4o', got %q", got)
	}

	// 空值默认占位名
	p3 := config.SwarmPair{
		LeadProvider: config.ProviderClaude,
	}
	if got := swarmPairTitle(p3, providers); got != "任意模型 + 跟随主代理" {
		t.Errorf("expected '任意模型 + 跟随主代理', got %q", got)
	}
}

func newSwarmPageTester(st *SettingsState) *ui.Tester {
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(1100)).Children(func() { renderPageSwarm(st) })
	}, 1200, 7000)
	tt.Frame()
	return tt
}

// 页面状态按 SettingsState 复用同一个指针，Close 后清零。
func TestSettingsState_SwarmPagePointers(t *testing.T) {
	testenv.TempHome(t)
	st := NewSettingsState(settingsTestDir(t), nil, nil)

	first := getSwarmUIState(st)
	if second := getSwarmUIState(st); second != first {
		t.Fatal("getSwarmUIState 必须复用同一个指针")
	}
	firstTiers := getSwarmTiersUIState(st)
	if second := getSwarmTiersUIState(st); second != firstTiers {
		t.Fatal("getSwarmTiersUIState 必须复用同一个指针")
	}

	st.Close()
	if st.swarmPage != nil {
		t.Fatal("Close 后 swarmPage 必须为 nil")
	}
	if st.swarmTiersPage != nil {
		t.Fatal("Close 后 swarmTiersPage 必须为 nil")
	}
}

// 子线程提问自动转交：档位选择后写回配置并落盘。
func TestSwarmSettings_AutoForwardQuestionDelay(t *testing.T) {
	testenv.TempHome(t)
	st := NewSettingsState(settingsTestDir(t), nil, nil)
	st.cfg.Orchestration.AutoForwardQuestionSeconds = 0
	// 转交行位于高级分组。
	setSettingsSectionExpandedFor(st, advancedOrchestration.ID, true)
	tt := ui.NewTester(func() {
		renderSettingsTreeSection(st, advancedOrchestration, false)
	}, 1000, 4000)
	tt.Frame()
	for _, text := range []string{"无人回答时转给主代理", "关闭"} {
		if !hasText(tt, text) {
			t.Fatalf("自动转交行缺少文案 %q: %v", text, tt.Texts())
		}
	}
	if err := tt.Click("无人回答时转给主代理"); err != nil {
		t.Fatalf("open auto forward select failed: %v", err)
	}
	if err := tt.Click("3 分钟"); err != nil {
		t.Fatalf("click auto forward option failed: %v", err)
	}
	waitFor(t, tt, func() bool { return st.cfg.Orchestration.AutoForwardQuestionSeconds == 180 })

	loaded, err := config.Load(st.dataDir)
	if err != nil {
		t.Fatalf("config.Load failed: %v", err)
	}
	if loaded.Orchestration.AutoForwardQuestionSeconds != 180 {
		t.Fatalf("落盘的自动转交秒数 = %d，想要 180", loaded.Orchestration.AutoForwardQuestionSeconds)
	}
	if got := loaded.Orchestration.AutoForwardQuestionDelay(); got != 3*time.Minute {
		t.Fatalf("AutoForwardQuestionDelay() = %v，想要 3m", got)
	}
}

// 最多派发轮次：行标题、说明文字与当前取值按配置渲染，0 显示为不限制。
func TestSwarmSettings_MaxRoundsRow(t *testing.T) {
	testenv.TempHome(t)
	st := NewSettingsState(settingsTestDir(t), nil, nil)
	setSettingsSectionExpandedFor(st, advancedOrchestration.ID, true)

	tt := ui.NewTester(func() { renderSettingsTreeSection(st, advancedOrchestration, false) }, 1000, 4000)
	if !hasText(tt, "最多派发轮次") {
		t.Fatalf("max rounds row must render with its description: %v", tt.Texts())
	}
	if err := tt.Click("编辑最多派发轮次"); err != nil {
		t.Fatal(err)
	}
	tt.Command("selectAll")
	tt.Command("copy")
	if got := tt.Clipboard(); got != "10" {
		t.Fatalf("default max rounds = %q, want 10", got)
	}

	st.cfg.Orchestration.MaxRounds = 7
	tt2 := ui.NewTester(func() { renderSettingsTreeSection(st, advancedOrchestration, false) }, 1000, 4000)
	if err := tt2.Click("编辑最多派发轮次"); err != nil {
		t.Fatal(err)
	}
	tt2.Command("selectAll")
	tt2.Command("copy")
	if got := tt2.Clipboard(); got != "7" {
		t.Fatalf("configured max rounds = %q, want 7", got)
	}
}

func TestSwarmSettings_PairEditorAndPreset(t *testing.T) {
	testenv.TempHome(t)
	st := NewSettingsState(settingsTestDir(t), nil, nil)
	tt := newSwarmPageTester(st)
	if err := tt.Click("添加配对"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("编辑配对名称"); err != nil {
		t.Fatal(err)
	}
	tt.Type("测试配对")
	title, ok := tt.Find("添加模型配对")
	if !ok {
		t.Fatal("pair editor must be visible")
	}
	tt.Scroll(ui.Point{X: title.X + 100, Y: title.Y + 60}, 0, 10000)
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(st.dataDir)
	if err != nil || len(loaded.Orchestration.Pairs) != 1 || loaded.Orchestration.Pairs[0].Name != "测试配对" {
		t.Fatalf("pair editor must persist new pair: %+v, %v", loaded.Orchestration.Pairs, err)
	}
	if err := tt.Click("编辑"); err != nil {
		t.Fatal(err)
	}
	if !hasText(tt, "编辑模型配对") {
		t.Fatal("edit action must open pair editor")
	}
	if err := tt.Click("取消"); err != nil {
		// 编辑器复用滚动位置，未滚动时按钮在下方。
		title, _ = tt.Find("编辑模型配对")
		tt.Scroll(ui.Point{X: title.X + 100, Y: title.Y + 60}, 0, 10000)
		if err := tt.Click("取消"); err != nil {
			t.Fatal(err)
		}
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	if len(st.cfg.Orchestration.Pairs) != 0 {
		t.Fatal("delete action must remove pair")
	}
	if err := tt.Click("预设组合"); err != nil {
		t.Fatal(err)
	}
	if !hasText(tt, "编排预设组合") || !hasText(tt, "等待") || !hasText(tt, "需要配置 Claude") {
		t.Fatalf("preset must show missing dependencies: %v", tt.Texts())
	}
}

func TestSwarmSettings_LockedAutoActions(t *testing.T) {
	testenv.TempHome(t)
	st := NewSettingsState(settingsTestDir(t), map[string]bool{
		"swarm-auto-merge": true,
		"swarm-auto-push":  true,
	}, nil)
	tt := newSwarmPageTester(st)
	for _, label := range []string{"切换自动合并", "切换自动推送"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if !st.cfg.Orchestration.AutoMerge || st.cfg.Orchestration.AutoPush {
		t.Fatal("locked auto actions must not change")
	}
}

func TestSwarmPairCapabilitiesResetOnModelChange(t *testing.T) {
	testenv.TempHome(t)
	pair := config.SwarmPair{
		LeadProvider: config.ProviderClaude,
		LeadEffort:   swarmStringPtr("max"), LeadFastMode: true,
		WorkerEffort: swarmStringPtr("high"), WorkerFastMode: true,
	}
	resetSwarmPairCapabilities(&pair, true)
	if pair.LeadEffort != nil || pair.LeadFastMode || pair.WorkerEffort != nil || pair.WorkerFastMode {
		t.Fatal("lead model change must reset capabilities on both inherited sides")
	}
	pair.WorkerProvider, pair.WorkerModel = config.ProviderCodex, "gpt-5.5"
	pair.WorkerEffort, pair.WorkerFastMode = swarmStringPtr("high"), true
	resetSwarmPairCapabilities(&pair, true)
	if pair.WorkerEffort == nil || !pair.WorkerFastMode {
		t.Fatal("independent worker capabilities must remain intact")
	}
	resetSwarmPairCapabilities(&pair, false)
	if pair.WorkerEffort != nil || pair.WorkerFastMode {
		t.Fatal("worker model change must reset its capabilities")
	}
}

func TestSwarmSettings_PageRenderTexts(t *testing.T) {
	testenv.TempHome(t)
	fake := NewFakeClient()
	dataDir := settingsTestDir(t)

	var settings *SettingsState
	tt := ui.NewTester(Root(fake, WithSettings(dataDir, nil), func(s *chatState) {
		settings = getChatSettings(s)
	}), 1200, 7000)

	waitFor(t, tt, func() bool {
		return hasText(tt, "设置")
	})
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("click '设置' failed: %v", err)
	}

	waitFor(t, tt, func() bool {
		return hasText(tt, "编排")
	})
	settings.selectSettingsPage("swarm")
	tt.Frame()

	waitFor(t, tt, func() bool {
		return hasText(tt, "模型配对") &&
			hasText(tt, "自动合并") &&
			hasText(tt, "自动推送")
	})
}

// 「合并前审查」三档选择映射到 ReviewMode（off/ai/human，S-092）。
func TestSwarmReviewModePicker_WritesConsumedField(t *testing.T) {
	testenv.TempHome(t)
	dataDir := settingsTestDir(t)
	st := NewSettingsState(dataDir, nil, nil)

	var done settingsSection
	for _, section := range pageSwarm.Sections {
		if section.ID == "swarm.done" {
			done = section
			break
		}
	}
	tt := ui.NewTester(func() { renderSettingsTreeSection(st, done, false) }, 1000, 4000)
	tt.Frame()
	if err := tt.Click("AI 审查"); err != nil {
		t.Fatalf("click 'AI 审查' failed: %v", err)
	}
	tt.Frame()
	cfg, err := config.Load(dataDir)
	if err != nil {
		t.Fatalf("config.Load failed: %v", err)
	}
	if cfg.Orchestration.ReviewMode != config.ReviewModeAI {
		t.Fatalf("选择 AI 审查应写入 ReviewMode=ai，实际为 %q（%+v）", cfg.Orchestration.ReviewMode, cfg.Orchestration)
	}

	if err := tt.Click("人工审查"); err != nil {
		t.Fatalf("click '人工审查' failed: %v", err)
	}
	tt.Frame()
	cfg, err = config.Load(dataDir)
	if err != nil {
		t.Fatalf("config.Load failed: %v", err)
	}
	if cfg.Orchestration.ReviewMode != config.ReviewModeHuman {
		t.Fatalf("选择人工审查应写入 ReviewMode=human，实际为 %q（%+v）", cfg.Orchestration.ReviewMode, cfg.Orchestration)
	}

	if err := tt.Click("关闭"); err != nil {
		t.Fatalf("click '关闭' failed: %v", err)
	}
	tt.Frame()
	cfg, err = config.Load(dataDir)
	if err != nil {
		t.Fatalf("config.Load failed: %v", err)
	}
	if cfg.Orchestration.ReviewMode != config.ReviewModeOff {
		t.Fatalf("选择关闭应写入 ReviewMode=off，实际为 %q（%+v）", cfg.Orchestration.ReviewMode, cfg.Orchestration)
	}
}

// AI 审查档才显示「审查模型」行。
func TestSwarmReviewModeAIShowsReviewModelRow(t *testing.T) {
	testenv.TempHome(t)
	st := NewSettingsState(settingsTestDir(t), nil, nil)
	st.cfg.Orchestration.ReviewMode = config.ReviewModeAI

	tt := newSwarmPageTester(st)
	if !hasText(tt, "审查模型") {
		t.Fatalf("AI 审查档应显示「审查模型」行，实际文本：%v", tt.Texts())
	}
}

// 编辑配对时草稿是深拷贝：弹层里清掉的档位映射不能写穿到运行态配置（S-094）。
func TestSwarmPairEdit_DraftDoesNotMutateRuntimeConfig(t *testing.T) {
	testenv.TempHome(t)
	dataDir := settingsTestDir(t)
	st := NewSettingsState(dataDir, nil, nil)
	st.cfg.Orchestration.Pairs = []config.SwarmPair{{
		ID:           "pair-1",
		Name:         "配对一",
		LeadProvider: config.ProviderClaude,
		BeeTiers: map[string]config.SwarmTierOverride{
			"deep": {Model: "o1"},
		},
	}}

	tt := newSwarmPageTester(st)
	if err := tt.Click("编辑"); err != nil {
		t.Fatalf("click '编辑' failed: %v", err)
	}
	// 弹层里的「恢复继承」删除的是草稿里的映射，不应该改到 st.cfg。
	if err := tt.Click("恢复继承"); err != nil {
		t.Fatalf("click '恢复继承' failed: %v", err)
	}
	if got := st.cfg.Orchestration.Pairs[0].BeeTiers; len(got) != 1 || got["deep"].Model != "o1" {
		t.Fatalf("编辑草稿不应改动运行态配对的 BeeTiers，实际为 %+v", got)
	}

	if err := tt.Click("取消"); err != nil {
		t.Fatalf("click '取消' failed: %v", err)
	}
	st.save()
	loaded, err := config.Load(dataDir)
	if err != nil {
		t.Fatalf("config.Load failed: %v", err)
	}
	if len(loaded.Orchestration.Pairs) != 1 || len(loaded.Orchestration.Pairs[0].BeeTiers) != 1 {
		t.Fatalf("取消编辑后落盘的配对不应丢掉档位映射，实际为 %+v", loaded.Orchestration.Pairs)
	}
}

// newSwarmReviewSettingsWithProject 构造一个已选中项目会话的设置页状态，
// 供需要 currentProjectDir() 的审查漏斗测试使用。
func newSwarmReviewSettingsWithProject(t *testing.T, dataDir, projectDir string) *SettingsState {
	t.Helper()
	chat := &chatState{
		selectedThreadID: "thread-review",
		threads:          []Thread{{ID: "thread-review", ProjectID: "proj-review"}},
		projects:         []Project{{ID: "proj-review", Path: projectDir}},
	}
	return NewSettingsState(dataDir, nil, chat)
}

// 保存检查命令只覆盖 Command，项目配置里原有的超时与跑测试开关必须保留。
func TestSwarmReviewCheckCommandSave(t *testing.T) {
	testenv.TempHome(t)
	dataDir := settingsTestDir(t)
	projectDir := t.TempDir()
	if err := reviewcheck.SaveProjectConfig(dataDir, projectDir, reviewcheck.ProjectConfig{
		Command:        "",
		TimeoutSeconds: 300,
		RunTests:       true,
	}); err != nil {
		t.Fatalf("准备项目检查配置失败: %v", err)
	}

	st := newSwarmReviewSettingsWithProject(t, dataDir, projectDir)
	st.cfg.Orchestration.ReviewMode = config.ReviewModeAI
	tt := ui.NewTester(func() { renderPageProject(st) }, 1000, 1600)
	tt.Frame()

	if hasText(tt, "保存检查命令") {
		t.Fatal("审查检查命令不应渲染独立保存按钮")
	}
	if err := tt.Click("编辑审查检查命令"); err != nil {
		t.Fatalf("click check command input failed: %v", err)
	}
	tt.Type("go test ./...")
	waitFor(t, tt, func() bool { return st.reviewCheckCommand == "go test ./..." })

	tt.Key(0, ui.KeyEnter)
	waitFor(t, tt, func() bool { return st.reviewCheckSaved && st.reviewCheckErr == "" })

	got, err := reviewcheck.LoadProjectConfig(dataDir, projectDir)
	if err != nil {
		t.Fatalf("读回项目检查配置失败: %v", err)
	}
	if got.Command != "go test ./..." {
		t.Fatalf("保存后的检查命令 = %q，想要 %q", got.Command, "go test ./...")
	}
	if got.TimeoutSeconds != 300 {
		t.Fatalf("保存检查命令不应覆盖超时，读回 %d 秒，想要 300", got.TimeoutSeconds)
	}
	if !got.RunTests {
		t.Fatal("保存检查命令不应覆盖 RunTests，读回被关掉了")
	}
}

// 输入行数上限后写入 cfg.Orchestration.ReviewMaxChangedLines 并落盘。
func TestSwarmReviewMaxChangedLinesSave(t *testing.T) {
	testenv.TempHome(t)
	st := NewSettingsState(settingsTestDir(t), nil, nil)
	st.cfg.Orchestration.ReviewMode = config.ReviewModeAI
	setSettingsSectionExpandedFor(st, advancedOrchestration.ID, true)
	tt := ui.NewTester(func() { renderSettingsTreeSection(st, advancedOrchestration, false) }, 1000, 4000)
	if err := tt.Click("编辑自动通过行数上限"); err != nil {
		t.Fatal(err)
	}
	tt.Command("selectAll")
	tt.Type("123")
	tt.Key(0, ui.KeyEnter)
	waitFor(t, tt, func() bool { return st.cfg.Orchestration.ReviewMaxChangedLines == 123 })
	val := 123
	loaded, err := config.Load(st.dataDir)
	if err != nil {
		t.Fatalf("config.Load failed: %v", err)
	}
	if loaded.Orchestration.ReviewMaxChangedLines != val {
		t.Fatalf("落盘的行数上限 = %d，想要 %d", loaded.Orchestration.ReviewMaxChangedLines, val)
	}
}

func TestSwarmSections_Reorganized(t *testing.T) {
	sections := pageSwarm.Sections[:swarmOrchestrationSectionCount]
	var main, pairs, tiers, done, advanced int = -1, -1, -1, -1, -1
	for i, sec := range sections {
		switch sec.ID {
		case "swarm.main":
			main = i
		case "swarm.pairs":
			pairs = i
		case "swarm.tiers":
			tiers = i
		case "swarm.done":
			done = i
		case "advanced.orchestration":
			advanced = i
		case "swarm.forward", "swarm.plan", "swarm.messages", "swarm.models":
			t.Fatalf("旧分节仍存在: %s", sec.ID)
		}
	}
	if main < 0 || pairs != main+1 || tiers != pairs+1 || done != tiers+1 || advanced != len(sections)-1 {
		t.Fatalf("分节顺序错误: main=%d pairs=%d tiers=%d done=%d advanced=%d", main, pairs, tiers, done, advanced)
	}
	if sections[main].Title != "核心" || sections[advanced].Title != "高级" {
		t.Fatal("分节标题错误")
	}
	ids := func(sec settingsSection) []string {
		var result []string
		for _, row := range sec.Rows {
			result = append(result, row.ID)
		}
		return result
	}
	if got, want := ids(sections[main]), []string{"row-swarm-enabled", "row-swarm-policy-style", "row-swarm-collab-mode"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("核心行错误: %v", got)
	}
	if got, want := ids(sections[pairs]), []string{"block-swarm-pairs", "row-swarm-default-model"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("配对行错误: %v", got)
	}
	if got, want := ids(sections[advanced]), []string{
		"row-swarm-workspace-mode", "row-swarm-auto-forward-question", "row-swarm-retry-failed",
		"row-swarm-auto-pops-bees", "row-swarm-max-bees", "row-swarm-max-rounds",
		"row-swarm-bee-timeout", "row-swarm-request-timeout", "row-swarm-review-max-lines",
	}; !reflect.DeepEqual(got, want) {
		t.Fatalf("高级行错误: %v", got)
	}
}

func TestSwarmSettings_PairEditorRedesignLayoutAndReset(t *testing.T) {
	testenv.TempHome(t)
	setAppReduceMotion(t, true)
	st := NewSettingsState(settingsTestDir(t), nil, nil)
	workerEff := "high"
	st.cfg.Orchestration.Pairs = []config.SwarmPair{{
		ID:             "pair-redesign",
		Name:           "配对测试",
		LeadProvider:   config.ProviderClaude,
		LeadModel:      "claude-3-7-sonnet",
		WorkerProvider: config.ProviderCodex,
		WorkerModel:    "gpt-4o",
		WorkerEffort:   &workerEff,
		WorkerFastMode: true,
		BeeTiers: map[string]config.SwarmTierOverride{
			"read": {
				Provider: config.ProviderClaude,
				Model:    "claude-3-5-haiku",
			},
		},
	}}
	for i := range st.cfg.Orchestration.Tiers {
		if st.cfg.Orchestration.Tiers[i].ID == "edit" {
			st.cfg.Orchestration.Tiers[i].Provider = ""
			st.cfg.Orchestration.Tiers[i].Model = ""
		}
	}

	tt := ui.NewTesterWith(func() {
		ui.Column().Style(style.Width(1100)).Children(func() { renderPageSwarm(st) })
	}, 1200, 7000, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	tt.Frame()

	if err := tt.Click("编辑"); err != nil {
		t.Fatalf("click '编辑' failed: %v", err)
	}
	tt.Frame()
	if !hasText(tt, "编辑模型配对") {
		t.Fatalf("pair editor popover did not open: %v", tt.Texts())
	}

	nameRect, ok := tt.Find("编辑配对名称")
	if !ok {
		t.Fatal("missing '编辑配对名称' input")
	}
	if nameRect.W <= 300 {
		t.Fatalf("expected pair name input width > 300, got %.1f", nameRect.W)
	}

	resetWorkerRect, ok := tt.Find("还原为与主代理相同")
	if !ok {
		t.Fatal("missing '还原为与主代理相同' reset icon button")
	}
	if resetWorkerRect.W > 28 {
		t.Fatalf("expected compact reset icon button width <= 28, got %.1f", resetWorkerRect.W)
	}
	if _, hasWideReset := tt.Find("与主代理相同"); hasWideReset {
		t.Fatal("wide '与主代理相同' text button must not be shown when worker model is customized")
	}

	leadRect, ok := tt.Find("选择主代理模型")
	if !ok {
		t.Fatal("missing '选择主代理模型' capsule")
	}
	workerRect, ok := tt.Find("选择子代理模型")
	if !ok {
		t.Fatal("missing '选择子代理模型' capsule")
	}
	readRect, ok := tt.Find("选择只读档模型")
	if !ok {
		t.Fatal("missing '选择只读档模型' capsule")
	}
	editRect, ok := tt.Find("选择执行档模型")
	if !ok {
		t.Fatal("missing '选择执行档模型' capsule")
	}
	leadRight := leadRect.X + leadRect.W
	for _, item := range []struct {
		name string
		r    ui.Rect
	}{
		{"选择子代理模型", workerRect},
		{"选择只读档模型", readRect},
		{"选择执行档模型", editRect},
	} {
		if diff := math.Abs(float64((item.r.X + item.r.W) - leadRight)); diff > 1.5 {
			t.Fatalf("%s right edge %.2f misaligned with lead right edge %.2f (diff %.2f > 1.5)",
				item.name, item.r.X+item.r.W, leadRight, diff)
		}
	}

	if !hasText(tt, "跟随子代理") {
		t.Fatalf("expected unconfigured inherited tier to display '跟随子代理': %v", tt.Texts())
	}
	if hasText(tt, "继承 · 跟随会话子代理模型") {
		t.Fatal("inherited tier must not display verbose '继承 · 跟随会话子代理模型'")
	}

	if err := tt.Click("还原为与主代理相同"); err != nil {
		t.Fatalf("click '还原为与主代理相同' failed: %v", err)
	}
	tt.Frame()

	uiSt := getSwarmUIState(st)
	if uiSt.draft.WorkerProvider != "" || uiSt.draft.WorkerModel != "" || uiSt.draft.WorkerEffort != nil || uiSt.draft.WorkerFastMode {
		t.Fatalf("expected worker draft fields cleared, got %+v", uiSt.draft)
	}
	if !hasText(tt, "与主代理相同") {
		t.Fatalf("expected worker capsule empty state '与主代理相同' after reset: %v", tt.Texts())
	}
	if _, ok := tt.Find("还原为与主代理相同"); ok {
		t.Fatal("expected '还原为与主代理相同' reset button to disappear after reset")
	}

	leadRect2, ok := tt.Find("选择主代理模型")
	if !ok {
		t.Fatal("missing '选择主代理模型' capsule after reset")
	}
	workerRect2, ok := tt.Find("选择子代理模型")
	if !ok {
		t.Fatal("missing '选择子代理模型' capsule after reset")
	}
	if diff := math.Abs(float64((workerRect2.X + workerRect2.W) - (leadRect2.X + leadRect2.W))); diff > 1.5 {
		t.Fatalf("worker right edge %.2f misaligned with lead right edge %.2f after reset (diff %.2f > 1.5)",
			workerRect2.X+workerRect2.W, leadRect2.X+leadRect2.W, diff)
	}

	if tt.FrameRequested() {
		t.Fatal("expected no pending frame under ReduceMotion after reset")
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if tt.FrameRequested() {
		t.Fatal("expected UI to remain idle without continuous redraw under ReduceMotion")
	}
}

// swarmPairNames 返回当前配对的名称顺序。
func swarmPairNames(pairs []config.SwarmPair) []string {
	names := make([]string, len(pairs))
	for i, p := range pairs {
		names[i] = p.Name
	}
	return names
}

func TestSwarmPairReorder(t *testing.T) {
	testenv.TempHome(t)
	dataDir := settingsTestDir(t)
	st := NewSettingsState(dataDir, nil, nil)
	for _, name := range []string{"A", "B", "C", "D"} {
		swarmPairSave(st, config.SwarmPair{Name: name, LeadProvider: config.ProviderClaude}, true)
	}
	assertOrder := func(want ...string) {
		t.Helper()
		if got := swarmPairNames(st.cfg.Orchestration.Pairs); !reflect.DeepEqual(got, want) {
			t.Fatalf("内存顺序 = %v, want %v", got, want)
		}
		disk, err := config.Load(dataDir)
		if err != nil {
			t.Fatalf("config.Load: %v", err)
		}
		if got := swarmPairNames(disk.Orchestration.Pairs); !reflect.DeepEqual(got, want) {
			t.Fatalf("磁盘顺序 = %v, want %v", got, want)
		}
	}
	assertOrder("A", "B", "C", "D")

	// 正向移动：A 移到下标 2。
	if !swarmPairReorder(st, 0, 2) {
		t.Fatal("正向移动应返回 true")
	}
	assertOrder("B", "C", "A", "D")

	// 反向移动：D 移到最前。
	if !swarmPairReorder(st, 3, 0) {
		t.Fatal("反向移动应返回 true")
	}
	assertOrder("D", "B", "C", "A")

	// 越界与原地不动：返回 false，顺序不变。
	for _, c := range [][2]int{{-1, 1}, {1, -1}, {4, 0}, {0, 4}, {2, 2}} {
		if swarmPairReorder(st, c[0], c[1]) {
			t.Fatalf("swarmPairReorder(%d, %d) 应返回 false", c[0], c[1])
		}
	}
	assertOrder("D", "B", "C", "A")
}
