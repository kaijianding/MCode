package frontdesk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"mcode/internal/agent/llm"
	"mcode/internal/store"
)

// Tool 定义一个前台工具。
type Tool struct {
	Name, Description string
	Parameters        json.RawMessage
	Write             bool
	Run               func(context.Context, json.RawMessage) (any, error)
}

// Toolbox 保存前台工具集合。
type Toolbox struct{ tools map[string]Tool }

// NewToolbox 创建与前台服务绑定的工具集合。
func NewToolbox(d *Desk) *Toolbox {
	return newToolbox(d, Inbound{})
}

func newToolbox(d *Desk, in Inbound) *Toolbox {
	t := &Toolbox{tools: map[string]Tool{}}
	add := func(name, description string, write bool, required []string, optional []string, run func(context.Context, map[string]string) (any, error)) {
		props := map[string]any{}
		for _, k := range append(append([]string{}, required...), optional...) {
			props[k] = map[string]string{"type": "string"}
		}
		schema, _ := json.Marshal(map[string]any{"type": "object", "properties": props, "required": required})
		tool := Tool{Name: name, Description: description, Write: write, Parameters: schema}
		tool.Run = func(ctx context.Context, raw json.RawMessage) (any, error) {
			a, err := validate(tool, raw)
			if err != nil {
				return nil, err
			}
			return run(ctx, a)
		}
		t.tools[name] = tool
	}
	add("get_status", "Check task status", false, nil, nil, func(c context.Context, a map[string]string) (any, error) {
		tasks, err := d.Tasks.ListTasks(c, "")
		return compactTasks(tasks), err
	})
	add("list_tasks", "List tasks", false, nil, []string{"project_id"}, func(c context.Context, a map[string]string) (any, error) {
		tasks, err := d.Tasks.ListTasks(c, a["project_id"])
		return compactTasks(tasks), err
	})
	add("get_task", "Get task details", false, []string{"task_id"}, nil, func(c context.Context, a map[string]string) (any, error) {
		return d.Tasks.GetTask(c, a["task_id"])
	})
	add("list_decisions", "List open decision cards", false, nil, nil, func(c context.Context, a map[string]string) (any, error) {
		return d.Decisions.ListDecisions(c, "open", 15)
	})
	add("read_conversation", "Read conversation messages", false, []string{"thread_id"}, nil, func(c context.Context, a map[string]string) (any, error) {
		return d.Feed.Recent(c, a["thread_id"], 12)
	})
	add("read_memory", "Read a memory", false, []string{"id"}, nil, func(c context.Context, a map[string]string) (any, error) {
		return d.Memory.Get(c, d.ProjectPath, a["id"])
	})
	add("search", "Search memories", false, []string{"query"}, nil, func(c context.Context, a map[string]string) (any, error) {
		return d.Memory.Search(c, d.ProjectPath, a["query"], 12)
	})
	add("list_projects", "List projects", false, nil, nil, func(c context.Context, a map[string]string) (any, error) {
		return d.Projects.List(c)
	})
	add("create_task", "Create a task", true, []string{"title"}, []string{"body", "project_id", "priority", "provider", "model"}, func(c context.Context, a map[string]string) (any, error) {
		return d.Tasks.CreateTask(c, CreateTaskInput{Title: a["title"], Body: a["body"], ProjectID: a["project_id"], Priority: a["priority"], Provider: a["provider"], Model: a["model"], Origin: "owner", SourceMessageID: in.MessageID})
	})
	if d.Automations != nil {
		add("create_automation", "Create a scheduled automation that runs independently on a cadence and posts results back to the steward session. schedule format: interval:<seconds>, daily:HH:mm, weekdays:HH:mm, weekly:<weekday 0-6, 0=Sunday>,HH:mm, or cron:<expr>. check is an optional read-only command; exit code 0 runs the automation and non-zero skips the run.", true, []string{"project_id", "name", "prompt", "schedule"}, []string{"check"}, func(c context.Context, a map[string]string) (any, error) {
			return d.Automations.CreateAutomation(c, AutomationInput{ProjectID: a["project_id"], Name: a["name"], Prompt: a["prompt"], Schedule: a["schedule"], Check: a["check"]})
		})
	}
	add("amend_task", "Append a follow-up message to a task", true, []string{"task_id", "text"}, nil, func(c context.Context, a map[string]string) (any, error) {
		return nil, d.Tasks.AmendTask(c, a["task_id"], a["text"], in.MessageID)
	})
	add("cancel_task", "Cancel a task", true, []string{"task_id"}, nil, func(c context.Context, a map[string]string) (any, error) {
		return nil, d.Tasks.CancelTask(c, a["task_id"])
	})
	add("set_priority", "Set task priority", true, []string{"task_id", "priority"}, nil, func(c context.Context, a map[string]string) (any, error) {
		return nil, d.Tasks.SetPriority(c, a["task_id"], a["priority"])
	})
	add("reassign_task", "Change task provider and model", true, []string{"task_id", "provider", "model"}, nil, func(c context.Context, a map[string]string) (any, error) {
		task, err := d.Tasks.GetTask(c, a["task_id"])
		if err != nil {
			return nil, err
		}
		if task.Status != "todo" && task.Status != "waiting" {
			return nil, errors.New("can only reassign todo or waiting tasks")
		}
		return nil, d.Tasks.ReassignTask(c, a["task_id"], a["provider"], a["model"])
	})
	memory := func(edit bool) func(context.Context, map[string]string) (any, error) {
		return func(c context.Context, a map[string]string) (any, error) {
			req := ProposeRequest{ProjectPath: d.ProjectPath, Content: a["content"], UserRequested: true}
			if edit {
				req.TargetMemoryID = a["id"]
			}
			res, err := d.Memory.Propose(c, req)
			if err == nil {
				d.residentCache().invalidate()
			}
			return res, err
		}
	}
	add("remember", "Remember a user preference or instruction", true, []string{"content"}, nil, memory(false))
	add("edit_memory", "Edit an existing memory", true, []string{"id", "content"}, nil, memory(true))
	add("answer_decision", "Answer a decision card", true, []string{"id", "answer"}, nil, func(c context.Context, a map[string]string) (any, error) {
		return nil, d.answerDecision(c, a["id"], a["answer"], "frontdesk")
	})
	return t
}

type compactTask struct {
	ID        string    `json:"id"`
	Status    string    `json:"status"`
	Title     string    `json:"title"`
	UpdatedAt time.Time `json:"updated_at"`
}

func compactTasks(tasks []store.Task) []compactTask {
	if tasks == nil {
		return nil
	}
	tasks = append([]store.Task(nil), tasks...)
	sort.SliceStable(tasks, func(i, j int) bool { return tasks[i].UpdatedAt.After(tasks[j].UpdatedAt) })
	if len(tasks) > 40 {
		tasks = tasks[:40]
	}
	out := make([]compactTask, 0, len(tasks))
	for _, task := range tasks {
		out = append(out, compactTask{ID: task.ID, Status: task.Status, Title: task.Title, UpdatedAt: task.UpdatedAt})
	}
	return out
}

// Specs 返回按名称排序的模型工具定义。
func (t *Toolbox) Specs() []llm.ToolSpec {
	if t == nil {
		return nil
	}
	names := make([]string, 0, len(t.tools))
	for n := range t.tools {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]llm.ToolSpec, 0, len(names))
	for _, n := range names {
		x := t.tools[n]
		out = append(out, llm.ToolSpec{Name: x.Name, Description: x.Description, Parameters: x.Parameters})
	}
	return out
}

// Get 按名称查找工具。
func (t *Toolbox) Get(name string) (Tool, bool) {
	if t == nil {
		return Tool{}, false
	}
	v, ok := t.tools[name]
	return v, ok
}

// ErrInvalidArguments 表示工具参数无效。
var ErrInvalidArguments = errors.New("invalid tool arguments")

func validate(t Tool, raw json.RawMessage) (map[string]string, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return nil, fmt.Errorf("%w: expected a JSON object", ErrInvalidArguments)
	}
	var schema struct {
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(t.Parameters, &schema); err != nil {
		return nil, fmt.Errorf("%w: invalid schema", ErrInvalidArguments)
	}
	args := map[string]string{}
	for k, v := range obj {
		if _, ok := schema.Properties[k]; !ok {
			continue
		}
		var s string
		if err := json.Unmarshal(v, &s); err != nil || string(v) == "null" {
			return nil, fmt.Errorf("%w: %s must be a string", ErrInvalidArguments, k)
		}
		args[k] = s
	}
	for _, k := range schema.Required {
		if strings.TrimSpace(args[k]) == "" {
			if t.Name == "answer_decision" && k == "answer" {
				return nil, errors.New("answer is required")
			}
			return nil, fmt.Errorf("%w: missing %s", ErrInvalidArguments, k)
		}
	}
	return args, nil
}
