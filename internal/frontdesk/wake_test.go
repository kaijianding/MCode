package frontdesk

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"mcode/internal/agent/llm"
	"mcode/internal/store"
)

// wakeClient 记录收到的用户文本，每次调用后通过 called 通知。
type wakeClient struct {
	mu     sync.Mutex
	texts  []string
	reply  string
	err    error
	called chan struct{}
}

func newWakeClient(reply string, err error) *wakeClient {
	return &wakeClient{reply: reply, err: err, called: make(chan struct{}, 8)}
}

func (c *wakeClient) Stream(_ context.Context, r llm.Request, cb func(llm.Delta)) (*llm.Response, error) {
	c.mu.Lock()
	c.texts = append(c.texts, r.Messages[0].Content[0].Text)
	c.mu.Unlock()
	c.called <- struct{}{}
	if c.err != nil {
		return nil, c.err
	}
	cb(llm.Delta{Type: "text", Text: c.reply})
	return response(), nil
}

func (c *wakeClient) seen() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.texts...)
}

// waitWoken 等到模型被调用，再等队列处理完。
func waitWoken(t *testing.T, d *Desk, c *wakeClient) {
	t.Helper()
	select {
	case <-c.called:
	case <-time.After(5 * time.Second):
		t.Fatal("等待唤醒超时")
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		d.mu.Lock()
		idle := !d.running
		d.mu.Unlock()
		if idle {
			return
		}
	}
	t.Fatal("等待队列处理完超时")
}

func TestWakeBatchesNews(t *testing.T) {
	f := &fake{}
	c := newWakeClient("[[静默]]", nil)
	d := &Desk{Client: c, Feed: f, WakeDelay: 50 * time.Millisecond}
	d.Wake("feed", "新闻一")
	d.Wake("feed", "新闻二")
	waitWoken(t, d, c)
	texts := c.seen()
	if len(texts) != 1 || !strings.Contains(texts[0], "新闻一") || !strings.Contains(texts[0], "新闻二") {
		t.Fatalf("应只调用一次并带上两条新闻：%q", texts)
	}
}

func TestWakeSkipsFallback(t *testing.T) {
	for _, tc := range []struct {
		name   string
		client llm.Client
	}{
		{"模型失败", &scripted{err: errors.New("模型失败")}},
		{"轮数耗尽", &scripted{replies: []*llm.Response{response(call("list_tasks", `{}`)), response(call("list_tasks", `{}`)), response(call("list_tasks", `{}`)), response(call("list_tasks", `{}`))}, texts: []string{"", "", "", ""}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fake{}
			d := Desk{Client: tc.client, Feed: f, Tasks: f}
			err := d.HandleMessage(context.Background(), Inbound{ThreadID: "feed", Text: "新闻", Wake: true})
			if err == nil {
				t.Fatal("唤醒失败应返回错误")
			}
			for _, e := range f.events {
				if strings.HasPrefix(e, "create:") || strings.HasPrefix(e, "amend:") {
					t.Fatalf("唤醒失败不应回退成任务：%v", f.events)
				}
			}
		})
	}
	t.Run("入队失败不打扰用户", func(t *testing.T) {
		f := &fake{}
		c := newWakeClient("", errors.New("模型失败"))
		d := &Desk{Client: c, Feed: f, Tasks: f, WakeDelay: time.Millisecond}
		d.Wake("feed", "新闻")
		waitWoken(t, d, c)
		for _, e := range f.events {
			if strings.HasPrefix(e, "reply:") || strings.HasPrefix(e, "create:") {
				t.Fatalf("唤醒失败不应写入回复或任务：%v", f.events)
			}
		}
	})
}

func TestWakeSilentReplyNotStored(t *testing.T) {
	f := &fake{}
	c := newWakeClient(" [[静默]] ", nil)
	d := &Desk{Client: c, Feed: f, WakeDelay: time.Millisecond}
	d.Wake("feed", "新闻")
	waitWoken(t, d, c)
	if len(f.events) != 0 {
		t.Fatalf("静默回复不应写入：%v", f.events)
	}
}

func TestWriteToolResultReturnsToModel(t *testing.T) {
	f := &fake{}
	s := &scripted{replies: []*llm.Response{response(call("create_task", `{"title":"工作"}`)), response()}, texts: []string{"丢弃", "已交给任务"}}
	d := Desk{Client: s, Feed: f, Tasks: f}
	if err := d.loop(context.Background(), Inbound{Text: "原话"}, Snapshot{}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.events, []string{"create:工作:owner", "reply:已交给任务"}) {
		t.Fatalf("写工具应在第 1 轮执行一次：%v", f.events)
	}
	if len(s.requests) != 2 {
		t.Fatalf("请求次数：%d", len(s.requests))
	}
	want, _ := json.Marshal(store.Task{ID: "t"})
	msg := s.requests[1].Messages[2]
	if msg.Role != "tool" || msg.IsError || msg.Content[0].Text != string(want) || strings.Contains(msg.Content[0].Text, "not executed yet") {
		t.Fatalf("工具结果：%+v", msg)
	}
}
