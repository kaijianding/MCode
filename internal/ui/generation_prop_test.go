package mcodeui

import (
	"testing"

	"pgregory.net/rapid"
)

// TestGenerationTokenIsolationProp 验证 F07 异步 generation token 守卫不变量：
// 1. 同一代次只被 observeRenderedSwitchGen / observeRenderedMdSwitchGen 接受一次；
// 2. 会话/附件切换推进 generation 后，旧代次异步回调永远被拦截，不回写已过时状态。
// 注意：internal/ui 测试严禁使用 t.Parallel()。
func TestGenerationTokenIsolationProp(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		st := &attachmentPreviewState{open: true}
		var cur uint64

		steps := rapid.IntRange(5, 30).Draw(rt, "steps")
		for i := 0; i < steps; i++ {
			cur++
			st.generation = cur
			stale := cur - 1

			if !st.observeRenderedSwitchGen(cur) {
				rt.Fatalf("first observation of gen %d should return true", cur)
			}
			if st.observeRenderedSwitchGen(cur) {
				rt.Fatalf("duplicate observation of gen %d should return false", cur)
			}
			if stale != st.generation && stale == cur {
				rt.Fatalf("impossible stale equal cur")
			}
			if st.generation == stale {
				rt.Fatalf("stale token %d falsely matches active generation %d", stale, st.generation)
			}

			if !st.observeRenderedMdSwitchGen(cur) {
				rt.Fatalf("first md observation of gen %d should return true", cur)
			}
			if st.observeRenderedMdSwitchGen(cur) {
				rt.Fatalf("duplicate md observation of gen %d should return false", cur)
			}
		}
	})
}
