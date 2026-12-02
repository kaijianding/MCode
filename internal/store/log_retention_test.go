package store

import (
	"context"
	"testing"
	"time"
)

func TestPruneLogs(t *testing.T) {
	s := OpenForTest(t)
	ctx := context.Background()

	cutoff := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	oldTime := cutoff.Add(-48 * time.Hour)
	olderTime := cutoff.Add(-72 * time.Hour)
	newTime := cutoff.Add(24 * time.Hour)

	// 1. swarm_reports：旧记录被删，新记录保留。
	for _, r := range []SwarmReport{
		{BeeID: "bee-old", LeadThreadID: "lead-1", CreatedAt: oldTime},
		{BeeID: "bee-new", LeadThreadID: "lead-1", CreatedAt: newTime},
	} {
		if err := s.SaveSwarmReport(ctx, r); err != nil {
			t.Fatalf("SaveSwarmReport %s: %v", r.BeeID, err)
		}
	}

	// 2. attention_events：已消解且旧的被删，未消解和新的保留。
	for _, ev := range []struct {
		id         string
		resolvedAt *time.Time
	}{
		{id: "att-old-resolved", resolvedAt: &oldTime},
		{id: "att-old-open", resolvedAt: nil},
		{id: "att-new-resolved", resolvedAt: &newTime},
	} {
		var resolved any
		if ev.resolvedAt != nil {
			resolved = formatTime(*ev.resolvedAt)
		}
		if _, err := s.db.ExecContext(ctx, `
			INSERT INTO attention_events (
				id, kind, subject_type, subject_id, entered_at, dedupe_key, created_at, updated_at, resolved_at
			) VALUES (?, 'test', 'task', ?, ?, ?, ?, ?, ?)
		`, ev.id, ev.id, formatTime(oldTime), "key-"+ev.id, formatTime(oldTime), formatTime(oldTime), resolved); err != nil {
			t.Fatalf("insert attention_event %s: %v", ev.id, err)
		}
	}

	// 3. steward_decisions：非 open 且旧的被删，open 和新的保留。
	for _, d := range []struct {
		id        string
		status    string
		updatedAt time.Time
	}{
		{id: "D-0001", status: DecisionStatusAnswered, updatedAt: oldTime},
		{id: "D-0002", status: DecisionStatusOpen, updatedAt: oldTime},
		{id: "D-0003", status: DecisionStatusIgnored, updatedAt: newTime},
	} {
		if _, err := s.db.ExecContext(ctx, `
			INSERT INTO steward_decisions (id, status, created_at, updated_at)
			VALUES (?, ?, ?, ?)
		`, d.id, d.status, formatTime(olderTime), formatTime(d.updatedAt)); err != nil {
			t.Fatalf("insert steward_decision %s: %v", d.id, err)
		}
	}

	// 4. automation_runs：a1 有 2 条旧已完成（含一条不带 'Z'）+ 1 条新 running；
	// a2 只有 2 条旧已完成，其中最新一条应当保留，较早一条被删。
	for _, autoID := range []string{"auto-1", "auto-2"} {
		if _, err := s.db.ExecContext(ctx, `
			INSERT INTO automations (id, name, prompt, schedule, enabled, status, revision, created_at, updated_at)
			VALUES (?, ?, 'p', '{}', 1, 'active', 1, ?, ?)
		`, autoID, autoID, formatTime(olderTime), formatTime(olderTime)); err != nil {
			t.Fatalf("insert automation %s: %v", autoID, err)
		}
	}
	for _, r := range []struct {
		id         string
		autoID     string
		status     string
		startedAt  string
		finishedAt *string
	}{
		{id: "run-a1-old-noz", autoID: "auto-1", status: "succeeded", startedAt: "2026-05-29T12:00:00", finishedAt: strPtr(formatTime(olderTime))},
		{id: "run-a1-old", autoID: "auto-1", status: "succeeded", startedAt: formatTime(oldTime), finishedAt: strPtr(formatTime(oldTime))},
		{id: "run-a1-running", autoID: "auto-1", status: "running", startedAt: formatTime(newTime), finishedAt: nil},
		{id: "run-a2-older", autoID: "auto-2", status: "succeeded", startedAt: formatTime(olderTime), finishedAt: strPtr(formatTime(olderTime))},
		{id: "run-a2-latest-old", autoID: "auto-2", status: "succeeded", startedAt: formatTime(oldTime), finishedAt: strPtr(formatTime(oldTime))},
	} {
		if _, err := s.db.ExecContext(ctx, `
			INSERT INTO automation_runs (id, automation_id, status, started_at, finished_at)
			VALUES (?, ?, ?, ?, ?)
		`, r.id, r.autoID, r.status, r.startedAt, r.finishedAt); err != nil {
			t.Fatalf("insert automation_run %s: %v", r.id, err)
		}
	}

	report, err := s.PruneLogs(ctx, cutoff)
	if err != nil {
		t.Fatalf("PruneLogs: %v", err)
	}
	want := LogPruneReport{
		SwarmReports:     1,
		AttentionEvents:  1,
		StewardDecisions: 1,
		AutomationRuns:   3,
	}
	if report != want {
		t.Fatalf("PruneLogs report = %+v, want %+v", report, want)
	}

	assertRemainingIDs(t, s, "swarm_reports", "bee_id", []string{"bee-new"})
	assertRemainingIDs(t, s, "attention_events", "id", []string{"att-new-resolved", "att-old-open"})
	assertRemainingIDs(t, s, "steward_decisions", "id", []string{"D-0002", "D-0003"})
	assertRemainingIDs(t, s, "automation_runs", "id", []string{"run-a1-running", "run-a2-latest-old"})
}

func assertRemainingIDs(t *testing.T, s *Store, table, col string, want []string) {
	t.Helper()
	rows, err := s.db.QueryContext(context.Background(), "SELECT "+col+" FROM "+table+" ORDER BY "+col+" ASC")
	if err != nil {
		t.Fatalf("query %s: %v", table, err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan %s: %v", table, err)
		}
		got = append(got, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate %s: %v", table, err)
	}
	if len(got) != len(want) {
		t.Fatalf("%s remaining = %v, want %v", table, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s remaining = %v, want %v", table, got, want)
		}
	}
}
