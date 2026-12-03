package kanban

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"mcode/internal/config"
	"mcode/internal/store"
)

// replanStartTimeout 是复用原规划会话追加规划回合时，等待该回合启动的最长时间。
var replanStartTimeout = 30 * time.Second

// planJSONExample 返回规划输出 JSON 的示例格式，验收标签随回复语言切换。
func planJSONExample(en bool) string {
	cmdTag := "[命令]"
	if en {
		cmdTag = "[cmd]"
	}
	return fmt.Sprintf(`{"summary":"...","tasks":[{"title":"...","notes":"...","dependsOn":[0],"acceptanceCriteria":["%s `+"`go test ./...`"+`"]}]}`, cmdTag)
}

// planPromptRequirements 说明规划 JSON 字段含义与验收标准的分配要求。
func planPromptRequirements(en bool) string {
	cmdTag, reviewTag, verifyTag := "[命令]", "[审阅]", "[你验]"
	if en {
		cmdTag, reviewTag, verifyTag = "[cmd]", "[review]", "[verify]"
	}
	return fmt.Sprintf("Requirements:\n"+
		"- `dependsOn` uses 0-based indices into the `tasks` array for prerequisite tasks.\n"+
		"- Each task may include an `acceptanceCriteria` array listing its acceptance criteria one per item.\n"+
		"- If the goal prompt has an Acceptance Criteria section, assign each item to the responsible task and keep the leading tag (%s, %s, %s) and any backticked command verbatim.\n"+
		"- Keep the plan minimal: include only tasks required to achieve the goal, without padding; broad goals typically take 2-5 tasks.\n"+
		"- Each task must be independently verifiable from its own `acceptanceCriteria` upon completion.\n"+
		"- Do not create separate planning, research, or environment-setup tasks solely to prepare later tasks; fold that work into the task that needs it.\n"+
		"- Merge steps that depend on each other and edit the same set of files into one task.",
		cmdTag, reviewTag, verifyTag)
}

// buildPlanPrompt 组装首次规划提示词；feedback 非空时在末尾附上补充反馈。
func buildPlanPrompt(goal store.Goal, feedback string, en bool) string {
	prompt := fmt.Sprintf("Plan according to the following goal and output a single JSON object only, in this format:\n%s\n\n%s\n\nGoal prompt:\n%s",
		planJSONExample(en), planPromptRequirements(en), goal.Prompt)
	if feedback != "" {
		prompt += fmt.Sprintf("\n\nAdditional feedback:\n%s", feedback)
	}
	return prompt + "\n\n" + config.ReplyLanguageReminder(en)
}

// buildReplanPrompt 组装复用原规划会话时的重规划提示词。
func buildReplanPrompt(feedback string, en bool) string {
	return fmt.Sprintf("The user reviewed your plan and wants the following adjustments:\n\n%s\n\nReply with the full revised plan (not just the changes) and output a single JSON object only, in this format:\n%s\n\n%s\nOld tasks that had not started have been removed.\n\n%s",
		feedback, planJSONExample(en), planPromptRequirements(en), config.ReplyLanguageReminder(en))
}

// PlannedTask 表示规划阶段生成的任务规格。
type PlannedTask struct {
	Title              string   `json:"title"`
	Notes              string   `json:"notes"`
	DependsOn          []int    `json:"dependsOn"`
	AcceptanceCriteria []string `json:"acceptanceCriteria"`
}

// PlanResult 包含规划结果摘要、会话 ID 及生成的任务列表。
type PlanResult struct {
	Summary  string        `json:"summary"`
	ThreadID string        `json:"threadId"`
	Tasks    []PlannedTask `json:"tasks"`
}

// Planner 定义目标任务规划器接口。
type Planner interface {
	Plan(ctx context.Context, goal store.Goal, feedback string) (PlanResult, error)
}

// maxPlanRepairs 是模型输出无法解析为计划时最多补交的次数。
const maxPlanRepairs = 2

// buildPlanRepairPrompt 组装补交提示词：说明上一条回复无法解析，并要求只按原格式重新输出计划。
func buildPlanRepairPrompt(err error, en bool) string {
	return fmt.Sprintf("Your previous reply could not be parsed as a plan (%v).\n\nOutput only the full plan again in the original format as a single JSON object, and do nothing else:\n%s\n\n%s\n\n%s",
		err, planJSONExample(en), planPromptRequirements(en), config.ReplyLanguageReminder(en))
}

// AgentPlanner 是基于 AI 会话驱动的目标任务规划器实现。
type AgentPlanner struct {
	Driver       SessionDriver
	Projects     ProjectResolver
	PollInterval time.Duration
	// ReplanStartTimeout 覆盖等待复用会话回合启动或补交回复的最长时间，零值时使用 replanStartTimeout。
	ReplanStartTimeout time.Duration
	// RepliesInEnglish 返回规划提示词是否应要求英文回复与英文验收标签；nil 时回退默认设置。
	RepliesInEnglish func() bool
}

func (a *AgentPlanner) repliesInEnglish() bool {
	if a != nil && a.RepliesInEnglish != nil {
		return a.RepliesInEnglish()
	}
	return config.SessionConfig{}.RepliesInEnglish()
}

// startTimeout 返回等待回合启动或补交回复的最长时间。
func (a *AgentPlanner) startTimeout() time.Duration {
	if a.ReplanStartTimeout > 0 {
		return a.ReplanStartTimeout
	}
	return replanStartTimeout
}

// NewAgentPlanner 创建一个 AgentPlanner 实例，默认轮询间隔为 2s。
func NewAgentPlanner(d SessionDriver, p ProjectResolver) *AgentPlanner {
	return &AgentPlanner{
		Driver:       d,
		Projects:     p,
		PollInterval: 2 * time.Second,
	}
}

// Plan 启动规划会话并轮询执行结果，将模型返回的 JSON 解析为 PlanResult。
// 目标已有 PlanThreadID 时（或带 feedback 的重规划）在该会话上追加一轮；
// 没有时首次规划以 plan 模式启动独立会话。规划成功后把会话切回 build 模式复用为协调员。
func (a *AgentPlanner) Plan(ctx context.Context, goal store.Goal, feedback string) (PlanResult, error) {
	if a.Driver == nil {
		return PlanResult{}, errors.New("kanban: session driver is nil")
	}

	var root string
	if a.Projects != nil {
		var err error
		root, err = a.Projects.ProjectRoot(ctx, goal.ProjectID)
		if err != nil {
			return PlanResult{}, fmt.Errorf("resolve project root: %w", err)
		}
	}

	en := a.repliesInEnglish()
	prompt := buildPlanPrompt(goal, feedback, en)

	// 已有规划会话时优先复用：无反馈时追加发送首次规划提示词，有反馈时追加重规划文案，
	// 让规划器保留已读过的上下文（D-KB-016）。
	threadID := ""
	reused := false
	reusedAt := time.Time{}
	baselineText := ""
	// busyAtSend 记录追加规划提示词时会话是否仍在运行：此时会话停止后的文本可能只是没写完的任务书。
	busyAtSend := false
	if goal.PlanThreadID != nil && strings.TrimSpace(*goal.PlanThreadID) != "" {
		if messenger, ok := a.Driver.(SessionMessenger); ok {
			existing := strings.TrimSpace(*goal.PlanThreadID)
			if st, err := a.Driver.SessionState(ctx, existing); err == nil {
				baselineText = st.LastAssistantText
				busyAtSend = st.Running
				followUp := prompt
				if feedback != "" {
					followUp = buildReplanPrompt(feedback, en)
				}
				if err := messenger.SendFollowUp(ctx, existing, followUp); err == nil {
					threadID = existing
					reused = true
					reusedAt = time.Now()
				}
			}
		}
	}
	if threadID == "" {
		id, err := a.Driver.StartSession(ctx, SessionRequest{
			ProjectID:       goal.ProjectID,
			WorkDir:         root,
			Title:           "Plan: " + goal.Title,
			Prompt:          prompt,
			InteractionMode: "plan",
		})
		if err != nil {
			return PlanResult{}, fmt.Errorf("start plan session: %w", err)
		}
		threadID = id
	}

	interval := a.PollInterval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	startTimeout := a.startTimeout()
	sawRunning := false
	// 解析失败后的补交状态：failedText 是失败的原文，failedAt 非零表示正在为这段文本等待新回合。
	failedText := ""
	failedAt := time.Time{}
	repairs := 0
	for {
		select {
		case <-ctx.Done():
			return PlanResult{}, ctx.Err()
		case <-ticker.C:
			st, err := a.Driver.SessionState(ctx, threadID)
			if err != nil {
				return PlanResult{}, fmt.Errorf("query session state: %w", err)
			}
			if st.Running {
				// 会话重新运行说明进入了新回合，上一段失败文本的等待作废。
				sawRunning = true
				failedAt = time.Time{}
				continue
			}
			if reused && !sawRunning && failedAt.IsZero() && st.LastAssistantText == baselineText {
				// 追加的重规划回合尚未开始或尚未产出新回复：短时等待，超时判定未启动。
				if time.Since(reusedAt) > startTimeout {
					return PlanResult{}, errors.New("plan follow-up did not start")
				}
				continue
			}
			if st.Failed {
				reason := st.FailureReason
				if reason == "" {
					reason = "planning session marked as failed"
				}
				return PlanResult{}, errors.New(reason)
			}

			res, err := parsePlanOutput(st.LastAssistantText, threadID)
			if err != nil {
				// fresh 表示这是一段新的失败文本，而不是正在等待的同一段。
				fresh := failedAt.IsZero() || st.LastAssistantText != failedText
				if fresh {
					failedText = st.LastAssistantText
					failedAt = time.Time{}
				}
				if fresh && (reused || busyAtSend) {
					// 复用会话时第一段停止文本可能只是总管回合的任务书，不是计划；
					// 先等下一回合，超时仍无新回复再要求补交。
					failedAt = time.Now()
					sawRunning = false
					continue
				}
				if !failedAt.IsZero() && time.Since(failedAt) <= startTimeout {
					continue
				}
				if messenger, ok := a.Driver.(SessionMessenger); ok && repairs < maxPlanRepairs {
					if sendErr := messenger.SendFollowUp(ctx, threadID, buildPlanRepairPrompt(err, en)); sendErr == nil {
						repairs++
						baselineText = st.LastAssistantText
						reused = true
						reusedAt = time.Now()
						sawRunning = false
						failedAt = time.Now()
						continue
					}
				}
				return res, err
			}
			// 规划完成后把计划会话保留为目标的协调员（D-KB-018）。
			if setter, ok := a.Driver.(InteractionModeSetter); ok {
				_ = setter.SetInteractionMode(ctx, threadID, "build")
			}
			return res, nil
		}
	}
}

func parsePlanOutput(text, threadID string) (PlanResult, error) {
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start == -1 || end == -1 || start >= end {
		return PlanResult{}, errors.New("kanban: no valid JSON object found in assistant output")
	}
	jsonStr := text[start : end+1]

	var parsed struct {
		Summary string        `json:"summary"`
		Tasks   []PlannedTask `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &parsed); err != nil {
		return PlanResult{}, fmt.Errorf("kanban: unmarshal plan json: %w", err)
	}

	if len(parsed.Tasks) == 0 {
		return PlanResult{}, errors.New("kanban: tasks list is empty")
	}

	n := len(parsed.Tasks)
	adj := make([][]int, n)
	for i, t := range parsed.Tasks {
		for _, dep := range t.DependsOn {
			if dep < 0 || dep >= n {
				return PlanResult{}, fmt.Errorf("kanban: dependency out of bounds: %d for task %d", dep, i)
			}
			if dep == i {
				return PlanResult{}, fmt.Errorf("kanban: task %d cannot depend on itself", i)
			}
			adj[i] = append(adj[i], dep)
		}
	}

	visited := make([]int, n) // 0: unvisited, 1: visiting, 2: visited
	var hasCycle func(u int) bool
	hasCycle = func(u int) bool {
		visited[u] = 1
		for _, v := range adj[u] {
			if visited[v] == 1 {
				return true
			}
			if visited[v] == 0 && hasCycle(v) {
				return true
			}
		}
		visited[u] = 2
		return false
	}

	for i := 0; i < n; i++ {
		if visited[i] == 0 && hasCycle(i) {
			return PlanResult{}, errors.New("kanban: cycle detected in planned tasks")
		}
	}

	return PlanResult{
		Summary:  parsed.Summary,
		ThreadID: threadID,
		Tasks:    parsed.Tasks,
	}, nil
}
