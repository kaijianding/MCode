package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"mcode/internal/attention"
	"mcode/internal/automation"
	"mcode/internal/config"
	"mcode/internal/frontdesk"
	"mcode/internal/remote"
	"mcode/internal/remote/wire"
	"mcode/internal/store"
)

func newStewardAutomationTestWiring(t *testing.T) (*attentionWiring, *store.Store, string) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.Orchestration.Steward.Enabled = true
	if err := config.Save(dir, cfg); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenTestPath(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	hub := remote.NewStreamHub(remote.StreamHubOptions{})
	t.Cleanup(hub.Close)

	backend := remote.NewMemoryBackend(hub)
	t.Cleanup(backend.Close)

	if err := backend.AttachStore(ctx, db); err != nil {
		t.Fatal(err)
	}
	backend.AddProject(wire.ProjectSummary{ID: "home", Name: "总管", Path: filepath.Join(dir, "home")})
	feedID, err := backend.EnsureStewardFeedThread(ctx, "home")
	if err != nil {
		t.Fatal(err)
	}
	w := newAttentionWiring(attentionWiringOptions{
		Service:              attention.New(db, attention.Options{}),
		Store:                db,
		DataDir:              dir,
		AppendStewardMessage: backend.AppendStewardMessage,
	})
	return w, db, feedID
}

func TestStewardAutomationNothingToReport(t *testing.T) {
	ctx := context.Background()

	t.Run("silent_nothing_to_report", func(t *testing.T) {
		w, db, feedID := newStewardAutomationTestWiring(t)
		var notified int
		w.setAutomationNotify(func(title, body, threadID string) { notified++ })

		summary := "  NOTHING_TO_REPORT all green"
		threadID := "thread-silent"
		def := automation.Definition{
			Automation: store.Automation{ID: "auto-silent", Name: "巡检", Enabled: true},
			Spec:       automation.Spec{Origin: "steward"},
		}
		run := store.AutomationRun{
			ID:            "run-silent",
			ThreadID:      &threadID,
			Status:        automation.RunSucceeded,
			ResultSummary: &summary,
		}
		w.HandleAutomationRun(def, run)

		messages, _, err := db.ListMessages(ctx, feedID, 0, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(messages) != 0 {
			t.Fatalf("静默运行不应写入总管消息，实际 %d 条: %+v", len(messages), messages)
		}
		if notified != 0 {
			t.Fatalf("静默运行不应发送通知，实际 %d 条", notified)
		}
		w.automationResultMu.Lock()
		_, recorded := w.automationResults[run.ID]
		w.automationResultMu.Unlock()
		if !recorded {
			t.Fatalf("静默运行应在 automationResults 中记录 %q", run.ID)
		}
	})

	t.Run("normal_summary_writes_steward_message", func(t *testing.T) {
		w, db, feedID := newStewardAutomationTestWiring(t)
		var notified int
		w.setAutomationNotify(func(title, body, threadID string) { notified++ })

		summary := "发现 1 个失败任务"
		threadID := "thread-normal"
		def := automation.Definition{
			Automation: store.Automation{ID: "auto-normal", Name: "巡检", Enabled: true},
			Spec:       automation.Spec{Origin: "steward"},
		}
		run := store.AutomationRun{
			ID:            "run-normal",
			ThreadID:      &threadID,
			Status:        automation.RunSucceeded,
			ResultSummary: &summary,
		}
		w.HandleAutomationRun(def, run)

		messages, _, err := db.ListMessages(ctx, feedID, 0, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(messages) != 1 {
			t.Fatalf("正常摘要应写入 1 条总管消息，实际 %d 条: %+v", len(messages), messages)
		}
		if messages[0].Role != "system" || messages[0].Kind != "steward_result" || messages[0].Text != "巡检\n发现 1 个失败任务" {
			t.Fatalf("总管消息内容错误: %+v", messages[0])
		}
		if notified != 1 {
			t.Fatalf("正常摘要应发送 1 条通知，实际 %d 条", notified)
		}
	})

	t.Run("create_automation_prompt_includes_marker", func(t *testing.T) {
		creator := &frontdeskAutomationCreatorFake{}
		service := frontdeskAutomation{service: creator, store: frontdeskAutomationSettingsFake{}}
		if _, err := service.CreateAutomation(ctx, frontdesk.AutomationInput{
			ProjectID: "p",
			Name:      "巡检",
			Prompt:    "  check status  ",
			Schedule:  "interval:3600",
		}); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(creator.input.Prompt, "check status\n\n") || !strings.Contains(creator.input.Prompt, stewardNothingToReport) {
			t.Fatalf("Prompt 缺少静默约定: %q", creator.input.Prompt)
		}
	})
}
