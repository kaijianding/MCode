package kanban

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode"

	"mcode/internal/config"
	"mcode/internal/store"
)

func assertNoHan(t *testing.T, name, s string) {
	t.Helper()
	if strings.TrimSpace(s) == "" {
		t.Fatalf("%s returned empty string", name)
	}
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			t.Fatalf("%s contains Han character %q in:\n%s", name, r, s)
		}
	}
}

func TestPlanPromptRequirementsGranularity(t *testing.T) {
	t.Parallel()
	for _, en := range []bool{false, true} {
		prompt := buildPlanPrompt(store.Goal{Prompt: "goal"}, "", en)
		for _, want := range []string{"Keep the plan minimal", "independently verifiable", "fold that work into the task that needs it", "into one task"} {
			if !strings.Contains(prompt, want) {
				t.Errorf("en=%v planning prompt missing %q", en, want)
			}
		}
		if !strings.HasSuffix(prompt, config.ReplyLanguageReminder(en)) {
			t.Errorf("en=%v planning prompt missing reply language reminder", en)
		}
	}
}

func TestModelFacingTextIsEnglish(t *testing.T) {
	t.Parallel()

	assertNoHan(t, "buildPlanPrompt(en)", buildPlanPrompt(store.Goal{Prompt: "Build feature X"}, "Clarify Y", true))
	assertNoHan(t, "buildReplanPrompt(en)", buildReplanPrompt("Split task 1", true))
	assertNoHan(t, "buildPlanRepairPrompt(en)", buildPlanRepairPrompt(errors.New("invalid JSON"), true))

	goalText := "Goal details"
	failure := "previous error"
	reviewFB := "fix edge case"
	reviewStatus := "revisions_requested"
	depSummary := "dep finished"
	startPrompt := buildStartPrompt(
		store.Task{
			ID:                 "task-1",
			Title:              "Implement feature",
			Notes:              "Detailed notes",
			GoalPrompt:         &goalText,
			AcceptanceCriteria: "- [cmd] `go test ./...`",
			ReviewStatus:       &reviewStatus,
			ReviewFeedback:     &reviewFB,
			LastFailureReason:  &failure,
		},
		[]store.Task{{ID: "dep-1", Title: "Dep task", ReviewSummary: &depSummary}},
		"mcode/kanban-task-1",
		"/tmp/work",
		true,
		true,
		true,
	)
	assertNoHan(t, "buildStartPrompt(en)", startPrompt)
	if !strings.HasSuffix(startPrompt, config.ReplyLanguageReminderEn) {
		t.Fatalf("buildStartPrompt(en) should end with English reply reminder")
	}
	zhStartPrompt := buildStartPrompt(store.Task{ID: "task-2", Title: "Implement feature"}, nil, "b", "", false, false, false)
	if !strings.HasSuffix(zhStartPrompt, config.ReplyLanguageReminderZh) {
		t.Fatalf("buildStartPrompt(zh) should end with Chinese reply reminder")
	}

	assertNoHan(t, "taskReceiptPrompt", taskReceiptPrompt("task-1"))
	assertNoHan(t, "taskResumePrompt", taskResumePrompt("task-1"))
	assertNoHan(t, "decisionResumePrompt", decisionResumePrompt("task-1", "D-0001", "Proceed?", "A · Continue"))
	assertNoHan(t, "decisionIgnorePrompt", decisionIgnorePrompt("task-1", "D-0001", "Force push?"))
	assertNoHan(t, "ExecutorResult.Validate(wait)", (ExecutorResult{Status: ResultWaiting, WaitKind: "machine", WaitCheck: "rm x"}).Validate().Error())
	assertNoHan(t, "ExecutorResult.Validate(no_change)", (ExecutorResult{Status: ResultFailed, NoChange: true}).Validate().Error())
	for _, opt := range finishNeedsDecision("s", "q", true).result.Options {
		assertNoHan(t, "finishNeedsDecision option", opt.Text)
	}

	ctx := context.Background()
	db := store.OpenForTest(t)
	driver := newCoordinatorDriver()
	svc := NewService(Options{
		Store:            db,
		Driver:           driver,
		Projects:         &mockProjects{dir: t.TempDir()},
		RepliesInEnglish: func() bool { return true },
	})
	defer svc.Close()

	planThread := "plan-thread-en"
	if err := db.CreateGoal(ctx, store.Goal{
		ID:           "goal-en",
		ProjectID:    "proj-1",
		Title:        "English Goal",
		Prompt:       "Do work",
		ContentHash:  "hash-en",
		Status:       string(GoalStatusRunning),
		PlanThreadID: &planThread,
	}); err != nil {
		t.Fatal(err)
	}
	projID := "proj-1"
	taskID := "task-en-review"
	if err := db.CreateTask(ctx, store.Task{
		ID:        taskID,
		ProjectID: &projID,
		GoalID:    &[]string{"goal-en"}[0],
		Title:     "Task English",
		Notes:     "Notes",
		Status:    string(TaskStatusReview),
	}); err != nil {
		t.Fatal(err)
	}
	goal, err := db.GetGoal(ctx, "goal-en")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetGoalTasks(ctx, goal.ID, []string{taskID}, goal.Revision); err != nil {
		t.Fatal(err)
	}

	preface := svc.CoordinatorPreface(ctx, planThread)
	assertNoHan(t, "CoordinatorPreface(en)", preface)
	if !strings.HasSuffix(preface, config.ReplyLanguageReminderEn) {
		t.Fatalf("CoordinatorPreface(en) missing English reminder")
	}

	gotTask, err := db.GetTask(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReviewTask(ctx, gotTask.ID, ReviewRequest, "Check edge cases", gotTask.Revision); err != nil {
		t.Fatal(err)
	}
	starts, _, _ := driver.snapshot()
	if len(starts) != 1 {
		t.Fatalf("expected 1 review start, got %d", len(starts))
	}
	assertNoHan(t, "ReviewTask prompt(en)", starts[0].Prompt)
	if !strings.HasSuffix(starts[0].Prompt, config.ReplyLanguageReminderEn) {
		t.Fatalf("ReviewTask prompt(en) missing English reminder")
	}

	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	if err := db.CreateTask(ctx, store.Task{
		ID:     "wait-en",
		Status: string(TaskStatusWaiting),
		Meta:   EncodeTaskMeta(TaskMeta{WaitKind: "human", WakeAt: now.Add(-time.Minute).Format(time.RFC3339), Summary: "Approve"}),
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.CheckWaits(ctx, now); err != nil {
		t.Fatal(err)
	}
	decisions, err := db.ListStewardDecisions(ctx, "open", 0)
	if err != nil || len(decisions) == 0 {
		t.Fatalf("expected wait decision, got %v, %v", decisions, err)
	}
	var opts []DecisionOption
	if err := json.Unmarshal([]byte(decisions[0].OptionsJSON), &opts); err != nil {
		t.Fatal(err)
	}
	for _, opt := range opts {
		assertNoHan(t, "CheckWaits option", opt.Text)
	}
}
