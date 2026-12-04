package frontdesk

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"mcode/internal/agent/llm"
)

// roundTimeout 是单轮模型调用的超时。
var roundTimeout = 90 * time.Second

func (d *Desk) toolbox(in Inbound) *Toolbox {
	if d.Tools != nil {
		return d.Tools
	}
	return newToolbox(d, in)
}
func (d *Desk) stream(ctx context.Context, req llm.Request) (*llm.Response, string, error) {
	var text strings.Builder
	resp, err := d.Client.Stream(ctx, req, func(delta llm.Delta) {
		if delta.Type != "reasoning" {
			text.WriteString(delta.Text)
		}
	})
	return resp, text.String(), err
}
func result(call llm.ToolCall, value any, err error) llm.Message {
	var s string
	if err != nil {
		s = err.Error()
	} else if b, e := json.Marshal(value); e == nil {
		s = string(b)
	} else {
		s = e.Error()
		err = e
	}
	if runes := []rune(s); len(runes) > 8000 {
		marker := snapshotTruncated
		keep := 8000 - len([]rune(marker))
		if keep < 0 {
			keep = 0
		}
		s = string(runes[:keep]) + marker
	}
	return llm.Message{Role: "tool", ToolCallID: call.ID, IsError: err != nil, Content: []llm.Part{{Type: "text", Text: s}}}
}
func (d *Desk) loop(ctx context.Context, in Inbound, snap Snapshot) error {
	if d.Client == nil {
		return d.fallback(ctx, in, snap)
	}
	tools := d.toolbox(in)
	parts := []llm.Part{{Type: "text", Text: snap.Context}, {Type: "text", Text: in.Text}}
	if len(in.Images) > 4 {
		parts = append(parts, in.Images[:4]...)
	} else {
		parts = append(parts, in.Images...)
	}
	req := llm.Request{Model: d.Model, System: snap.System, Messages: []llm.Message{{Role: "user", Content: parts}}, Tools: tools.Specs()}
	rounds := d.MaxRounds
	if rounds <= 0 || rounds > 4 {
		rounds = 4
	}
	created, wrote := false, false
	var writeErr error
	for i := 0; i < rounds; i++ {
		roundCtx, cancel := context.WithTimeout(ctx, roundTimeout)
		resp, text, err := d.stream(roundCtx, req)
		cancel()
		if err != nil || resp == nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, context.DeadlineExceeded) && !errors.Is(roundCtx.Err(), context.DeadlineExceeded) {
				return err
			}
			if err == nil {
				err = fmt.Errorf("模型返回空响应")
			}
			log.Printf("frontdesk: 模型失败：%v", err)
			if in.Wake {
				return fmt.Errorf("%w: %w", errModelUnavailable, err) // 回退会把事件当成任务创建
			}
			return d.fallback(ctx, in, snap, fmt.Errorf("%w: %w", errModelUnavailable, err))
		}
		if len(resp.Message.ToolCalls) == 0 {
			text = strings.TrimSpace(text)
			if text != "" && text != silentReply {
				if d.Feed == nil {
					return fmt.Errorf("frontdesk: 回复存储不可用")
				}
				return d.Feed.AppendAssistant(ctx, in.ThreadID, KindStewardReply, text)
			}
			if text == "" {
				if created {
					d.reply(ctx, in.ThreadID, createdTaskReply)
				} else if !wrote {
					return writeErr // 写入全部失败且模型没有说明时，把错误交给调用方
				}
			}
			return nil
		}
		history := resp.Message
		history.ToolCalls = append([]llm.ToolCall(nil), resp.Message.ToolCalls...)
		for j := range history.ToolCalls {
			var obj map[string]json.RawMessage
			if json.Unmarshal(history.ToolCalls[j].Arguments, &obj) != nil || obj == nil {
				history.ToolCalls[j].Arguments = json.RawMessage(`{}`)
			}
		}
		req.Messages = append(req.Messages, history)
		for _, call := range resp.Message.ToolCalls {
			tool, ok := tools.Get(call.Name)
			if !ok {
				req.Messages = append(req.Messages, result(call, nil, fmt.Errorf("unknown tool: %s", call.Name)))
				continue
			}
			if _, err := validate(tool, call.Arguments); err != nil {
				req.Messages = append(req.Messages, result(call, nil, err))
				continue
			}
			v, err := tool.Run(ctx, call.Arguments)
			if tool.Write {
				if err != nil {
					log.Printf("frontdesk: 写工具 %s 失败：%v", call.Name, err)
					writeErr = cmp.Or(writeErr, err)
				} else {
					wrote = true
					created = created || call.Name == "create_task"
				}
			}
			req.Messages = append(req.Messages, result(call, v, err))
		}
	}
	log.Printf("frontdesk: 达到最大轮数 %d", rounds)
	if wrote {
		return nil // 写工具已经执行，回退会重复创建任务
	}
	if in.Wake {
		return fmt.Errorf("达到最大轮数 %d", rounds)
	}
	return d.fallback(ctx, in, snap, fmt.Errorf("达到最大轮数 %d", rounds))
}
