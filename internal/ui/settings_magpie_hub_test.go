package mcodeui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mcode/internal/locale"
)

func TestSettingsMagpieHub_GatewayStatus(t *testing.T) {
	fake := NewFakeClient()
	fake.customEndpoints = []CustomEndpoint{
		{ID: "ok", Name: "本机网关", BaseURL: "https://example.com/v1", Enabled: true, Magpie: true, HasAPIKey: true},
		{ID: "off", Name: "停用网关", Magpie: true, HasAPIKey: true},
		{ID: "err", Name: "故障网关", Enabled: true, Magpie: true, HasAPIKey: true},
		{ID: "nokey", Name: "缺密钥网关", Enabled: true, Magpie: true},
	}
	fake.SetPiMagpieEndpoints([]PiMagpieEndpoint{{ID: "ok", Models: []PiMagpieModel{{ID: "alpha"}, {ID: "beta"}}}, {ID: "err", Err: "connection refused"}})
	tt, _ := magpiePageWithFake(t, fake, false)
	for _, text := range []string{"已连接 · 2 个模型", "未启用", "连接失败：connection refused", "未设置 API Key"} {
		if !hasText(tt, text) {
			t.Fatalf("缺少状态 %q: %v", text, tt.Texts())
		}
	}
}

func TestSettingsMagpieHub_PersonaAndQuota(t *testing.T) {
	useTestMagpieCatalogRefreshDelays(t)
	fake := NewFakeClient()
	fake.customEndpoints = []CustomEndpoint{{ID: "gw", Name: "本机网关", BaseURL: "https://example.com/v1", Enabled: true, Magpie: true, HasAPIKey: true, PersonaWebURL: "https://magpie.example.com:3430", PersonasJSON: `[{"id":"coder"}]`, PersonaRules: true, HasWebKey: true, QuotaProviders: []string{"codex"}}}
	fake.magpieQuotaProviders = []string{"claude", "codex"}
	fake.SetPiMagpieEndpoints([]PiMagpieEndpoint{{ID: "gw"}})
	tt, st := magpiePageWithFake(t, fake, false)
	if _, ok := tt.Find("人设 1"); !ok {
		t.Fatalf("人设入口或数量缺失: %v", tt.Texts())
	}
	if err := tt.Click("人设 1"); err != nil {
		t.Fatal(err)
	}
	if id, _ := settingsTreeSheetState(st); id != "magpie-personas" {
		t.Fatalf("人设面板未打开: %q", id)
	}
	closeSettingsSheet(st)
	tt.Frame()
	if err := tt.Click("打开 本机网关"); err != nil {
		t.Fatal(err)
	}
	if id, _ := settingsTreeSheetState(st); id != "magpie-gateway" {
		t.Fatalf("面板未打开: %q", id)
	}
	waitMagpie(t, tt, func() bool { return hasText(tt, "菜单栏额度") && hasText(tt, "刷新供应商") })
	waitMagpie(t, tt, func() bool {
		st.mu.Lock()
		defer st.mu.Unlock()
		return st.endpoints.quotaProviderLoadedFor == "gw" && !st.endpoints.quotaProviderLoading
	})
	st.mu.Lock()
	quotaOK := len(st.endpoints.quotaProviderList) == 2 && st.endpoints.editQuotaProviders["codex"] && !st.endpoints.editQuotaProviders["claude"]
	st.mu.Unlock()
	if !quotaOK {
		t.Fatal("额度供应商或选择状态错误")
	}
	for _, provider := range []string{"claude", "codex"} {
		if _, ok := tt.Find(trayQuotaProviderLabel(provider)); !ok {
			t.Fatalf("额度供应商 %q 不可见: %v", provider, tt.Texts())
		}
	}
	beforeRefresh := catalogRefreshCount(st)
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	waitMagpie(t, tt, func() bool { fake.mu.Lock(); defer fake.mu.Unlock(); return len(fake.saveCustomEndpointCalls) == 1 })
	waitCatalogRefreshCycles(t, st, beforeRefresh, 1)
	fake.mu.Lock()
	saved, webKey := fake.saveCustomEndpointCalls[0], fake.saveCustomEndpointWebKeys[0]
	fake.mu.Unlock()
	if !saved.Magpie || saved.PersonaWebURL != "https://magpie.example.com:3430" || saved.PersonasJSON != `[{"id":"coder"}]` || !saved.PersonaRules || webKey != "" || len(saved.QuotaProviders) != 1 || saved.QuotaProviders[0] != "codex" {
		t.Fatalf("保存时人设或额度丢失: %+v", saved)
	}
}

func TestSettingsMagpieHub_PersonaCount(t *testing.T) {
	for _, tc := range []struct {
		name, personas, label string
		known                 bool
	}{
		{"零个人设", "[]", "人设 0", true},
		{"未知数量", "", "人设", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := NewFakeClient()
			fake.customEndpoints = []CustomEndpoint{{ID: "gw", Name: "网关", Magpie: true, Enabled: true, HasAPIKey: true, PersonasJSON: tc.personas}}
			fake.SetPiMagpieEndpoints([]PiMagpieEndpoint{{ID: "gw"}})
			tt, st := magpiePageWithFake(t, fake, false)
			if count, known := magpiePersonaCount(st); count != 0 || known != tc.known {
				t.Fatalf("人设数量 = %d, %v", count, known)
			}
			if _, ok := tt.Find(tc.label); !ok {
				t.Fatalf("找不到入口 %q: %v", tc.label, tt.Texts())
			}
			if !tc.known && countExactText(tt.Texts(), "0") != 0 {
				t.Fatalf("未知人设数量不应显示 0: %v", tt.Texts())
			}
		})
	}
}

func magpieGatewayModelInputLabel() string {
	return locale.T("setExtEditItem", "name", locale.T("setExtGatewayDefaultModel"))
}

func TestSettingsMagpieHub_ClaudeSnapshot(t *testing.T) {
	fake := NewFakeClient()
	fake.SetAgentMagpie(AgentMagpieSetting{Agent: "claude", Mode: "global", Global: AgentMagpieGlobal{Supported: true, State: "missing", Path: "/tmp/claude-settings.json"}})
	tt, st := magpiePageWithFake(t, fake, true)
	waitMagpie(t, tt, func() bool {
		value, known := magpieAgentRouteValue(st, "claude")
		return known && value == "全局" && hasText(tt, "Claude")
	})
	waitMagpie(t, tt, func() bool { return hasText(tt, "配置文件不存在：/tmp/claude-settings.json") })
}

func TestSettingsMagpieHub_GatewayMoreMenu(t *testing.T) {
	useTestMagpieCatalogRefreshDelays(t)
	fake := NewFakeClient()
	tt, st := magpiePageWithFake(t, fake, true)
	if err := tt.Click("打开 测试网关"); err != nil {
		t.Fatal(err)
	}
	waitMagpie(t, tt, func() bool {
		return hasText(tt, "启用 测试网关") && hasText(tt, "删除") && hasText(tt, "刷新")
	})
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	waitMagpie(t, tt, func() bool { return hasText(tt, "确认删除") })
	fake.mu.Lock()
	count := len(fake.deleteCustomEndpointCalls)
	fake.mu.Unlock()
	if count != 0 {
		t.Fatal("确认前不能删除")
	}
	beforeRefresh := catalogRefreshCount(st)
	if err := tt.Click("确认删除"); err != nil {
		t.Fatal(err)
	}
	waitMagpie(t, tt, func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return len(fake.deleteCustomEndpointCalls) == 1 && fake.deleteCustomEndpointCalls[0] == "gw"
	})
	if id, _ := settingsTreeSheetState(st); id != "" {
		t.Fatalf("删除后面板未关闭: %q", id)
	}
	waitCatalogRefreshCycles(t, st, beforeRefresh, 1)
}

func TestMagpieModelSource(t *testing.T) {
	st := NewSettingsState(settingsTestDir(t), nil, nil)
	st.piMagpie.loaded = true
	st.piMagpie.endpoints = []PiMagpieEndpoint{{ID: "gw", ProviderID: "magpie-gw", Selected: []string{"auto/model"}}}
	if id, ok := magpieModelSource(st, "pi", "magpie-gw/auto/model"); !ok || id != "gw" {
		t.Fatalf("匹配结果 = %q, %v", id, ok)
	}
	if _, ok := magpieModelSource(st, "pi", "other/auto/model"); ok {
		t.Fatal("不同供应商不应匹配")
	}
	st.piMagpie.loading = true
	if id, ok := magpieModelSource(st, "pi", "magpie-gw/auto/model"); !ok || id != "gw" {
		t.Fatalf("重载中匹配结果 = %q, %v", id, ok)
	}
}

func TestMagpieConnected(t *testing.T) {
	st := NewSettingsState(settingsTestDir(t), nil, nil)
	st.endpoints.loaded = true
	if connected, known := magpieConnected(st); connected || !known {
		t.Fatalf("空列表 = %v, %v", connected, known)
	}
	st.endpoints.endpoints = []CustomEndpoint{{ID: "gw", Magpie: true, Enabled: true, HasAPIKey: true}}
	st.piMagpie.loading = true
	if connected, known := magpieConnected(st); connected || known {
		t.Fatalf("检测中 = %v, %v", connected, known)
	}
	st.piMagpie.loading = false
	st.piMagpie.loaded = true
	st.piMagpie.endpoints = []PiMagpieEndpoint{{ID: "gw"}}
	if connected, known := magpieConnected(st); !connected || !known {
		t.Fatalf("检测成功 = %v, %v", connected, known)
	}
	st.piMagpie.loading = true
	if connected, known := magpieConnected(st); !connected || !known {
		t.Fatalf("已连接时重载 = %v, %v", connected, known)
	}
	st.piMagpie.endpoints[0].Err = "连接失败"
	if connected, known := magpieConnected(st); connected || !known {
		t.Fatalf("未连接时重载 = %v, %v", connected, known)
	}
}

// magpieGatewaySaveErrClient 让切换保存失败，同时保留 FakeClient 的其他行为。
type magpieGatewaySaveErrClient struct {
	*FakeClient
	err       error
	saveCalls []CustomEndpoint
}

func (c *magpieGatewaySaveErrClient) SaveCustomEndpoint(_ context.Context, ep CustomEndpoint, _, _ string) (CustomEndpoint, error) {
	c.FakeClient.mu.Lock()
	c.saveCalls = append(c.saveCalls, ep)
	c.FakeClient.mu.Unlock()
	return CustomEndpoint{}, c.err
}

func TestMagpieGatewayToggleSave_KeepsToggledEnabled(t *testing.T) {
	useTestMagpieCatalogRefreshDelays(t)
	for _, tc := range []struct {
		name            string
		initial, target bool
	}{
		{"关闭后保存重开仍关闭", true, false},
		{"开启后保存重开仍开启", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := NewFakeClient()
			gw := CustomEndpoint{ID: "gw", Name: "测试网关", BaseURL: "https://example.com/v1", Magpie: true, Enabled: tc.initial, HasAPIKey: true}
			fake.customEndpoints = []CustomEndpoint{gw}
			st := NewSettingsState(settingsTestDir(t), nil, newChatState(&catalogRefreshWatchClient{Client: fake}))
			st.mu.Lock()
			st.endpoints.loaded = true
			st.endpoints.endpoints = []CustomEndpoint{gw}
			st.mu.Unlock()
			openMagpieGatewaySheet(st, "gw")
			tt := ui.NewTester(func() { renderActiveSettingsTreeSheet(st) }, 1200, 4000)
			waitFor(t, tt, func() bool { return hasText(tt, "切换启用 测试网关") })
			if err := tt.Click("网关名称"); err != nil {
				t.Fatal(err)
			}
			tt.Type(" 草稿")
			if err := tt.Click(magpieGatewayModelInputLabel()); err != nil {
				t.Fatal(err)
			}
			tt.Type("draft-model")
			beforeRefresh1 := catalogRefreshCount(st)
			if err := tt.Click("切换启用 测试网关"); err != nil {
				t.Fatal(err)
			}
			waitMagpie(t, tt, func() bool {
				fake.mu.Lock()
				saves := len(fake.saveCustomEndpointCalls)
				fake.mu.Unlock()
				st.mu.Lock()
				defer st.mu.Unlock()
				return saves == 1 && !st.endpoints.toggling && st.endpoints.editEnabled == tc.target &&
					len(st.endpoints.endpoints) == 1 && st.endpoints.endpoints[0].Enabled == tc.target
			})
			waitCatalogRefreshCycles(t, st, beforeRefresh1, 1)
			st.mu.Lock()
			draftName, draftModel := st.endpoints.editName, st.endpoints.editModel
			st.mu.Unlock()
			if !strings.Contains(draftName, "草稿") || draftModel != "draft-model" {
				t.Fatalf("切换重置了草稿: name=%q model=%q", draftName, draftModel)
			}
			beforeRefresh2 := catalogRefreshCount(st)
			if err := tt.Click("保存"); err != nil {
				t.Fatal(err)
			}
			waitMagpie(t, tt, func() bool {
				fake.mu.Lock()
				saves := len(fake.saveCustomEndpointCalls)
				fake.mu.Unlock()
				st.mu.Lock()
				defer st.mu.Unlock()
				return saves == 2 && !st.endpoints.saving && !st.endpoints.editing
			})
			waitCatalogRefreshCycles(t, st, beforeRefresh2, 1)
			fake.mu.Lock()
			toggleSaved := fake.saveCustomEndpointCalls[0]
			formSaved := fake.saveCustomEndpointCalls[1]
			toggleKey, formKey := fake.saveCustomEndpointKeys[0], fake.saveCustomEndpointKeys[1]
			hasAPIKey := fake.customEndpoints[0].HasAPIKey
			fake.mu.Unlock()
			if toggleSaved.Enabled != tc.target || formSaved.Enabled != tc.target {
				t.Fatalf("保存的启用状态错误: toggle=%v form=%v want=%v", toggleSaved.Enabled, formSaved.Enabled, tc.target)
			}
			if toggleKey != "" || formKey != "" || !hasAPIKey {
				t.Fatalf("留空密钥覆盖了已存密钥: toggleKey=%q formKey=%q hasKey=%v", toggleKey, formKey, hasAPIKey)
			}
			if !strings.Contains(formSaved.Name, "草稿") || formSaved.Model != "draft-model" {
				t.Fatalf("表单保存丢失草稿: name=%q model=%q", formSaved.Name, formSaved.Model)
			}
			waitMagpie(t, tt, func() bool { id, _ := settingsTreeSheetState(st); return id == "" })
			openMagpieGatewaySheet(st, "gw")
			waitMagpie(t, tt, func() bool {
				st.mu.Lock()
				defer st.mu.Unlock()
				return st.endpoints.editing && st.endpoints.editID == "gw" && st.endpoints.editEnabled == tc.target &&
					len(st.endpoints.endpoints) == 1 && st.endpoints.endpoints[0].Enabled == tc.target
			})
			assertMagpieGatewaySwitch(t, tt, formSaved.Name, tc.target)
		})
	}
}

func TestMagpieGatewayToggleSave_RollbackOnFailure(t *testing.T) {
	fake := NewFakeClient()
	gw := CustomEndpoint{ID: "gw", Name: "测试网关", Magpie: true, Enabled: true, HasAPIKey: true}
	fake.customEndpoints = []CustomEndpoint{gw}
	client := &magpieGatewaySaveErrClient{FakeClient: fake, err: errors.New("切换失败")}
	st := NewSettingsState(settingsTestDir(t), nil, newChatState(client))
	st.mu.Lock()
	st.endpoints.loaded = true
	st.endpoints.endpoints = []CustomEndpoint{gw}
	st.mu.Unlock()
	tt := ui.NewTester(func() {
		ui.Column().Children(func() {
			renderMagpieGatewaySheetBody(st, "gw")
			ui.Row().Children(func() { renderMagpieGatewaySheetFooter(st) })
		})
	}, 1200, 4000)
	waitMagpie(t, tt, func() bool { return hasText(tt, "切换启用 测试网关") })
	if err := tt.Click("网关名称"); err != nil {
		t.Fatal(err)
	}
	tt.Type(" 草稿")
	if err := tt.Click(magpieGatewayModelInputLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Type("draft-model")
	if err := tt.Click("切换启用 测试网关"); err != nil {
		t.Fatal(err)
	}
	waitMagpie(t, tt, func() bool {
		client.mu.Lock()
		calls := len(client.saveCalls)
		client.mu.Unlock()
		st.mu.Lock()
		defer st.mu.Unlock()
		return calls == 1 && !st.endpoints.toggling
	})
	client.mu.Lock()
	saved := client.saveCalls[0]
	client.mu.Unlock()
	if saved.ID != gw.ID || saved.Enabled {
		t.Fatalf("应请求停用网关 %q，实际 ID=%q enabled=%v", gw.ID, saved.ID, saved.Enabled)
	}
	st.mu.Lock()
	draftEnabled, draftName, draftModel := st.endpoints.editEnabled, st.endpoints.editName, st.endpoints.editModel
	listEnabled := st.endpoints.endpoints[0].Enabled
	st.mu.Unlock()
	if !draftEnabled || !listEnabled {
		t.Fatalf("切换失败后应回滚为启用: draft=%v list=%v", draftEnabled, listEnabled)
	}
	if !strings.Contains(draftName, "草稿") || draftModel != "draft-model" {
		t.Fatalf("切换失败重置了草稿: name=%q model=%q", draftName, draftModel)
	}
	assertMagpieGatewaySwitch(t, tt, gw.Name, true)
}

func assertMagpieGatewaySwitch(t *testing.T, tt *ui.Tester, name string, on bool) {
	t.Helper()
	label := locale.T("setCoreToggleLabel", "title", locale.T("setExtEnableItem", "name", name))
	waitFor(t, tt, func() bool {
		node, ok := tt.AccessNamed(label)
		return ok && !node.Disabled && node.Checked == on
	})
}

func TestCustomEndpointToggle_LeavesOtherDraftUntouched(t *testing.T) {
	useTestMagpieCatalogRefreshDelays(t)
	fake := NewFakeClient()
	a := CustomEndpoint{ID: "a", Name: "网关 A", Magpie: true, Enabled: true}
	b := CustomEndpoint{ID: "b", Name: "网关 B", Magpie: true, Enabled: false}
	fake.customEndpoints = []CustomEndpoint{a, b}
	st := NewSettingsState(settingsTestDir(t), nil, newChatState(&catalogRefreshWatchClient{Client: fake}))
	st.mu.Lock()
	st.endpoints.loaded = true
	st.endpoints.endpoints = []CustomEndpoint{a, b}
	openCustomEndpointForm(st, &b, endpointFormScopeMagpie)
	st.endpoints.editName = "B 未保存"
	st.endpoints.editEnabled = false
	st.mu.Unlock()
	beforeRefresh := catalogRefreshCount(st)
	toggleCustomEndpointEnabled(st, a, false)
	tt := ui.NewTester(func() {}, 100, 100)
	waitMagpie(t, tt, func() bool {
		fake.mu.Lock()
		saves := len(fake.saveCustomEndpointCalls)
		fake.mu.Unlock()
		st.mu.Lock()
		defer st.mu.Unlock()
		return saves == 1 && !st.endpoints.toggling
	})
	waitCatalogRefreshCycles(t, st, beforeRefresh, 1)
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.endpoints.editID != "b" || st.endpoints.editEnabled || st.endpoints.editName != "B 未保存" {
		t.Fatalf("切换影响了其他端点草稿: id=%q enabled=%v name=%q", st.endpoints.editID, st.endpoints.editEnabled, st.endpoints.editName)
	}
	if st.endpoints.endpoints[0].Enabled || st.endpoints.endpoints[1].Enabled {
		t.Fatalf("列表启用状态错误: %+v", st.endpoints.endpoints)
	}
}

type magpieRefreshTestClient struct {
	*FakeClient
	refreshFn       func(context.Context) ([]PiMagpieEndpoint, error)
	quotaProviderFn func(context.Context, string) ([]string, error)
}

func (c *magpieRefreshTestClient) RefreshPiMagpieEndpoints(ctx context.Context) ([]PiMagpieEndpoint, error) {
	if c.refreshFn != nil {
		return c.refreshFn(ctx)
	}
	return c.FakeClient.RefreshPiMagpieEndpoints(ctx)
}

func (c *magpieRefreshTestClient) MagpieQuotaProviders(ctx context.Context, endpointID string) ([]string, error) {
	if c.quotaProviderFn != nil {
		return c.quotaProviderFn(ctx, endpointID)
	}
	return c.FakeClient.MagpieQuotaProviders(ctx, endpointID)
}

func TestSettingsMagpieGateway_RefreshFeedback(t *testing.T) {
	useTestMagpieCatalogRefreshDelays(t)
	fake := NewFakeClient()
	gw := CustomEndpoint{ID: "gw", Name: "测试网关", BaseURL: "https://example.com/v1", Enabled: true, Magpie: true, HasAPIKey: true}
	fake.customEndpoints = []CustomEndpoint{gw}
	fake.SetPiMagpieEndpoints([]PiMagpieEndpoint{{ID: "gw"}})

	started := make(chan struct{})
	release := make(chan struct{})
	var startOnce, releaseOnce sync.Once
	releaseRefresh := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseRefresh)

	var calls atomic.Int32
	client := &magpieRefreshTestClient{
		FakeClient: fake,
		refreshFn: func(ctx context.Context) ([]PiMagpieEndpoint, error) {
			calls.Add(1)
			startOnce.Do(func() { close(started) })
			<-release
			return []PiMagpieEndpoint{{ID: "gw", Models: []PiMagpieModel{{ID: "m1"}, {ID: "m2"}}}}, nil
		},
	}
	chat := newChatState(&catalogRefreshWatchClient{Client: client})
	t.Cleanup(chat.close)
	st := NewSettingsState(settingsTestDir(t), nil, chat)
	st.mu.Lock()
	st.endpoints.loaded = true
	st.endpoints.endpoints = []CustomEndpoint{gw}
	st.piMagpie.loaded = true
	st.piMagpie.endpoints = []PiMagpieEndpoint{{ID: "gw"}}
	st.mu.Unlock()
	openMagpieGatewaySheet(st, "gw")

	tt := ui.NewTester(func() {
		st.bindUI(ui.Current())
		renderActiveSettingsTreeSheet(st)
	}, 1200, 4000)
	waitFor(t, tt, func() bool {
		st.mu.Lock()
		quotaReady := st.endpoints.quotaProviderLoadedFor == "gw" && !st.endpoints.quotaProviderLoading
		st.mu.Unlock()
		return quotaReady && hasText(tt, "刷新") && hasText(tt, "删除")
	})

	if err := tt.Click("刷新"); err != nil {
		t.Fatalf("点击刷新失败: %v", err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("RefreshPiMagpieEndpoints 未发起")
	}

	waitFor(t, tt, func() bool {
		refreshBtn, ok := tt.AccessByRole(ui.RoleButton, "正在刷新…")
		delBtn, delOK := tt.AccessByRole(ui.RoleButton, "删除")
		return ok && refreshBtn.Disabled && delOK && delBtn.Disabled && hasText(tt, "正在刷新…")
	})
	_ = tt.Click("正在刷新…")
	if got := calls.Load(); got != 1 {
		t.Fatalf("刷新中重复点击不应再次发起请求，calls=%d", got)
	}

	releaseRefresh()
	waitFor(t, tt, func() bool { return hasText(tt, "已刷新") })
	if got := calls.Load(); got != 1 {
		t.Fatalf("RefreshPiMagpieEndpoints 调用次数 = %d，想要 1", got)
	}

	tt.Advance(1600 * time.Millisecond)
	tt.Frame()
	if hasText(tt, "已刷新") {
		t.Fatalf("1.5 秒后应退出已刷新态: %v", tt.Texts())
	}
	refreshBtn, ok := tt.AccessByRole(ui.RoleButton, "刷新")
	if !ok || refreshBtn.Disabled {
		t.Fatalf("恢复后刷新按钮应可点击: %+v, ok=%v", refreshBtn, ok)
	}
	assertReactiveClean(t, tt, reactiveProviderFiles...)
}

func TestSettingsMagpieGateway_RefreshErrors(t *testing.T) {
	for _, tc := range []struct {
		name    string
		ret     []PiMagpieEndpoint
		err     error
		wantErr string
	}{
		{
			name:    "rpc_error",
			err:     errors.New("网关连接超时"),
			wantErr: "网关连接超时",
		},
		{
			name:    "endpoint_error",
			ret:     []PiMagpieEndpoint{{ID: "gw", Err: "connection refused"}},
			wantErr: "连接失败：connection refused",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useTestMagpieCatalogRefreshDelays(t)
			fake := NewFakeClient()
			gw := CustomEndpoint{ID: "gw", Name: "测试网关", BaseURL: "https://example.com/v1", Enabled: true, Magpie: true, HasAPIKey: true}
			fake.customEndpoints = []CustomEndpoint{gw}
			client := &magpieRefreshTestClient{
				FakeClient: fake,
				refreshFn: func(context.Context) ([]PiMagpieEndpoint, error) {
					return tc.ret, tc.err
				},
			}
			chat := newChatState(&catalogRefreshWatchClient{Client: client})
			t.Cleanup(chat.close)
			st := NewSettingsState(settingsTestDir(t), nil, chat)
			st.mu.Lock()
			st.endpoints.loaded = true
			st.endpoints.endpoints = []CustomEndpoint{gw}
			st.piMagpie.loaded = true
			st.piMagpie.endpoints = []PiMagpieEndpoint{{ID: "gw"}}
			st.mu.Unlock()
			openMagpieGatewaySheet(st, "gw")

			tt := ui.NewTester(func() {
				st.bindUI(ui.Current())
				renderActiveSettingsTreeSheet(st)
			}, 1200, 4000)
			waitFor(t, tt, func() bool {
				st.mu.Lock()
				quotaReady := st.endpoints.quotaProviderLoadedFor == "gw" && !st.endpoints.quotaProviderLoading
				st.mu.Unlock()
				return quotaReady && hasText(tt, "刷新")
			})

			if err := tt.Click("刷新"); err != nil {
				t.Fatalf("点击刷新失败: %v", err)
			}
			waitFor(t, tt, func() bool {
				st.mu.Lock()
				refreshing := st.piMagpie.refreshing
				st.mu.Unlock()
				return !refreshing && hasText(tt, tc.wantErr)
			})
			if hasText(tt, "已刷新") {
				t.Fatalf("刷新失败时不应显示已刷新: %v", tt.Texts())
			}
			if !hasText(tt, "刷新") {
				t.Fatalf("刷新失败后按钮应恢复为刷新: %v", tt.Texts())
			}
		})
	}
}

func TestSettingsMagpieGateway_QuotaProvidersRefreshFeedback(t *testing.T) {
	fake := NewFakeClient()
	gw := CustomEndpoint{ID: "gw", Name: "测试网关", BaseURL: "https://example.com/v1", Enabled: true, Magpie: true, HasAPIKey: true}
	fake.customEndpoints = []CustomEndpoint{gw}
	fake.magpieQuotaProviders = []string{"claude", "codex"}

	started := make(chan struct{})
	release := make(chan struct{})
	var startOnce, releaseOnce sync.Once
	releaseQuota := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseQuota)

	var calls atomic.Int32
	client := &magpieRefreshTestClient{
		FakeClient: fake,
		quotaProviderFn: func(context.Context, string) ([]string, error) {
			if calls.Add(1) == 1 {
				return []string{"claude"}, nil
			}
			startOnce.Do(func() { close(started) })
			<-release
			return []string{"claude", "codex"}, nil
		},
	}
	chat := newChatState(client)
	t.Cleanup(chat.close)
	st := NewSettingsState(settingsTestDir(t), nil, chat)
	st.mu.Lock()
	st.endpoints.loaded = true
	st.endpoints.endpoints = []CustomEndpoint{gw}
	st.piMagpie.loaded = true
	st.piMagpie.endpoints = []PiMagpieEndpoint{{ID: "gw"}}
	st.mu.Unlock()
	openMagpieGatewaySheet(st, "gw")

	tt := ui.NewTester(func() {
		st.bindUI(ui.Current())
		renderActiveSettingsTreeSheet(st)
	}, 1200, 4000)
	waitFor(t, tt, func() bool {
		st.mu.Lock()
		ready := st.endpoints.quotaProviderLoadedFor == "gw" && !st.endpoints.quotaProviderLoading
		st.mu.Unlock()
		return ready && hasText(tt, "刷新供应商")
	})
	if hasText(tt, "已刷新") {
		t.Fatalf("初始自动加载不应显示已刷新: %v", tt.Texts())
	}

	if err := tt.Click("刷新供应商"); err != nil {
		t.Fatalf("点击刷新供应商失败: %v", err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("MagpieQuotaProviders 手动刷新未发起")
	}

	waitFor(t, tt, func() bool {
		btn, ok := tt.AccessByRole(ui.RoleButton, "正在刷新…")
		return ok && btn.Disabled && hasText(tt, "正在刷新…")
	})

	releaseQuota()
	waitFor(t, tt, func() bool { return hasText(tt, "已刷新") && hasText(tt, trayQuotaProviderLabel("codex")) })

	tt.Advance(1600 * time.Millisecond)
	tt.Frame()
	if hasText(tt, "已刷新") {
		t.Fatalf("1.5 秒后应退出已刷新态: %v", tt.Texts())
	}
	btn, ok := tt.AccessByRole(ui.RoleButton, "刷新供应商")
	if !ok || btn.Disabled {
		t.Fatalf("恢复后刷新供应商按钮应可点击: %+v, ok=%v", btn, ok)
	}
	assertReactiveClean(t, tt, reactiveProviderFiles...)
}
