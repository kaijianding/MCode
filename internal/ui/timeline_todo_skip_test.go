package mcodeui

import "testing"

// TestTodoParseSkipsNonTodoMessages 验证指纹计算会跳过非待办消息且不写入缓存，
// 同时真实待办工具消息仍能正常解析。
func TestTodoParseSkipsNonTodoMessages(t *testing.T) {
	toolParseCacheReset()

	nonTodo := []Message{
		{
			ID:        "asst-1",
			Role:      "assistant",
			Kind:      "text",
			Text:      `普通助手正文 {"todos":[{"content":"正文示例","status":"pending"}]}`,
			TurnIndex: 1,
		},
		{
			ID:        "reason-1",
			Role:      "assistant",
			Kind:      "reasoning",
			Text:      "思考内容",
			TurnIndex: 1,
		},
		{
			ID:        "user-1",
			Role:      "user",
			Kind:      "text",
			Text:      "继续检查",
			TurnIndex: 1,
		},
		{
			ID:        "tool-bash",
			Role:      "tool",
			Kind:      "command",
			ToolName:  "bash",
			ToolInput: `{"command":"ls -la"}`,
			Text:      "bash {\"command\":\"ls -la\"}\ntotal 0\nexit code: 0",
			TurnIndex: 1,
		},
		{
			ID:        "tool-read",
			Role:      "tool",
			Kind:      "tool",
			ToolName:  "read_file",
			ToolInput: `{"file_path":"internal/ui/model.go"}`,
			Text:      "package mcodeui",
			TurnIndex: 1,
		},
		{
			ID:        "tool-legacy-bash",
			Role:      "tool",
			Text:      "bash {\"command\":\"pwd\"}\n/tmp",
			TurnIndex: 1,
		},
	}
	for _, m := range nonTodo {
		fp := makeMessageFingerprint(m)
		if fp.todoInput != "" {
			t.Fatalf("非待办消息 %q 不应记录 todoInput: %q", m.ID, fp.todoInput)
		}
	}
	if n := toolParseCacheLen(); n != 0 {
		t.Fatalf("非待办消息不应写入 toolParseCache，实际条目数 %d", n)
	}

	todoMsg := Message{
		ID:        "todo-1",
		Role:      "tool",
		Kind:      "tool",
		ToolName:  "TodoWrite",
		ToolInput: `{"todos":[{"content":"写测试","status":"in_progress"}]}`,
		Text:      `TodoWrite {"todos":[{"content":"写测试","status":"in_progress"}]}`,
		TurnIndex: 1,
	}
	fp := makeMessageFingerprint(todoMsg)
	if fp.todoInput != todoMsg.ToolInput {
		t.Fatalf("待办消息指纹未记录 todoInput: got %q want %q", fp.todoInput, todoMsg.ToolInput)
	}
	items, ok := todoItemsFromMessage(todoMsg)
	if !ok || len(items) != 1 || items[0].Text != "写测试" || items[0].Status != "in_progress" {
		t.Fatalf("待办消息应正常解析，实际 ok=%v items=%+v", ok, items)
	}
}
