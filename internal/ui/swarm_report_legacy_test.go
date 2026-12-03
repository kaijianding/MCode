package mcodeui

import (
	"reflect"
	"strings"
	"testing"

	"mcode/internal/swarm"
)

const (
	// 现在后端生成的英文汇报。
	swarmReportEnglishFixture = "[Swarm] Bee report: Aria, Bram finished.\n\n" +
		"## Aria: Fix parser (completed)\n" +
		"- Merge: merged (review passed)\n" +
		"- Tier: deep · model: anthropic/opus · user-chosen model\n" +
		"- Credibility: cited 2/3 verified, unverifiable: a.go:1, reads consistent\n" +
		"- Changed files: [\"a.go\",\"b.go\"]\n" +
		"- Conflict files: []\n" +
		"- Stats: {\"durationMs\":33000,\"toolCalls\":9,\"linesAdded\":3,\"linesDeleted\":1}\n" +
		"- ID: bee-aria\n" +
		"- Summary: ## Conclusion\n解析器已修复。\n\n## Details\n1. 改了 a.go\n" +
		"(Summary truncated: the full text is 9 characters, only the first 3 are kept here.)\n\n" +
		"## Bram: Fix lexer (failed)\n" +
		"- Merge: failed\n" +
		"- Changed files: []\n" +
		"- Summary: lexer broke"

	// 同一份内容的旧中文写法（历史会话里永远是这样）。
	swarmReportChineseFixture = "[编排] 子代理汇报：Aria, Bram 已结束工作。\n\n" +
		"## Aria：Fix parser (已完成)\n" +
		"- 合并结果：已合入（审查通过）\n" +
		"- 档位：deep · 模型：anthropic/opus · 用户指定模型\n" +
		"- 可信度：引用 2/3 核实，不可核实：a.go:1，读取一致\n" +
		"- 改动文件：[\"a.go\",\"b.go\"]\n" +
		"- 冲突文件：[]\n" +
		"- 统计：{\"durationMs\":33000,\"toolCalls\":9,\"linesAdded\":3,\"linesDeleted\":1}\n" +
		"- ID：bee-aria\n" +
		"- 汇报总结：## 结论\n解析器已修复。\n\n## 详情\n1. 改了 a.go\n" +
		"（汇报总结已截断：全文共 9 字，这里只保留前 3 字。）\n\n" +
		"## Bram：Fix lexer (失败)\n" +
		"- 合并结果：失败\n" +
		"- 改动文件：[]\n" +
		"- 汇报总结：lexer broke"
)

func firstOf(a, _ string) string  { return a }
func secondOf(_, b string) string { return b }

// TestSwarmReportLegacyMarkers 验证新的英文汇报与旧的中文汇报解析成同样的结构，
// 且所有通知前缀（新、[编排]、[Hydra]）都能识别与剥离。
func TestSwarmReportLegacyMarkers(t *testing.T) {
	_, english := parseSwarmReport(swarmReportEnglishFixture)
	_, chinese := parseSwarmReport(swarmReportChineseFixture)
	if len(english) != 2 || len(chinese) != 2 {
		t.Fatalf("应各解析出 2 个条目：english=%d chinese=%d", len(english), len(chinese))
	}
	for i := range english {
		e, c := english[i], chinese[i]
		for field, pair := range map[string][2]any{
			"Name": {e.Name, c.Name}, "Task": {e.Task, c.Task}, "Status": {e.Status, c.Status}, "Tier": {e.Tier, c.Tier},
			"Model": {e.Model, c.Model}, "DirectModel": {e.DirectModel, c.DirectModel}, "BeeID": {e.BeeID, c.BeeID},
			"Truncated": {e.Truncated, c.Truncated}, "ChangedFiles": {e.ChangedFiles, c.ChangedFiles},
			"ConflictFiles": {e.ConflictFiles, c.ConflictFiles}, "DurationMs": {e.DurationMs, c.DurationMs},
			"ToolCalls": {e.ToolCalls, c.ToolCalls}, "LinesAdded": {e.LinesAdded, c.LinesAdded},
			// 总结正文里的标题是 bee 自己写的（新「## Conclusion」旧「## 结论」），拆开后的内容一致。
			"Conclusion": {firstOf(splitSwarmReport(e.Summary)), firstOf(splitSwarmReport(c.Summary))},
			"Detail":     {secondOf(splitSwarmReport(e.Summary)), secondOf(splitSwarmReport(c.Summary))},
			// 合并结果与可信度按界面语言显示后一致。
			"MergeResult": {swarmMergeResultText(e.MergeResult), swarmMergeResultText(c.MergeResult)},
			"Credibility": {swarmCredibilityText(e.Credibility), swarmCredibilityText(c.Credibility)},
		} {
			if !reflect.DeepEqual(pair[0], pair[1]) {
				t.Errorf("条目 %d 的 %s 新旧写法不一致：english=%#v chinese=%#v", i, field, pair[0], pair[1])
			}
		}
	}
	first := english[0]
	if first.Status != "已完成" || english[1].Status != "失败" {
		t.Errorf("状态应归一为界面内部状态词：%q %q", first.Status, english[1].Status)
	}
	if first.Tier != "deep" || first.Model != "anthropic/opus" || !first.DirectModel || first.BeeID != "bee-aria" || !first.Truncated {
		t.Errorf("档位、模型、ID、截断标记解析不对：%+v", first)
	}
	conclusion, detail := splitSwarmReport(first.Summary)
	if conclusion != "解析器已修复。" || !strings.HasPrefix(detail, "1. 改了 a.go") {
		t.Errorf("结论与详情拆分不对：%q / %q", conclusion, detail)
	}
	if headline := swarmReportHeadline(first.Summary); headline != "解析器已修复。" {
		t.Errorf("headline = %q", headline)
	}
	// 旧的「## 结论」「## 详情」与新的标题拆出同样的结果。
	if c2, d2 := splitSwarmReport("## 结论\n解析器已修复。\n\n## 详情\n1. 改了 a.go"); c2 != conclusion || d2 != detail {
		t.Errorf("旧标题拆分不一致：%q / %q", c2, d2)
	}
	if swarmReportEnglishFixture == swarmReportChineseFixture || !isSwarmReportMessage(Message{Role: "user", Text: swarmReportEnglishFixture}) ||
		!isSwarmReportMessage(Message{Role: "user", Text: swarmReportChineseFixture}) {
		t.Error("新旧汇报都应识别为汇报消息")
	}

	// 中文界面下，新的英文取值显示成与以前相同的中文；英文界面显示英文。
	if got := swarmMergeResultText("merged (review passed)"); got != "已合入（审查通过）" {
		t.Errorf("zh 合并结果 = %q", got)
	}
	if got := swarmCredibilityText("cited 2/3 verified, unverifiable: a.go:1, cited without reading: b.go"); got != "引用 2/3 核实，不可核实：a.go:1，未读却引用：b.go" {
		t.Errorf("zh 可信度 = %q", got)
	}
	if got := swarmMergeResultText("合并失败（conflict in main.go）"); got != "合并失败（conflict in main.go）" {
		t.Errorf("未知合并结果应原样显示：%q", got)
	}
	useTestLocale(t, "en")
	if got := swarmMergeResultText("已合入"); got != "Merged" {
		t.Errorf("en 合并结果（旧写法）= %q", got)
	}
	if got := swarmCredibilityText("引用 2/3 核实，读取记录不可用"); got != "2/3 citations verified, read record unavailable" {
		t.Errorf("en 可信度（旧写法）= %q", got)
	}
	if !swarmCredibilityWarns("cited 1/2 verified, cited without reading: a.go") || swarmCredibilityWarns("cited 2/2 verified, reads consistent") {
		t.Error("可信度警告判断不对")
	}

	// 通知前缀：新、[编排]、[Hydra] 都要识别并剥离。
	for _, prefix := range []string{swarmNoticePrefix, legacyCNSwarmNoticePrefix, legacySwarmNoticePrefix} {
		text := prefix + "已派出 Aspen"
		if !isSwarmNoticeText(text) || swarmStripNoticePrefix(text) != "已派出 Aspen" {
			t.Errorf("前缀 %q 没有被识别或剥离：%q", prefix, swarmStripNoticePrefix(text))
		}
	}
	if isSwarmNoticeText("[Swarm mode] rules") || isSwarmNoticeText("普通消息 [Swarm]") || swarmStripNoticePrefix("普通消息") != "普通消息" {
		t.Error("非通知文本不应识别或改动")
	}
	if swarmNoticePrefix != swarm.NoticePrefix || swarmReportPrefix != swarm.ReportPrefix || swarmReportIDPrefix != swarm.ReportIDPrefix || swarmReportTruncatedPrefix != swarm.ReportTruncatedPrefix {
		t.Error("界面与后端的前缀常量必须一致")
	}
	// 后端真实生成的汇报能被界面解析。
	built := swarm.BuildReport([]swarm.Bee{{Name: "Cedar", Task: "Add test", Status: swarm.StatusCompleted, Merged: true, Tier: "edit", ChangedFiles: []string{"x.go"}, Summary: "## Conclusion\nok\n\n## Details\nmore"}})
	_, entries := parseSwarmReport(built)
	if len(entries) != 1 || entries[0].Name != "Cedar" || entries[0].Status != "已完成" || entries[0].Tier != "edit" || entries[0].MergeResult != "merged" || !reflect.DeepEqual(entries[0].ChangedFiles, []string{"x.go"}) {
		t.Fatalf("BuildReport 的输出应能被解析：%+v\n%s", entries, built)
	}
	if conclusion, _ := splitSwarmReport(entries[0].Summary); conclusion != "ok" {
		t.Errorf("结论 = %q", conclusion)
	}
}
