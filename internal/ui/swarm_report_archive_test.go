package mcodeui

import (
	"testing"
)

// 存档读不到时，展开卡片退回显示消息里的截断文本。
func TestSwarmReportDisplaySummary_FallsBackWhenArchiveMissing(t *testing.T) {
	s := &chatState{client: NewFakeClient()}
	e := swarmReportEntry{BeeID: "bee-missing", Truncated: true, Summary: "前一千五百字"}
	if got := swarmReportDisplaySummary(s, e); got != e.Summary {
		t.Fatalf("存档读不到时应退回截断文本，实际 %q", got)
	}
	// 未被截断的汇报直接用消息里的文本，不读存档。
	short := swarmReportEntry{BeeID: "bee-short", Summary: "完整汇报"}
	if got := swarmReportDisplaySummary(s, short); got != short.Summary {
		t.Fatalf("未截断汇报应原样返回，实际 %q", got)
	}
}
