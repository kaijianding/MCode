package mcodeui

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// newSkeletonDelayTester 起一个正在加载 id 的骨架层，并返回与之对照的空白画面。
func newSkeletonDelayTester(t *testing.T, reduced bool) (tt *ui.Tester, blank func() []byte, s *chatState) {
	t.Helper()
	setAppReduceMotion(t, reduced)
	s = newChatState(NewFakeClient())
	s.timelineLoadingThread = "skeleton-delay"
	options := ui.TesterOptions{Now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), ReduceMotion: reduced}
	tt = ui.NewTesterWith(func() {
		ui.Column().Key("host").Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			renderTimelineSkeletonLayer(s, "skeleton-delay", false)
		})
	}, 300, 200, options)
	empty := ui.NewTesterWith(func() {
		ui.Column().Key("host").Style(style.Width(style.Fill), style.Height(style.Fill))
	}, 300, 200, options)
	empty.Frame()
	return tt, func() []byte { return empty.Image().Pix }, s
}

func TestTimelineSkeletonDelay(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		name := map[bool]string{false: "animated", true: "reduced"}[reduced]
		t.Run(name+"/fast load never shows", func(t *testing.T) {
			tt, blank, s := newSkeletonDelayTester(t, reduced)
			tt.Frame()
			if !bytes.Equal(tt.Image().Pix, blank()) {
				t.Fatal("初次挂载加载中就画出了骨架，应等待延迟")
			}
			tt.Advance(skeletonShowDelay - 50*time.Millisecond)
			if !bytes.Equal(tt.Image().Pix, blank()) {
				t.Fatal("延迟未到就画出了骨架")
			}
			s.timelineLoadingThread = ""
			s.publishTimeline()
			tt.Advance(skeletonShowDelay + time.Second)
			if !bytes.Equal(tt.Image().Pix, blank()) {
				t.Fatal("在延迟内加载完成，骨架仍然出现过")
			}
		})
		t.Run(name+"/slow load shows then hides", func(t *testing.T) {
			tt, blank, s := newSkeletonDelayTester(t, reduced)
			tt.Frame()
			tt.Advance(skeletonShowDelay + 2*motionFast)
			if bytes.Equal(tt.Image().Pix, blank()) {
				t.Fatal("加载超过延迟后骨架未显示")
			}
			s.timelineLoadingThread = ""
			s.publishTimeline()
			tt.Advance(2 * motionFast)
			if !bytes.Equal(tt.Image().Pix, blank()) {
				t.Fatal("加载完成后骨架未立即淡出")
			}
		})
	}
}
