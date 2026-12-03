package mcodeui

import (
	"testing"

	"mcode/internal/locale"
)

func TestSwarmReportNoContentLocalized(t *testing.T) {
	report := "[Swarm] Bee report: Aria finished.\n\n" +
		"## Aria: Empty report (completed)\n" +
		"- Merge: merged\n" +
		"- Summary: no report content."

	_, entries := parseSwarmReport(report)
	if len(entries) != 1 {
		t.Fatalf("期望解析出 1 条汇报，实际 %d", len(entries))
	}
	if entries[0].Summary != locale.T("swmReportNoContent") || entries[0].Summary != "没有汇报内容。" {
		t.Fatalf("中文界面 Summary = %q, want %q", entries[0].Summary, locale.T("swmReportNoContent"))
	}

	useTestLocale(t, "en")
	_, enEntries := parseSwarmReport(report)
	if len(enEntries) != 1 {
		t.Fatalf("期望解析出 1 条汇报，实际 %d", len(enEntries))
	}
	if enEntries[0].Summary != locale.T("swmReportNoContent") || enEntries[0].Summary != "No report content." {
		t.Fatalf("英文界面 Summary = %q, want %q", enEntries[0].Summary, locale.T("swmReportNoContent"))
	}

	other := "[Swarm] Bee report: Aria finished.\n\n" +
		"## Aria: Non-empty (completed)\n" +
		"- Merge: merged\n" +
		"- Summary: no report content. extra"
	_, otherEntries := parseSwarmReport(other)
	if len(otherEntries) != 1 || otherEntries[0].Summary != "no report content. extra" {
		t.Fatalf("非精确匹配不应替换，实际 %+v", otherEntries)
	}
}
