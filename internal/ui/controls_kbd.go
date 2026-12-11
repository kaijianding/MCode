package mcodeui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Kbd 渲染单个键帽。
func Kbd(key any, text string) ui.Element {
	row := ui.Row().Style(s.Height(uiSizeLen(ControlKbd)), s.MinWidth(ControlKbd), s.Padding(Space1, Space2), s.Radius(RadiusXS), s.BorderWidth(Space1/4), s.BorderColor(s.Palette.Border), s.Background(func() s.Color { return ThemeHover().Alpha(0.5) }), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
		ui.Text(text).Style(s.FontSize(uiFontBind(TypeCaption)), s.Font("monospace"), s.TextColor(s.Palette.TextMuted))
	})
	if key != nil {
		row.Key(key)
	}
	return row
}
