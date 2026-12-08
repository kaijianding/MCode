package swarm

import (
	"sync"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// TestSwarmManagerConcurrencySafetyProp 验证 F07 Swarm 并发调度与状态读写不变量：
// 在 -race 下多 goroutine 并发切换超时阈值、Lead 开关、派发轮次与状态查询，
// 不发生数据竞争、死锁或非法超限值，且 Stop() 总是干净退出。
func TestSwarmManagerConcurrencySafetyProp(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		mgr := NewManager(Options{Driver: newFakeDriver()})
		mgr.Start()
		defer mgr.Stop()

		workers := rapid.IntRange(4, 8).Draw(rt, "workers")
		mins := rapid.IntRange(1, 60).Draw(rt, "mins")
		leads := []string{"lead-1", "lead-2", "lead-3"}

		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				lead := leads[id%len(leads)]
				for step := 0; step < 12; step++ {
					switch (id + step) % 5 {
					case 0:
						mgr.SetEnabled(lead, step%2 == 0)
					case 1:
						mgr.SetBeeTimeout(time.Duration(mins+step) * time.Minute)
						if d := mgr.BeeTimeout(); d <= 0 {
							t.Errorf("non-positive BeeTimeout: %v", d)
						}
					case 2:
						if r := mgr.NoteDelegationRound(lead); r < 0 {
							t.Errorf("negative round %d", r)
						}
					case 3:
						mgr.BeginLeadRequest(lead)
					case 4:
						_ = mgr.State(lead)
						_ = mgr.Busy(lead)
						_ = mgr.QueueLength()
					}
				}
			}(w)
		}
		wg.Wait()

		mgr.SetBeeTimeout(0)
		if got := mgr.BeeTimeout(); got != DefaultBeeTimeout {
			rt.Fatalf("reset timeout got %v, want %v (last mins=%d)", got, DefaultBeeTimeout, mins)
		}
	})
}
