package mcodeui

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestKanbanGoalTaskReturnAndDirectOpen(t *testing.T) {
	fake := NewFakeClient()
	task := KanbanTask{ID: "goal-task", ProjectID: "p1", GoalID: "g", Title: "目标任务", Status: "todo", Column: "todo"}
	fake.SetKanbanBoard(KanbanBoard{Goals: []KanbanGoal{{ID: "g", ProjectID: "p1", Title: "目标名称", Status: "plan_review"}}, Tasks: []KanbanTask{task}})
	tt, s := newWorkspaceTester(t, fake, "tasks")
	waitFor(t, tt, func() bool { return hasText(tt, task.Title) })
	ks := getKanbanState(s)
	kanbanMu.Lock()
	ks.goalID, ks.goalDetailOpen, ks.planReviewGoalID = "g", true, "g"
	kanbanMu.Unlock()
	s.invalidateKanban()
	waitFor(t, tt, func() bool { _, ok := tt.Find("任务卡片 目标任务"); return ok })
	if err := tt.Click("任务卡片 目标任务"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return hasText(tt, "← 目标名称") })
	s.closeTaskDetail()
	waitFor(t, tt, func() bool { _, ok := tt.Find("确认并开始"); return ok })
	s.openTaskDetail(task)
	waitFor(t, tt, func() bool { _, ok := tt.Find("kanban-task-detail-close"); return ok })
	if hasText(tt, "← 目标名称") {
		t.Fatal("直接打开任务不应返回目标")
	}
}

func TestKanbanGoalScrollRestoredAfterTask(t *testing.T) {
	s := newChatState(NewFakeClient())
	t.Cleanup(s.close)
	ks := getKanbanState(s)
	ks.goalID, ks.goalDetailOpen = "g", true
	ks.board.Goals = []KanbanGoal{{ID: "g", Title: "目标", Status: "paused"}}
	for i := 0; i < 30; i++ {
		ks.board.Tasks = append(ks.board.Tasks, KanbanTask{ID: fmt.Sprint(i), GoalID: "g", Title: fmt.Sprintf("任务 %d", i), Column: "todo"})
	}
	tt := ui.NewTester(func() {
		s.bindUIContext(ui.Current())
		ui.Show(func() bool {
			kanbanStateSignal(s).Get()
			kanbanMu.Lock()
			id := ks.detailTaskID
			kanbanMu.Unlock()
			return id != ""
		}, func() {
			renderTaskDetailContent(s, ks)
		}, func() {
			renderGoalDetailContent(s, ks)
		})
	}, 500, 500)
	tt.Frame()
	tt.Scroll(ui.Point{X: 250, Y: 250}, 0, 600)
	tt.Advance(time.Second)
	before := ks.goalDetailScroll.Y()
	if before <= 0 {
		t.Fatal("目标详情未滚动")
	}
	s.openTaskDetailFromGoal(ks.board.Tasks[0], true)
	tt.Frame()
	s.closeTaskDetail()
	tt.Frame()
	if ks.goalDetailScroll.Y() != before {
		t.Fatalf("返回后滚动位置从 %v 变为 %v", before, ks.goalDetailScroll.Y())
	}
}
