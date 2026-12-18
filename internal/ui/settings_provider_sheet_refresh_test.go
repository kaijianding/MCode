package mcodeui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mcode/internal/testenv"
)

func newProviderSheetRefreshTester(t *testing.T, fake *FakeClient) (*SettingsState, *ui.Tester) {
	t.Helper()
	testenv.TempHome(t)
	resetProviderSheetLayoutForTest()
	t.Cleanup(resetProviderSheetLayoutForTest)
	st := NewSettingsState(settingsTestDir(t), nil, newChatState(fake))
	setChatSettings(st.chat, st)
	st.chat.providers = fake.providers
	st.open = true
	st.currentPage = "models"
	openProviderSheet(st, "cli", "maki")
	t.Cleanup(func() { closeSettingsSheet(st) })
	tt := ui.NewTester(func() { renderSettingsWindowContent(st, st.chat) }, 1200, 700)
	waitFor(t, tt, func() bool { return hasText(tt, "命令行") })
	tt.Advance(DurSheet)
	// 取两次帧后的基线：面板贴合高度会再触发一帧布局。
	tt.Frame()
	tt.Frame()
	return st, tt
}

func makiModels(n int) []ModelInfo {
	models := make([]ModelInfo, 0, n)
	for i := 1; i <= n; i++ {
		models = append(models, ModelInfo{ID: fmt.Sprintf("m%d", i), Name: fmt.Sprintf("模型%d", i)})
	}
	return models
}

// maki 这类没有静态目录的 CLI 供应商，每打开面板都会拉一次模型目录：目录刷新会发布供应商信号
// 并递增目录版本。面板只认结构，不得因此重建，否则滚动区被拆掉、用户滚到的位置被拉回顶部。
func TestProviderSheetCatalogRowsSurviveCatalogRefresh(t *testing.T) {
	models := makiModels(30)
	fake := NewFakeClient()
	fake.SetProviders([]ProviderInfo{{ID: "maki", Name: "maki", Available: true, Models: models}})
	st, tt := newProviderSheetRefreshTester(t, fake)
	headerRemakes := len(tt.Remakes())
	top, ok := tt.Find("模型1")
	if !ok {
		t.Fatal("未找到目录首行")
	}
	// Tester 没有读滚动偏移的接口，用模型1 的位置上移量表示滚动位置。
	tt.Scroll(ui.Point{X: top.X + top.W/2, Y: top.Y + top.H/2}, 0, 120)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	scrolled, ok := tt.Find("模型1")
	if !ok || scrolled.Y >= top.Y {
		t.Fatalf("滚动没有生效：%v -> %v", top, scrolled)
	}
	headerRemakes = len(tt.Remakes())
	for seq := uint64(1); seq <= 2; seq++ {
		// 内容相同的新切片：版本号怎么变，面板都不该重建。
		st.chat.applyProviderCatalog(seq, []ProviderInfo{{ID: "maki", Name: "maki", Available: true, Models: append([]ModelInfo(nil), models...)}}, st)
		tt.Frame()
		tt.Frame()
		for _, r := range tt.Remakes()[headerRemakes:] {
			if (strings.Contains(r.At, "settings_sheet_providers.go") || strings.Contains(r.At, "settings_sheet_providers_models.go")) && r.Cause == ui.RemakeKey {
				t.Fatalf("seq=%d 时被整段重建：%+v", seq, r)
			}
		}
		settled, ok := tt.Find("模型1")
		if !ok {
			t.Fatalf("seq=%d 时目录首行消失", seq)
		}
		if settled != scrolled {
			t.Fatalf("seq=%d 时滚动位置变了：%v -> %v", seq, scrolled, settled)
		}
	}
}

// 目录从占位行（ID "default"）变成真实模型：模型节原本就在，行内容由模型行自己刷新。
func TestProviderSheetPlaceholderCatalogBecomesRealModels(t *testing.T) {
	fake := NewFakeClient()
	placeholder := []ProviderInfo{{ID: "maki", Name: "maki", Available: true, Models: []ModelInfo{{ID: "default", Name: "default"}}}}
	fake.SetProviders(placeholder)
	st, tt := newProviderSheetRefreshTester(t, fake)
	if hasText(tt, "模型1") {
		t.Fatal("占位阶段不该出现真实模型")
	}
	real := []ProviderInfo{{ID: "maki", Name: "maki", Available: true, Models: makiModels(3)}}
	fake.SetProviders(real)
	st.chat.applyProviderCatalog(1, real, st)
	waitFor(t, tt, func() bool { return hasText(tt, "模型1") })
}
