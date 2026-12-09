package mcodeui

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestPopoverCardDismissedAfterOutsideClick(t *testing.T) {
	open, dismissed := ui.NewSignal(true), 0
	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			anchor := ui.Box().Style(s.Position(s.Absolute), s.Left(20), s.Top(20), s.Width(80), s.Height(24))
			PopoverCard(anchor, PopoverProps{Open: open, Width: 120, OnDismiss: func() { dismissed++ }}, func() {
				ui.Text("浮层内容")
			})
		})
	}, 400, 300)
	tt.Frame()
	tt.Frame()
	tt.ClickAt(ui.Point{X: 350, Y: 250})
	tt.Frame()
	if open.Peek() || dismissed != 1 {
		t.Fatalf("点击外部后 open=%v，回调次数=%d", open.Peek(), dismissed)
	}
}
