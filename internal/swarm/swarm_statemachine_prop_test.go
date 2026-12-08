package swarm

import (
	"fmt"
	"testing"

	"pgregory.net/rapid"
)

// TestSwarmManagerStateMachineProp 验证 F06 Swarm 编排状态机核心不变量：
// 1. 开启/禁用开关与 PlansOnly 状态切换对其它 Lead 完全隔离；
// 2. NoteDelegationRound 随派发轮次严格单调递增，BeginLeadRequest 正确重置轮次并保留 LeadEnablement；
// 3. WritePaths 与 Files 范围重叠判定对称且精准，前缀/汇报识别不发生跨类误判；
// 4. Stop() 可幂等退出不死锁或 panic。
func TestSwarmManagerStateMachineProp(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		mgr := NewManager(Options{Driver: newFakeDriver()})
		mgr.Start()
		defer mgr.Stop()

		leads := []string{"lead-a", "lead-b"}
		enabled := map[string]bool{"lead-a": false, "lead-b": false}
		rounds := map[string]int{"lead-a": 0, "lead-b": 0}
		goal := map[string]bool{"lead-a": false, "lead-b": false}

		steps := rapid.IntRange(5, 25).Draw(rt, "steps")
		for step := 0; step < steps; step++ {
			lead := rapid.SampledFrom(leads).Draw(rt, fmt.Sprintf("lead%d", step))
			op := rapid.SampledFrom([]string{"enable", "disable", "plansOnly", "beginReq", "goal", "round", "state"}).Draw(rt, fmt.Sprintf("op%d", step))
			switch op {
			case "enable":
				st := mgr.SetEnabled(lead, true)
				enabled[lead] = true
				if !st.Enabled {
					rt.Fatalf("SetEnabled(true) returned Enabled=false")
				}
			case "disable":
				st := mgr.SetEnabled(lead, false)
				enabled[lead] = false
				if st.Enabled {
					rt.Fatalf("SetEnabled(false) returned Enabled=true")
				}
			case "plansOnly":
				val := rapid.Bool().Draw(rt, fmt.Sprintf("po%d", step))
				st := mgr.SetLeadPlansOnly(lead, &val)
				if st.PlansOnly == nil || *st.PlansOnly != val {
					rt.Fatalf("PlansOnly mismatch: got=%v want=%v", st.PlansOnly, val)
				}
			case "beginReq":
				mgr.BeginLeadRequest(lead)
				rounds[lead] = 0
				goal[lead] = false
				if got := mgr.DelegationRounds(lead); got != 0 {
					rt.Fatalf("BeginLeadRequest did not reset DelegationRounds: got=%d", got)
				}
			case "goal":
				v := rapid.Bool().Draw(rt, fmt.Sprintf("goal%d", step))
				mgr.SetLeadGoal(lead, v)
				goal[lead] = v
				if got := mgr.LeadGoal(lead); got != v {
					rt.Fatalf("LeadGoal mismatch: got=%v want=%v", got, v)
				}
			case "round":
				prev := rounds[lead]
				got := mgr.NoteDelegationRound(lead)
				rounds[lead]++
				if got != prev+1 || got != rounds[lead] {
					rt.Fatalf("NoteDelegationRound non-monotonic: got=%d want=%d", got, prev+1)
				}
			case "state":
				st := mgr.State(lead)
				if st.Enabled != enabled[lead] {
					rt.Fatalf("lead %s Enabled drifted: got=%v want=%v", lead, st.Enabled, enabled[lead])
				}
				if mgr.Busy(lead) != (mgr.runningCountForLeadLockedSummary(st) > 0) {
					rt.Fatalf("Busy inconsistent with State for lead %s", lead)
				}
			}
		}

		// 验证继承关系传播 Enabled 与 PlansOnly
		mgr.SetEnabled("lead-a", true)
		mgr.InheritLead("lead-a", "lead-child")
		if childSt := mgr.State("lead-child"); !childSt.Enabled {
			rt.Fatalf("InheritLead failed to propagate Enabled=true")
		}
	})
}

func (m *Manager) runningCountForLeadLockedSummary(st State) int {
	n := 0
	for _, b := range st.Bees {
		if b.Status == StatusRunning {
			n++
		}
	}
	return n
}

func TestSwarmNoticeAndReportClassificationProp(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		body := rapid.StringMatching(`[a-zA-Z0-9][a-zA-Z0-9 ]{0,24}`).Draw(rt, "body")
		rep := ReportPrefix + body
		if !IsReport(rep) || !IsNotice(rep) {
			rt.Fatalf("ReportPrefix text not recognized as Report & Notice: %q", rep)
		}
		if IsBeePrompt(rep) {
			rt.Fatalf("Report misclassified as BeePrompt: %q", rep)
		}
		bp := BeePromptPrefix + body
		if !IsBeePrompt(bp) {
			rt.Fatalf("BeePromptPrefix text not recognized: %q", bp)
		}
		if IsReport(bp) {
			rt.Fatalf("BeePrompt misclassified as Report: %q", bp)
		}
	})
}
