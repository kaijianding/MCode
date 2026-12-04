package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestFrontdeskRecentWindow(t *testing.T) {
	ctx := context.Background()
	_, backend, svc := newFrontdeskAdapterFixture(t)
	feed, err := backend.EnsureStewardFeedThread(ctx, "home")
	if err != nil {
		t.Fatal(err)
	}

	appendMsg := func(role, kind, text string) {
		t.Helper()
		if err := backend.AppendStewardMessage(ctx, feed, role, kind, text); err != nil {
			t.Fatal(err)
		}
	}

	for i := 1; i <= 3; i++ {
		appendMsg("user", "", fmt.Sprintf("user-%d", i))
	}
	for i := 1; i <= 15; i++ {
		payload, err := json.Marshal(map[string]any{
			"task":    fmt.Sprintf("t-%d", i),
			"thread":  fmt.Sprintf("run-%d", i),
			"title":   fmt.Sprintf("Task\n%d", i),
			"summary": fmt.Sprintf("Done\titem %d", i),
			"status":  "done",
			"owner":   true,
		})
		if err != nil {
			t.Fatal(err)
		}
		appendMsg("assistant", "steward_result", string(payload))
	}
	decisionPayload, err := json.Marshal(map[string]any{
		"id":          "D-0001",
		"task":        "Task 15",
		"task_id":     "t-15",
		"thread":      "run-15",
		"question":    "Deploy\nnow?",
		"options":     []string{"yes", "no"},
		"recommended": "yes",
	})
	if err != nil {
		t.Fatal(err)
	}
	appendMsg("assistant", "steward_decision", string(decisionPayload))
	appendMsg("user", "", "user-4")

	got, err := svc.Recent(ctx, feed, 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 20 {
		t.Fatalf("got %d messages, want 20: %+v", len(got), got)
	}

	var users []string
	var results []string
	var decisions []string
	for _, m := range got {
		text := m.Content[0].Text
		switch m.Role {
		case "user":
			users = append(users, text)
		case "system":
			if strings.HasPrefix(text, "Task result: ") {
				if strings.Contains(text, "{") {
					t.Fatalf("result rendered as JSON: %q", text)
				}
				results = append(results, text)
			} else if strings.HasPrefix(text, "Decision ") {
				decisions = append(decisions, text)
			} else {
				t.Fatalf("unexpected system line: %q", text)
			}
		default:
			t.Fatalf("unexpected role %q: %+v", m.Role, m)
		}
	}

	if strings.Join(users, ",") != "user-1,user-2,user-3,user-4" {
		t.Fatalf("users = %v, want [user-1 user-2 user-3 user-4]", users)
	}
	if len(results) != 15 || results[0] != "Task result: Task 1: Done item 1" || results[14] != "Task result: Task 15: Done item 15" {
		t.Fatalf("results = %v", results)
	}
	if len(decisions) != 1 || decisions[0] != "Decision D-0001 asked: Deploy now?" {
		t.Fatalf("decisions = %v", decisions)
	}

	t.Run("stops at limit counted messages and falls back on non-JSON result", func(t *testing.T) {
		feed2, err := backend.EnsureStewardFeedThread(ctx, "project")
		if err != nil {
			t.Fatal(err)
		}
		writeMsg := func(role, kind, text string) {
			t.Helper()
			if err := backend.AppendStewardMessage(ctx, feed2, role, kind, text); err != nil {
				t.Fatal(err)
			}
		}
		writeMsg("assistant", "steward_result", `{"title":"Old","summary":"Ignored"}`)
		writeMsg("user", "", "old-user")
		writeMsg("user", "", "kept-user-1")
		writeMsg("assistant", "steward_result", "Task\nfailed badly")
		writeMsg("assistant", "", "kept-assistant")
		writeMsg("system", "steward_decision_answer", `{"id":"D-0002","answer":"yes"}`)

		msgs, err := svc.Recent(ctx, feed2, 2)
		if err != nil {
			t.Fatal(err)
		}
		want := []struct{ role, text string }{
			{"user", "kept-user-1"},
			{"system", "Task result: Task failed badly"},
			{"assistant", "kept-assistant"},
			{"system", "Decision D-0002 answered: yes"},
		}
		if len(msgs) != len(want) {
			t.Fatalf("got %d messages, want %d: %+v", len(msgs), len(want), msgs)
		}
		for i, w := range want {
			if msgs[i].Role != w.role || msgs[i].Content[0].Text != w.text {
				t.Fatalf("msg[%d] = (%q, %q), want (%q, %q)", i, msgs[i].Role, msgs[i].Content[0].Text, w.role, w.text)
			}
		}
	})
}
