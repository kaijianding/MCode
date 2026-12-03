package mcodeui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"mcode/internal/locale"
)

func TestLeftoverLiteralsEnglishTimeline(t *testing.T) {
	setLang := func(lang string) {
		locale.SetLocaleFunc(func() string { return lang })
	}
	t.Cleanup(func() {
		locale.SetLocaleFunc(func() string { return testLocale.Load().(string) })
	})

	assertNoHan := func(name, got string) {
		t.Helper()
		if containsHan(got) {
			t.Fatalf("%s 在英文下不应包含汉字，实际=%q", name, got)
		}
	}

	setLang("en")

	// 1. thread_export.go 与 timeline_resolved_plan.go
	assertNoHan("threadExportFileName", threadExportFileName("", ".md"))

	thread := Thread{
		ID:        "th-en-1",
		ProjectID: "p-1",
		Title:     "Test Thread",
		Provider:  "claude",
		Model:     "opus",
		UpdatedAt: time.Date(2026, 10, 18, 10, 0, 0, 0, time.UTC),
	}
	exportedAt := time.Date(2026, 10, 19, 9, 30, 0, 0, time.UTC)
	msgs := []Message{
		{ID: "m1", Role: "user", Text: "hello"},
		{ID: "m2", Role: "assistant", Kind: "text", Text: "answer", Media: []MessageMedia{{ID: "a1"}}},
		{ID: "m3", Role: "assistant", Kind: "reasoning", Text: "thinking"},
		{ID: "m4", Role: "tool", Text: "echo hi"},
		{ID: "m5", Kind: planDecisionMessageKind, Text: `{"requestID":"r1","plan":"Step 1","approved":true}`},
		{ID: "m6", Kind: planDecisionMessageKind, Text: `{"requestID":"r2","plan":"Step 2","approved":false,"feedback":"Revise"}`},
	}

	md := buildThreadExportMarkdown(thread, msgs, exportedAt)
	assertNoHan("buildThreadExportMarkdown", md)
	for _, want := range []string{"## User", "## Assistant", "<details><summary>Tool / Reasoning</summary>", "Unnamed Attachment", "## Plan · Approved", "## Plan · Rejected"} {
		if !strings.Contains(md, want) {
			t.Fatalf("英文导出缺少 %q，实际：\n%s", want, md)
		}
	}

	// 降级导出：工具调用折叠计数、工具输出截断、思考保留头尾、降级说明
	var longMsgs []Message
	for turn := 0; turn < 6; turn++ {
		longMsgs = append(longMsgs,
			Message{ID: "t", Role: "tool", Kind: "tool", ToolName: "bash", Text: strings.Repeat("x", 6000), TurnIndex: turn},
			Message{ID: "r", Role: "reasoning", Kind: "reasoning", Text: strings.Repeat("a", threadExportThinkingKeep) + strings.Repeat("b", 500) + strings.Repeat("c", threadExportThinkingKeep), TurnIndex: turn},
			Message{ID: "a", Role: "assistant", Kind: "text", Text: "reply", TurnIndex: turn},
			Message{ID: "u", Role: "user", Text: "prompt", TurnIndex: turn},
		)
	}
	fullLen := len([]rune(buildThreadExportMarkdown(thread, longMsgs, exportedAt)))
	degraded, trimmed := buildThreadExportMarkdownBudgeted(thread, longMsgs, exportedAt, fullLen/3)
	if !trimmed {
		t.Fatal("英文预算导出应当触发降级")
	}
	assertNoHan("buildThreadExportMarkdownBudgeted(degraded)", degraded)
	assertNoHan("threadExportTruncateText", threadExportTruncateText(strings.Repeat("x", 20), 5))
	assertNoHan("threadExportKeepHeadAndTail", threadExportKeepHeadAndTail(strings.Repeat("y", 20), 5))

	// 正文超预算时触发末尾硬截断标记
	huge := []Message{{ID: "m-huge", Role: "user", Text: strings.Repeat("z", 1000)}}
	hardTrimmed, didTrim := buildThreadExportMarkdownBudgeted(thread, huge, exportedAt, 300)
	if !didTrim {
		t.Fatal("正文本身超预算应当触发硬截断")
	}
	assertNoHan("buildThreadExportMarkdownBudgeted(hardTrim)", hardTrimmed)

	// 2. timeline_resolved_plan.go
	assertNoHan("resolvedPlanExport(approved)", resolvedPlanExport(resolvedPlan{Plan: "Run", Approved: true}))
	assertNoHan("resolvedPlanExport(rejected)", resolvedPlanExport(resolvedPlan{Plan: "Run", Approved: false, Feedback: "Fix"}))

	// 3. timeline_background_tasks.go
	assertNoHan("backgroundTasksTooltipSuffix", backgroundTasksTooltipSuffix())

	// 4. usage_status.go
	assertNoHan("usageStaleSuffix", usageStaleSuffix())

	// 5. ui_state.go
	uiStateDataDir.RLock()
	origDataDir := uiStateDataDir.dir
	uiStateDataDir.RUnlock()
	SetUIStateDataDir("")
	t.Cleanup(func() { SetUIStateDataDir(origDataDir) })
	t.Setenv("MCODE_DATA", "")
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	if err := saveUIState(UIState{}); err == nil {
		t.Fatal("缺少数据目录时 saveUIState 应返回错误")
	} else {
		assertNoHan("saveUIState(noDataDir)", err.Error())
	}
	if err := saveUIStateFile(uiStateFile{}); err == nil {
		t.Fatal("缺少数据目录时 saveUIStateFile 应返回错误")
	} else {
		assertNoHan("saveUIStateFile(noDataDir)", err.Error())
	}

	// 6. terminal.go（Windows 终端显示名）
	origGOOS := terminalGOOS
	origLookPath := terminalAppLookPath
	t.Cleanup(func() {
		terminalGOOS = origGOOS
		terminalAppLookPath = origLookPath
	})
	resetTerminalAppsCache(t)
	terminalGOOS = "windows"
	terminalAppLookPath = func(string) (string, error) { return "", errors.New("not found") }
	opts, selected := terminalAppOptions("命令提示符")
	if selected != "Command Prompt" {
		t.Fatalf("英文下选中项应为 Command Prompt，得到 %q", selected)
	}
	for _, opt := range opts {
		assertNoHan("terminalAppOptions", opt)
	}
	if app, ok := resolveTerminalApp("命令提示符"); !ok || app.Name != "命令提示符" {
		t.Fatalf("已保存的中文配置名应继续匹配，得到 %+v, %v", app, ok)
	}
	if app, ok := resolveTerminalApp("Command Prompt"); !ok || app.Name != "命令提示符" {
		t.Fatalf("英文显示名应能解析到 cmd 候选，得到 %+v, %v", app, ok)
	}

	// 8. cmd/mcode/main.go 用到的启动失败文案键
	assertNoHan("miscAppCrash", locale.T("miscAppCrash", "err", "boom", "stack", "trace"))
	assertNoHan("miscSetDataDirEnvFailed", locale.T("miscSetDataDirEnvFailed", "err", "denied"))

	// 切回 zh-Hans 验证导出仍保留原中文标题与文案
	setLang("zh-Hans")
	if got := threadExportFileName("", ".md"); got != "mcode-会话.md" {
		t.Fatalf("zh-Hans 默认文件名 = %q，期望 mcode-会话.md", got)
	}
	zhMD := buildThreadExportMarkdown(thread, msgs, exportedAt)
	for _, want := range []string{
		"- 会话 ID：th-en-1",
		"- 更新时间：",
		"- 导出时间：",
		"## 用户",
		"## 助手",
		"<details><summary>工具/推理</summary>",
		"- 附件：未命名附件",
		"## 计划 · 已批准",
		"## 计划 · 已驳回",
	} {
		if !strings.Contains(zhMD, want) {
			t.Fatalf("zh-Hans 导出缺少 %q，实际：\n%s", want, zhMD)
		}
	}
	if got := backgroundTasksTooltipSuffix(); got != "列出 provider 托管的后台任务、回合结束后仍在运行的命令与运行中的子智能体" {
		t.Fatalf("zh-Hans backgroundTasksTooltipSuffix = %q", got)
	}
	if got := usageStaleSuffix(); got != "(数据可能已过期)" {
		t.Fatalf("zh-Hans usageStaleSuffix = %q", got)
	}
	zhOpts, zhSelected := terminalAppOptions("命令提示符")
	if zhSelected != "命令提示符" || len(zhOpts) == 0 || zhOpts[len(zhOpts)-1] != "命令提示符" {
		t.Fatalf("zh-Hans terminalAppOptions = %v, %q", zhOpts, zhSelected)
	}
}
