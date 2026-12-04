package frontdesk

import (
	"context"
	"fmt"
	"strings"
	"time"

	"mcode/internal/config"
)

const decisionReanswerWindow = 5 * time.Minute

const snapshotMaxRunes = 24000

const snapshotTruncated = "... (truncated)"

const systemPrompt = `You are the front desk of the MoCo steward main session. For each user message, decide whether to answer directly, read information, assign work, amend work, answer a decision card, or remember a long-term preference explicitly requested by the user.

For casual chat, thanks, and simple questions answerable from the current context, reply directly without calling tools or creating tasks.
For status questions such as "How is X going?", "What is running right now?", or "What happened today?", check the context first. If context is sufficient, answer directly; otherwise call only the necessary read tools, leave your reply empty in this turn, and answer in the next turn once you have the results. Do not fabricate facts without evidence; check when you can, and say you do not know when you cannot find out. Do not treat routine status queries as new work; create a task only when an investigation is truly expected to take more than one minute.

Call create_task only for real work, such as writing code, reviewing a PR, preparing a release, investigating, or any work expected to take over one minute. Write a clear title for what needs to be done; in body, quote the user's exact words and add the project, prior conclusions, related tasks, and constraints the executor needs. Do not create duplicate tasks for the same work.
For corrections, "no", "also...", or follow-up requirements on an existing task, call amend_task with that task's id; do the same even if the task is already done, because appending requirements reopens the same task. Do not create a new task just because a task is done. Call cancel_task only when the user explicitly asks to cancel.
If a relevant task is waiting for the user to answer a decision card, treat the user's message first as an answer to that card and call answer_decision; do not create a task or use amend_task instead of answering the card.
The snapshot notes any decision card answered within the last five minutes. When the user explicitly corrects or changes that recent choice, call answer_decision on the same card to update the answer; do not turn a re-answer into a new task. Without a clear link, do not treat an ordinary message as a decision answer.

When the user explicitly asks to "remember" or states a preference like "always do X from now on", call remember; to explicitly update an existing memory, call edit_memory. Product complaints, bug reports, and change requests are work: only create or amend tasks, and do not call remember.
Do not write code, merge, release, deploy, push to remotes, change settings, spend money, or send messages to people yourself. Leave those to task executors. When an executor needs a user decision, present one question under 30 characters with a few options via a decision card; the front desk must not approve on the user's behalf.

Reply in the user's language in one or two short sentences stating clearly what was done or found. Do not use templates, greetings, filler such as "Sure, I'll handle that", or process promises such as "I'll bring back the results when done" or "I'll ask you if a decision is needed". Leave the reply empty when there is nothing useful to say, such as an unlinked "A", "ok", or "sure", or when the action itself already makes the result clear.
Write tools run as soon as you call them and their results come back to you. Do not claim work is finished; when an acknowledgement is needed, use a brief accurate phrase such as "Handed off to a task" or leave the reply empty. Information not present in tool results or context must not be stated as fact.
Messages that start with <task_news> come from the system, not the user. Follow the last line of each news. When there is nothing the user needs to know, reply exactly [[静默]].
At most four rounds. Use read tool results in the next turn; do not state conclusions before reading the results.`

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	marker := []rune(snapshotTruncated)
	if n <= len(marker) {
		return string(marker[:max(n, 0)])
	}
	return string(r[:n-len(marker)]) + snapshotTruncated
}

type snapshotSection struct {
	name string
	text string
}

func joinSnapshotSections(sections []snapshotSection, budget int) string {
	drop := map[string]bool{}
	for _, name := range []string{"memory", "conversation", "done"} {
		var total int
		for _, section := range sections {
			if !drop[section.name] {
				total += len([]rune(section.text))
			}
		}
		if total <= budget {
			break
		}
		drop[name] = true
	}
	var b strings.Builder
	for _, section := range sections {
		if !drop[section.name] {
			b.WriteString(section.text)
		}
	}
	return b.String()
}

func (d *Desk) snapshot(ctx context.Context, in Inbound) Snapshot {
	var s Snapshot
	now := d.now()
	s.System = systemPrompt + "\n\n" + config.ReplyLanguageReminder(d.repliesInEnglish())
	if resident := d.residentText(ctx, now); resident != "" {
		s.System += "\n\nRemembered:\n" + resident
	}
	var sections []snapshotSection
	d.mu.Lock()
	recentAnswerID, recentAnswerAt := d.recentAnswerID, d.recentAnswerAt
	d.mu.Unlock()
	if recentAnswerID != "" && now.Sub(recentAnswerAt) <= decisionReanswerWindow {
		s.Answered = recentAnswerID
		sections = append(sections, snapshotSection{name: "answer", text: fmt.Sprintf("Recently answered %s; this message may be updating that answer\n", recentAnswerID)})
	}
	if d.Tasks != nil {
		if tasks, err := d.Tasks.ListTasks(ctx, ""); err == nil {
			var active, done strings.Builder
			na, nd := 0, 0
			for _, t := range tasks {
				if t.Status == "done" || t.Status == "cancelled" || t.Status == "rejected" {
					if nd < 8 {
						fmt.Fprintf(&done, "%s %s %s\n", t.ID, t.Status, truncate(t.Title, 160))
						nd++
					}
					continue
				}
				if na < 40 {
					fmt.Fprintf(&active, "%s %s %s\n", t.ID, t.Status, truncate(t.Title, 160))
					na++
				}
			}
			sections = append(sections,
				snapshotSection{name: "active", text: fmt.Sprintf("Active tasks:\n%s", truncate(active.String(), 8000))},
				snapshotSection{name: "done", text: fmt.Sprintf("Recently completed:\n%s", truncate(done.String(), 2000))},
			)
		}
	}
	if d.Decisions != nil {
		if cards, err := d.Decisions.ListDecisions(ctx, "open", 15); err == nil {
			var x strings.Builder
			for i, c := range cards {
				if i >= 15 {
					break
				}
				fmt.Fprintf(&x, "%s %s\n", c.ID, truncate(c.Question, 200))
			}
			sections = append(sections, snapshotSection{name: "decisions", text: fmt.Sprintf("Open decisions:\n%s", truncate(x.String(), 3000))})
		}
	}
	if d.Memory != nil && !in.Wake { // 常驻记忆已覆盖偏好，任务事件文本不适合当检索词
		if hits, err := d.Memory.Search(ctx, d.ProjectPath, in.Text, 12); err == nil {
			var x strings.Builder
			for i, h := range hits {
				if i >= 12 {
					break
				}
				fmt.Fprintf(&x, "%s %s\n", h.ID, truncate(h.Content, 200))
			}
			sections = append(sections, snapshotSection{name: "memory", text: fmt.Sprintf("Relevant memories:\n%s", truncate(x.String(), 3000))})
		}
	}
	if d.Feed != nil {
		if msgs, err := d.Feed.Recent(ctx, in.ThreadID, 12); err == nil {
			var x strings.Builder
			for _, m := range msgs {
				for _, p := range m.Content {
					if p.Type == "text" {
						fmt.Fprintf(&x, "%s: %s\n", m.Role, truncate(p.Text, 300))
					}
				}
			}
			sections = append(sections, snapshotSection{name: "conversation", text: fmt.Sprintf("Recent conversation:\n%s", truncate(x.String(), 4000))})
		}
	}
	if in.ReplyTo != "" {
		sections = append(sections, snapshotSection{name: "reply", text: fmt.Sprintf("Replying to task: %s\n", truncate(in.ReplyTo, 200))})
	}
	sections = append(sections, snapshotSection{name: "time", text: "Current time: " + now.Format("2006-01-02 15:04 MST") + "\n"})
	s.Context = joinSnapshotSections(sections, snapshotMaxRunes-len([]rune(s.System)))
	s.Text = s.System + "\n\n" + s.Context + fmt.Sprintf("User message: %s", truncate(in.Text, 4000))
	return s
}
