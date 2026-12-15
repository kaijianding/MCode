package mcodeui

import (
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func solidPreviewTestImage(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func colorCloseRGBA(a, b color.RGBA, tol int) bool {
	diff := func(x, y uint8) int {
		d := int(x) - int(y)
		if d < 0 {
			return -d
		}
		return d
	}
	return diff(a.R, b.R) <= tol && diff(a.G, b.G) <= tol && diff(a.B, b.B) <= tol
}

func TestPreviewTestWebViewViewportsAndOcclusion(t *testing.T) {
	setAppReduceMotion(t, true)
	s := &chatState{}
	defer inspectorDisposeAllSessions(s)

	pageColor := color.RGBA{R: 255, G: 64, B: 128, A: 255}
	testWeb := &ui.TestWebView{Page: solidPreviewTestImage(32, 32, pageColor)}
	tab := getPreviewState(s)
	previewMu.Lock()
	browserPromoteTabLocked(tab)
	tab.url = "https://example.test/render"
	tab.addr = tab.url
	tab.testWeb = testWeb
	previewMu.Unlock()
	inspectorSelect(s, sidePanePreviewID, false)

	tt := ui.NewTesterWith(func() {
		s.bindUIContext(ui.Current())
		renderPreviewPanel(s)
	}, 800, 600, ui.TesterOptions{ReduceMotion: true})
	tt.Frame()

	// 1. Desktop 视口：整行铺满面板，边缘与中心均显示页面像素。
	img := tt.Image()
	centerPt := ui.Point{X: 400, Y: 360}
	sidePt := ui.Point{X: 40, Y: 360}
	if !colorCloseRGBA(img.RGBAAt(int(centerPt.X), int(centerPt.Y)), pageColor, 4) {
		t.Fatalf("Desktop 中心像素=%v，期望接近 %v", img.RGBAAt(int(centerPt.X), int(centerPt.Y)), pageColor)
	}
	if !colorCloseRGBA(img.RGBAAt(int(sidePt.X), int(sidePt.Y)), pageColor, 4) {
		t.Fatalf("Desktop 侧边像素=%v，期望接近 %v", img.RGBAAt(int(sidePt.X), int(sidePt.Y)), pageColor)
	}
	if got := tt.WebViewAt(centerPt); got != testWeb {
		t.Fatalf("Desktop 中心 WebViewAt=%v，期望 testWeb", got)
	}

	// 2. Mobile 视口：通过视口菜单切换至手机宽度，仅居中显示且侧边不再命中 WebView。
	if err := tt.Click("视口尺寸"); err != nil {
		t.Fatalf("打开视口菜单失败: %v", err)
	}
	tt.Advance(DurSheet + 50*time.Millisecond)
	if err := tt.Click("手机"); err != nil {
		t.Fatalf("切换手机视口失败: %v", err)
	}
	tt.Advance(DurSheet + 50*time.Millisecond)

	mobileImg := tt.Image()
	if !colorCloseRGBA(mobileImg.RGBAAt(int(centerPt.X), int(centerPt.Y)), pageColor, 4) {
		t.Fatalf("Mobile 中心像素=%v，期望接近 %v", mobileImg.RGBAAt(int(centerPt.X), int(centerPt.Y)), pageColor)
	}
	if colorCloseRGBA(mobileImg.RGBAAt(int(sidePt.X), int(sidePt.Y)), pageColor, 4) {
		t.Fatalf("Mobile 左侧留白不应显示页面像素: %v", mobileImg.RGBAAt(int(sidePt.X), int(sidePt.Y)))
	}
	if got := tt.WebViewAt(sidePt); got != nil {
		t.Fatalf("Mobile 左侧留白 WebViewAt=%v，期望 nil", got)
	}

	// 3. 浮层弹窗遮挡：打开“更多”菜单覆盖顶部区域，遮挡区域 WebViewAt 返回 nil 且像素被覆盖。
	if err := tt.Click("更多"); err != nil {
		t.Fatalf("打开更多菜单失败: %v", err)
	}
	tt.Advance(DurSheet + 50*time.Millisecond)

	menuRect, ok := tt.Find("新建标签")
	if !ok {
		t.Fatal("未找到更多菜单项 新建标签")
	}
	menuCenter := menuRect.Center()
	if menuCenter.Y <= previewToolbarHeight {
		t.Fatalf("菜单未打开在 WebView 区域上方: %+v", menuRect)
	}
	if got := tt.WebViewAt(menuCenter); got != nil {
		t.Fatalf("弹窗遮挡处 WebViewAt=%v，期望 nil", got)
	}
	occludedImg := tt.Image()
	if colorCloseRGBA(occludedImg.RGBAAt(int(menuCenter.X), int(menuCenter.Y)), pageColor, 4) {
		t.Fatalf("弹窗遮挡处像素仍透出 WebView 底色: %v", occludedImg.RGBAAt(int(menuCenter.X), int(menuCenter.Y)))
	}
	if got := tt.WebViewAt(ui.Point{X: 400, Y: 520}); got != testWeb {
		t.Fatalf("未遮挡区域应仍命中 testWeb，实际=%v", got)
	}
	assertReactiveClean(t, tt, "preview.go", "preview_tabs.go")
}

func TestPreviewTestWebViewRoundedClipping(t *testing.T) {
	pageColor := color.RGBA{R: 32, G: 210, B: 140, A: 255}
	bgColor := color.RGBA{R: 15, G: 20, B: 30, A: 255}
	testWeb := &ui.TestWebView{Page: solidPreviewTestImage(32, 32, pageColor)}

	tt := ui.NewTester(func() {
		ui.Box().
			Style(style.Width(200), style.Height(160), style.Background(style.RGBA(bgColor.R, bgColor.G, bgColor.B, 1))).
			Children(func() {
				ui.WebView(testWeb).Style(style.Width(200), style.Height(160), style.Radius(28))
			})
	}, 200, 160)
	tt.Frame()

	img := tt.Image()
	if got := img.RGBAAt(100, 80); !colorCloseRGBA(got, pageColor, 4) {
		t.Fatalf("圆角 WebView 中心像素=%v，期望 %v", got, pageColor)
	}
	for _, corner := range []image.Point{{1, 1}, {198, 1}, {1, 158}, {198, 158}} {
		got := img.RGBAAt(corner.X, corner.Y)
		if !colorCloseRGBA(got, bgColor, 4) {
			t.Fatalf("圆角外侧 (%d,%d) 像素=%v 未被裁剪为背景色 %v", corner.X, corner.Y, got, bgColor)
		}
	}
}
