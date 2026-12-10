package mcodeui

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func countAccentPixels(img *image.RGBA, c style.Color) int {
	n := 0
	for i := 0; i+3 < len(img.Pix); i += 4 {
		if img.Pix[i] == c.R && img.Pix[i+1] == c.G && img.Pix[i+2] == c.B && img.Pix[i+3] == 255 {
			n++
		}
	}
	return n
}

// TestSidebarStatusAccentInInactiveWindow 验证完成点和未读点在窗口失焦时仍是强调色，不随主题 Accent 变成 InactiveAccent 灰。
func TestSidebarStatusAccentInInactiveWindow(t *testing.T) {
	setAppReduceMotion(t, true)
	accent := ThemeAccent()
	if got := turnDoneColor(turnDoneKindDone); got != accent {
		t.Fatalf("完成标题色 = %v，期望强调色 %v", got, accent)
	}
	marks := map[string]func(){
		"完成点": func() { renderProviderIconDone("done", "", 14, turnDoneKindDone) },
		"未读点": func() { renderUnreadDot("unread") },
	}
	for name, mark := range marks {
		tester := ui.NewTester(func() {
			ui.Row().Style(style.Padding(Space4)).Children(mark)
		}, 60, 40)
		tester.Advance(time.Second)
		active := countAccentPixels(tester.Image(), accent)
		if active == 0 {
			t.Fatalf("%s：激活窗口里没画出强调色", name)
		}
		tester.SetWindowActive(false)
		tester.Advance(time.Second)
		if got := countAccentPixels(tester.Image(), accent); got != active {
			t.Errorf("%s：窗口失焦后强调色像素 %d，期望仍为 %d", name, got, active)
		}
	}
}
