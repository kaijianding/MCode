package swarm

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"mcode/internal/store"
)

func TestTruncateReportSummaryNamesBeeIDArg(t *testing.T) {
	t.Parallel()
	text, truncated := truncateReportSummary(strings.Repeat("长", ReportSummaryLimit+1))
	if !truncated || !strings.Contains(text, "bee_id") {
		t.Fatalf("unexpected truncated summary: truncated=%v, text=%q", truncated, text)
	}
}

// 短汇报与改动前逐字一致：不加 ID 字段，也没有截断提示。
func TestBuildReport_ShortSummaryUnchanged(t *testing.T) {
	t.Parallel()
	bee := Bee{ThreadID: "bee-short", Name: "Ada", Task: "改文件", Status: StatusCompleted, Merged: true, Summary: "  改好了  "}
	want := ReportPrefix + "Ada finished.\n\n\n" +
		"## Ada: 改文件 (completed)\n" +
		"- Merge: merged\n" +
		"- Changed files: null\n- Conflict files: null\n" +
		"- Summary: 改好了"
	if got := BuildReport([]Bee{bee}); got != want {
		t.Fatalf("短汇报输出变了:\n got: %q\nwant: %q", got, want)
	}
}

// 超过上限的汇报只保留前 ReportSummaryLimit 个 rune，带 ID 字段与截断提示行。
func TestBuildReport_LongSummaryTruncated(t *testing.T) {
	t.Parallel()
	full := strings.Repeat("长", ReportSummaryLimit+500)
	bee := Bee{ThreadID: "bee-long", Name: "Ada", Task: "改文件", Status: StatusCompleted, Merged: true, Summary: full}
	got := BuildReport([]Bee{bee})

	idLine := ReportIDPrefix + "bee-long\n- Summary:"
	if !strings.Contains(got, "- Changed files: null\n- Conflict files: null\n"+idLine) {
		t.Fatalf("ID 字段应排在其他字段之后、汇报总结之前:\n%s", got)
	}
	_, summary, _ := strings.Cut(got, "- Summary: ")
	head, note, ok := strings.Cut(summary, "\n")
	if !ok {
		t.Fatalf("截断后应另起一行写提示:\n%s", summary)
	}
	if head != strings.Repeat("长", ReportSummaryLimit) {
		t.Fatalf("应只保留前 %d 个 rune, 实际 %d", ReportSummaryLimit, utf8.RuneCountInString(head))
	}
	wantNote := fmt.Sprintf("%sthe full text is %d characters", ReportTruncatedPrefix, ReportSummaryLimit+500)
	if !strings.HasPrefix(note, wantNote) || !strings.Contains(note, "swarm_report_get") {
		t.Fatalf("截断提示不对: %q", note)
	}
}

// 全文存档在投递汇报前写入，ClearFinished 丢掉 bee 记录之后仍能读到。
func TestArchiveReport_SurvivesClearFinished(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.OpenForTest(t)

	const leadID = "lead-archive"
	full := strings.Repeat("全", ReportSummaryLimit*2)
	var reported string
	mgr := NewManager(Options{
		Driver:        newFakeDriver(),
		ArchiveReport: st.SaveSwarmReport,
		OnReport: func(leadThreadID, message string) error {
			// 投递时存档必须已经写好。
			if _, err := st.GetSwarmReport(ctx, "bee-done"); err != nil {
				t.Errorf("投递汇报时存档还没写入: %v", err)
			}
			reported = message
			return nil
		},
	})
	mgr.mu.Lock()
	mgr.leads[leadID] = &leadState{
		leadThreadID: leadID,
		enabled:      true,
		bees:         []Bee{{ThreadID: "bee-done", Name: "Aspen", Task: "调研", Status: StatusCompleted, Summary: full}},
	}
	mgr.mu.Unlock()

	mgr.checkReports(ctx)
	if !strings.Contains(reported, ReportIDPrefix+"bee-done") {
		t.Fatalf("长汇报应带 ID 字段:\n%s", reported)
	}
	if err := mgr.ClearFinished(ctx, leadID); err != nil {
		t.Fatalf("ClearFinished 失败: %v", err)
	}
	if n := len(mgr.State(leadID).Bees); n != 0 {
		t.Fatalf("ClearFinished 后应没有 bee, 实际 %d", n)
	}

	rec, err := st.GetSwarmReport(ctx, "bee-done")
	if err != nil {
		t.Fatalf("ClearFinished 后存档应仍可读: %v", err)
	}
	if rec.LeadThreadID != leadID || rec.Name != "Aspen" || rec.Task != "调研" || rec.Summary != full {
		t.Fatalf("存档内容不完整: %+v", rec)
	}
}

// 摘要为空时不写入存档行，避免遮蔽后续的消息回退逻辑。
func TestArchiveReport_SkipsEmptySummary(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.OpenForTest(t)

	const leadID = "lead-archive-empty"
	var reported bool
	mgr := NewManager(Options{
		Driver:        newFakeDriver(),
		ArchiveReport: st.SaveSwarmReport,
		OnReport: func(leadThreadID, message string) error {
			reported = true
			return nil
		},
	})
	mgr.mu.Lock()
	mgr.leads[leadID] = &leadState{
		leadThreadID: leadID,
		enabled:      true,
		bees:         []Bee{{ThreadID: "bee-empty", Name: "Aria", Task: "任务", Status: StatusStopped, Summary: " \n "}},
	}
	mgr.mu.Unlock()

	mgr.checkReports(ctx)
	if !reported {
		t.Fatal("预期仍应投递汇报")
	}
	if _, err := st.GetSwarmReport(ctx, "bee-empty"); err != store.ErrNotFound {
		t.Fatalf("空摘要不应写入存档，实际 err=%v", err)
	}
}
