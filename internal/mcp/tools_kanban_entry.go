package mcp

// kanbanEntryToolName 为普通会话唯一的看板入口工具名。
const kanbanEntryToolName = "kanban"

// kanbanToolNamePrefix 为内部类型化看板工具的名字前缀。
const kanbanToolNamePrefix = "kanban_"

// kanbanFamily 是看板入口族：普通会话只看到 `kanban`，看板线程按角色看类型化工具。
var kanbanFamily = &toolFamily{
	entry:       kanbanEntryToolName,
	prefix:      kanbanToolNamePrefix,
	capability:  CapKanban,
	description: "Kanban entry point: perform all kanban reads and updates through this tool instead of looking for separate tools. Call action=help first to list available actions and their parameters, then call the target action with action and args.",
	overview:    "Kanban entry point: call action=help to inspect actions, then call with action and args.",
}
