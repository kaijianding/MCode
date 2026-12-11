package mcodeui

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func renderSkeletonRows(key string, rows int, rowHeight, gap float32) {
	widths := [...]float32{78, 56, 70}
	ui.Column().Key(key).Style(style.Width(style.Fill), style.Gap(gap)).Children(func() {
		for i := 0; i < rows; i++ {
			line := ui.Box().Key(key+"-"+strconv.Itoa(i)).
				Style(style.Width(style.Percent(widths[i%len(widths)])), style.Height(rowHeight), style.Radius(timelineSkeletonRadius))
			drawSkeletonLine(line)
		}
	})
}

func drawSkeletonLine(line ui.Element) {
	color := style.Palette.Text.Alpha(0.08 * timelineSkeletonFillAlpha)
	var reduced bool
	ui.Effect(func() {
		reduced = reduceMotion()
		line.Repaint()
	})
	line.Draw(func(p *ui.Painter, r ui.Rect) {
		alpha := float32(1)
		if !reduced {
			phase := float32(p.Now().UnixNano()%int64(2*motionSweep)) / float32(motionSweep)
			if phase > 1 {
				phase = 2 - phase
			}
			alpha = 0.55 + 0.45*motionEaseStandard(phase)
			if !p.ReduceMotion() {
				p.AnimationFrameRate(30)
			}
		}
		p.Fill(r, color.Alpha(alpha), timelineSkeletonRadius)
	})
}

// 骨架行：用户消息右对齐、助手消息左对齐、工具行居中偏左。
const (
	timelineSkeletonUserWidth      float32 = 40
	timelineSkeletonAssistantWidth float32 = 78
	timelineSkeletonToolWidth      float32 = 56
	timelineSkeletonLineHeight     float32 = 14
	timelineSkeletonToolHeight     float32 = 12
	timelineSkeletonRadius         float32 = RadiusSM
	timelineSkeletonFillAlpha      float32 = 0.35
)

// renderTimelineSkeleton 画 3 条呼吸中的骨架行，宽度分别为父容器的 40% / 78% / 56%。
// 减少动效时不呼吸，停在 35% 的静态填充上。
func renderTimelineSkeleton() {
	rows := []struct {
		key    string
		width  float32
		height float32
		align  style.Alignment
	}{
		{key: "user", width: timelineSkeletonUserWidth, height: timelineSkeletonLineHeight, align: style.End},
		{key: "assistant", width: timelineSkeletonAssistantWidth, height: timelineSkeletonLineHeight, align: style.Start},
		{key: "tool", width: timelineSkeletonToolWidth, height: timelineSkeletonToolHeight, align: style.Start},
	}

	ui.Column().Key("timeline-skeleton").
		Style(style.Gap(blockGap)).
		Children(func() {
			for _, row := range rows {
				line := ui.Box().Key("timeline-skeleton-"+row.key).
					Style(style.Width(style.Percent(row.width)), style.Height(row.height), style.Radius(timelineSkeletonRadius), style.AlignSelf(row.align))
				drawSkeletonLine(line)
			}
		})
}

// skeletonShowDelay 是加载持续多久之后才淡入骨架：已缓存或很快加载完的会话不闪骨架。
const skeletonShowDelay = 150 * time.Millisecond

// renderTimelineSkeletonLayer 在聊天区顶部铺骨架层；加载超过 skeletonShowDelay 才淡入，数据落地后用 motionFast 立即淡出。
// 骨架是绝对定位的 PassThrough 层，不参与布局、不改变已有滚动位置。
func renderTimelineSkeletonLayer(s *chatState, threadID string, hasMessages bool) {
	isVisible := func() bool {
		if s != nil {
			_ = s.timelineSignal().Get()
		}
		if s == nil {
			return false
		}
		s.mu.Lock()
		tid := s.selectedThreadID
		if tid == "" {
			tid = threadID
		}
		curHasMsgs := hasMessages
		if s.selectedThreadID != "" {
			curHasMsgs = len(s.messages) > 0
		}
		loading := tid != "" && s.timelineLoadingThread == tid && s.timelineLoadErrors[tid] == ""
		hasError := s.timelineLoadErrors[tid] != ""
		s.mu.Unlock()
		return !hasError && !curHasMsgs && loading
	}

	alphaAnim := ui.NewAnimated(0, ui.Animation{Duration: motionFast, Ease: motionEaseStandard})
	ui.Watch(isVisible, func(show, _ bool) {
		switch {
		case show:
			// 减少动效时 Animate 会无视 Delay 直接落值；NonMotion + 1ms 保留延迟，到点近似直接跳变。
			in := ui.Animation{Duration: motionFast, Ease: motionEaseStandard, Delay: skeletonShowDelay, NonMotion: true}
			if reduceMotionPeek() {
				in.Duration = time.Millisecond
			}
			alphaAnim.Animate(1, in)
		case reduceMotionPeek():
			alphaAnim.Jump(0)
		default:
			alphaAnim.Set(0)
		}
	})

	ui.Show(func() bool { return alphaAnim.Get() > 0.01 }, func() {
		ui.Column().Key("timeline-skeleton-layer").
			Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Padding(Space5, Space7), style.Opacity(func() float32 { return float32(alphaAnim.Get()) })).
			PassThrough(true).
			IgnoreInput(true).
			Children(func() {
				renderTimelineSkeleton()
			})
	})
}
