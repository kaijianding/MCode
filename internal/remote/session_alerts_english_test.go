package remote

import (
	"testing"

	"github.com/egoist/mygo/i18n"

	"mcode/internal/harness"
	"mcode/internal/remote/wire"
)

func TestSessionAlertsEnglishAndZhHans(t *testing.T) {
	t.Cleanup(func() {
		i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	})

	runCheck := func(localeTag, wantDoneTitle, wantPlanTitle string) {
		t.Helper()
		i18n.SetLocaleFunc(func() string { return localeTag })

		d := NewSessionAlertDetector()
		threadID := "thread-locale"

		d.Observe(threadID, "thread.summary", wire.ThreadSummary{
			ID:                threadID,
			Title:             "Refactor",
			IsRunning:         true,
			HasPendingRequest: false,
		})

		detail := "# Migration Plan\n\nStep 1"
		planAlert, ok := d.Observe(threadID, "requests.changed", wire.RequestsChangedParams{
			ThreadID: threadID,
			Requests: []wire.RemoteRequest{{
				ThreadID:  threadID,
				RequestID: "req-plan",
				Kind:      string(harness.RequestKindPlan),
				Detail:    &detail,
			}},
		})
		if !ok {
			t.Fatalf("%s: expected plan alert", localeTag)
		}
		if planAlert.Title != wantPlanTitle {
			t.Fatalf("%s: plan title = %q, want %q", localeTag, planAlert.Title, wantPlanTitle)
		}

		doneAlert, ok := d.Observe(threadID, "thread.summary", wire.ThreadSummary{
			ID:        threadID,
			Title:     "Refactor",
			IsRunning: false,
		})
		if !ok {
			t.Fatalf("%s: expected done alert", localeTag)
		}
		if doneAlert.Title != wantDoneTitle {
			t.Fatalf("%s: done title = %q, want %q", localeTag, doneAlert.Title, wantDoneTitle)
		}
	}

	t.Run("en", func(t *testing.T) {
		runCheck("en", "Chat Completed", "Plan Needs Approval")
	})

	t.Run("zh-Hans", func(t *testing.T) {
		runCheck("zh-Hans", "会话已完成", "计划待确认")
	})
}
