package openartifact

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"mcode/internal/procattr"
)

type fakeHost struct {
	mu           sync.Mutex
	wakeErr      error
	wakeCalls    []wakeCall
	openResult   bool
	openCalls    []openCall
	wakeBlockCh  chan struct{}
	openBlockCh  chan struct{}
	failWakeText string
	// handoverSession 非空时，文本含 "handover" 的消息被宿主改交给该新会话。
	handoverSession string
	externalURLs    []string
}

type wakeCall struct {
	threadID      string
	text          string
	artifactID    string
	artifactTitle string
}

type openCall struct {
	threadID string
	url      string
}

func (h *fakeHost) DeliverWake(req WakeRequest) (string, error) {
	if h.wakeBlockCh != nil {
		<-h.wakeBlockCh
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.wakeCalls = append(h.wakeCalls, wakeCall{threadID: req.ThreadID, text: req.Text, artifactID: req.ArtifactID, artifactTitle: req.ArtifactTitle})
	if h.failWakeText != "" && strings.Contains(req.Text, h.failWakeText) {
		return "", errors.New("deliver failed")
	}
	if h.handoverSession != "" && strings.Contains(req.Text, "handover") {
		return h.handoverSession, nil
	}
	return "", h.wakeErr
}

func (h *fakeHost) OpenURL(threadID, url string) bool {
	if h.openBlockCh != nil {
		<-h.openBlockCh
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.openCalls = append(h.openCalls, openCall{threadID: threadID, url: url})
	return h.openResult
}

func (h *fakeHost) OpenExternal(url string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.externalURLs = append(h.externalURLs, url)
	return true
}

func newHelperBridge(t *testing.T, mode string, host Host, extraEnv ...string) (*Bridge, *[]string, *sync.Mutex) {
	t.Helper()
	var logMu sync.Mutex
	var logs []string

	b := New(Options{
		Host: host,
		Logf: func(format string, args ...any) {
			logMu.Lock()
			logs = append(logs, fmt.Sprintf(format, args...))
			logMu.Unlock()
		},
	})
	b.cmdFactory = func(ctx context.Context) (*exec.Cmd, error) {
		cmd := procattr.TerminateOnCancel(procattr.HideWindow(exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHelperProcess$")))
		env := append(os.Environ(), "GO_WANT_OPENARTIFACT_HELPER=1", "OPENARTIFACT_HELPER_MODE="+mode)
		env = append(env, extraEnv...)
		cmd.Env = env
		return cmd, nil
	}
	return b, &logs, &logMu
}

func TestBridgeHelloCapsAndSkillAndListTools(t *testing.T) {
	host := &fakeHost{openResult: true}
	b, logs, logMu := newHelperBridge(t, "basic", host)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.Start(ctx); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	defer func() { _ = b.Close() }()

	if !b.Ready() {
		t.Fatal("Start 后 Ready() 应为 true")
	}

	tools, err := b.ListTools(ctx)
	if err != nil {
		t.Fatalf("ListTools 失败: %v", err)
	}
	if len(tools) != 3 || tools[0].Name != "Artifact" || tools[1].Name != "ArtifactData" || tools[2].Name != "ArtifactComments" {
		t.Fatalf("ListTools 返回异常: %+v", tools)
	}

	skill, err := b.Skill(ctx)
	if err != nil {
		t.Fatalf("Skill 失败: %v", err)
	}
	if skill != "mcode-entry-skill" {
		t.Fatalf("Skill 返回 %q，期望 %q", skill, "mcode-entry-skill")
	}

	if err := b.Close(); err != nil {
		t.Fatalf("Close 失败: %v", err)
	}
	if b.Ready() {
		t.Fatal("Close 后 Ready() 应为 false")
	}

	logMu.Lock()
	joined := strings.Join(*logs, "\n")
	logMu.Unlock()
	if !strings.Contains(joined, "helper-stderr-ready") {
		t.Fatalf("未收到子进程 stderr 日志，日志内容: %q", joined)
	}
}

func TestBridgeCallToolAttachAndCaller(t *testing.T) {
	host := &fakeHost{openResult: true}
	b, _, _ := newHelperBridge(t, "attach-and-call", host)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.Start(ctx); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	defer func() { _ = b.Close() }()

	res1, err := b.CallTool(ctx, "thread-1", "/tmp/proj", "Artifact", json.RawMessage(`{"action":"quickstart"}`))
	if err != nil {
		t.Fatalf("首次 CallTool 失败: %v", err)
	}
	if !strings.Contains(string(res1), `"attachCount":1`) {
		t.Fatalf("首次 CallTool 应先触发一次 session.attach，返回: %s", res1)
	}

	res2, err := b.CallTool(ctx, "thread-1", "/tmp/proj", "Artifact", json.RawMessage(`{"action":"list"}`))
	if err != nil {
		t.Fatalf("第二次 CallTool 失败: %v", err)
	}
	if !strings.Contains(string(res2), `"attachCount":1`) {
		t.Fatalf("同一会话第二次 CallTool 不应重复 attach，返回: %s", res2)
	}

	if err := b.SessionStatus(ctx, "thread-1", "running"); err != nil {
		t.Fatalf("SessionStatus 失败: %v", err)
	}
	if err := b.Detach(ctx, "thread-1"); err != nil {
		t.Fatalf("Detach 失败: %v", err)
	}

	res3, err := b.CallTool(ctx, "thread-1", "/tmp/proj", "Artifact", json.RawMessage(`{"action":"read"}`))
	if err != nil {
		t.Fatalf("Detach 后再次 CallTool 失败: %v", err)
	}
	if !strings.Contains(string(res3), `"attachCount":2`) {
		t.Fatalf("Detach 后再次 CallTool 应重新 attach，返回: %s", res3)
	}
}

func TestBridgeWakeDeliver(t *testing.T) {
	host := &fakeHost{failWakeText: "should-fail"}
	b, _, _ := newHelperBridge(t, "wake-deliver", host)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.Start(ctx); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	defer func() { _ = b.Close() }()

	raw, err := b.CallTool(ctx, "thread-1", "/tmp/proj", "Artifact", json.RawMessage(`{"action":"trigger_wake"}`))
	if err != nil {
		t.Fatalf("CallTool 失败: %v", err)
	}
	var got struct {
		OKStatus   string `json:"okStatus"`
		FailStatus string `json:"failStatus"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("解析结果失败: %v", err)
	}
	if got.OKStatus != "queued" {
		t.Fatalf("成功投递状态 = %q，期望 queued", got.OKStatus)
	}
	if got.FailStatus != "failed" {
		t.Fatalf("失败投递状态 = %q，期望 failed", got.FailStatus)
	}

	host.mu.Lock()
	defer host.mu.Unlock()
	if len(host.wakeCalls) != 2 {
		t.Fatalf("DeliverWake 调用次数 = %d，期望 2", len(host.wakeCalls))
	}
	const wantFence = "<<<UNTRUSTED-DATA-nonce123>>>\n请检查页面\n<<<END-UNTRUSTED-DATA-nonce123>>>"
	if host.wakeCalls[0].threadID != "thread-1" || host.wakeCalls[0].text != wantFence {
		t.Fatalf("DeliverWake 参数被改动: %+v", host.wakeCalls[0])
	}
}

func TestBridgeWakeDeliverArtifactAndHandover(t *testing.T) {
	host := &fakeHost{handoverSession: "thread-new", failWakeText: "should-fail"}
	b, _, _ := newHelperBridge(t, "wake-deliver", host)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.Start(ctx); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	defer func() { _ = b.Close() }()

	raw, err := b.CallTool(ctx, "thread-1", "/tmp/proj", "Artifact", json.RawMessage(`{"action":"trigger_wake_handover"}`))
	if err != nil {
		t.Fatalf("CallTool 失败: %v", err)
	}
	var got struct {
		Plain, Handover, Failed map[string]any
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("解析结果失败: %v", err)
	}
	if got.Plain["status"] != "queued" || got.Plain["session"] != nil {
		t.Fatalf("普通投递应只回 queued，不带 session: %v", got.Plain)
	}
	if got.Handover["status"] != "queued" || got.Handover["session"] != "thread-new" {
		t.Fatalf("转交应回 queued 与新 session: %v", got.Handover)
	}
	if got.Failed["status"] != "failed" || got.Failed["session"] != nil {
		t.Fatalf("出错应回 failed 且不带 session: %v", got.Failed)
	}

	host.mu.Lock()
	defer host.mu.Unlock()
	if len(host.wakeCalls) != 3 {
		t.Fatalf("DeliverWake 调用次数 = %d，期望 3", len(host.wakeCalls))
	}
	if c := host.wakeCalls[0]; c.artifactID != "a1" || c.artifactTitle != "季度报告" {
		t.Fatalf("应带上作品 id 与标题: %+v", c)
	}
}

func TestBridgeHostOpenAndUnknownMethod(t *testing.T) {
	host := &fakeHost{openResult: true}
	b, _, _ := newHelperBridge(t, "host-open", host)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.Start(ctx); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	defer func() { _ = b.Close() }()

	raw, err := b.CallTool(ctx, "thread-9", "/tmp/proj", "Artifact", json.RawMessage(`{"action":"publish"}`))
	if err != nil {
		t.Fatalf("CallTool 失败: %v", err)
	}
	var got struct {
		Opened      bool   `json:"opened"`
		UnknownCode int    `json:"unknownCode"`
		UnknownData string `json:"unknownData"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("解析结果失败: %v", err)
	}
	if !got.Opened {
		t.Fatal("host.open 应返回 opened=true")
	}
	if got.UnknownCode != -32601 || got.UnknownData != "method_not_found" {
		t.Fatalf("未知方法错误不符合 JSON-RPC 规范: %+v", got)
	}

	host.mu.Lock()
	defer host.mu.Unlock()
	if len(host.openCalls) != 1 || host.openCalls[0].threadID != "thread-9" || host.openCalls[0].url != "http://127.0.0.1:4800/a/art-1" {
		t.Fatalf("OpenURL 调用参数异常: %+v", host.openCalls)
	}
}

func TestBridgeReattachedInboxAndReturn(t *testing.T) {
	host := &fakeHost{failWakeText: "return-me"}
	b, _, _ := newHelperBridge(t, "reattached", host)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.Start(ctx); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	defer func() { _ = b.Close() }()

	raw, err := b.CallTool(ctx, "thread-1", "/tmp/proj", "Artifact", json.RawMessage(`{"action":"verify_return"}`))
	if err != nil {
		t.Fatalf("CallTool 失败: %v", err)
	}
	var got struct {
		ReturnedCount int      `json:"returnedCount"`
		ReturnedTexts []string `json:"returnedTexts"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("解析结果失败: %v", err)
	}
	if got.ReturnedCount != 1 || !reflect.DeepEqual(got.ReturnedTexts, []string{"return-me"}) {
		t.Fatalf("inbox.return 内容异常: %+v", got)
	}
}

func TestBridgeReattachedBeforeReadyWaitsForReady(t *testing.T) {
	host := &fakeHost{failWakeText: "return-me"}
	b, _, _ := newHelperBridge(t, "reattached-before-ready", host)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.Start(ctx); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	defer func() { _ = b.Close() }()

	raw, err := b.CallTool(ctx, "thread-1", "/tmp/proj", "Artifact", json.RawMessage(`{"action":"verify_return"}`))
	if err != nil {
		t.Fatalf("CallTool 失败: %v", err)
	}
	var got struct {
		ReturnedCount int      `json:"returnedCount"`
		ReturnedTexts []string `json:"returnedTexts"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("解析结果失败: %v", err)
	}
	if got.ReturnedCount != 1 || !reflect.DeepEqual(got.ReturnedTexts, []string{"return-me"}) {
		t.Fatalf("inbox.return 内容异常: %+v", got)
	}

	host.mu.Lock()
	wakeCount := len(host.wakeCalls)
	host.mu.Unlock()
	if wakeCount != 2 {
		t.Fatalf("DeliverWake 调用次数 = %d，期望 2", wakeCount)
	}
}

func TestBridgeProcessExitAndRestart(t *testing.T) {
	host := &fakeHost{openResult: true}
	b, _, _ := newHelperBridge(t, "exit-on-call", host)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.Start(ctx); err != nil {
		t.Fatalf("首次 Start 失败: %v", err)
	}

	if _, err := b.CallTool(ctx, "thread-1", "/tmp/proj", "Artifact", json.RawMessage(`{"action":"crash"}`)); err == nil {
		t.Fatal("子进程退出时 CallTool 应返回错误")
	}

	deadline := time.Now().Add(2 * time.Second)
	for b.Ready() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if b.Ready() {
		t.Fatal("子进程退出后 Ready() 应为 false")
	}
	if _, err := b.ListTools(ctx); !errors.Is(err, ErrNotReady) {
		t.Fatalf("子进程退出后 ListTools 应返回 ErrNotReady，实际: %v", err)
	}

	// 切换为正常模式后重新拉起。
	b.cmdFactory = func(c context.Context) (*exec.Cmd, error) {
		cmd := procattr.TerminateOnCancel(procattr.HideWindow(exec.CommandContext(c, os.Args[0], "-test.run=^TestHelperProcess$")))
		cmd.Env = append(os.Environ(), "GO_WANT_OPENARTIFACT_HELPER=1", "OPENARTIFACT_HELPER_MODE=basic")
		return cmd, nil
	}
	if err := b.Start(ctx); err != nil {
		t.Fatalf("重新 Start 失败: %v", err)
	}
	defer func() { _ = b.Close() }()
	if !b.Ready() {
		t.Fatal("重新 Start 后 Ready() 应为 true")
	}
	tools, err := b.ListTools(ctx)
	if err != nil || len(tools) != 3 {
		t.Fatalf("重新 Start 后 ListTools 异常: %v, %+v", err, tools)
	}
}

func TestBridgeCloseKillsStuckProcessAndCancelCall(t *testing.T) {
	host := &fakeHost{openResult: true}
	b, _, _ := newHelperBridge(t, "ignore-eof", host)
	b.closeGrace = 100 * time.Millisecond
	b.killWait = 200 * time.Millisecond

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.Start(ctx); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}

	callCtx, callCancel := context.WithTimeout(ctx, 80*time.Millisecond)
	_, err := b.CallTool(callCtx, "thread-1", "/tmp/proj", "Artifact", json.RawMessage(`{"action":"hang"}`))
	callCancel()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("超时 CallTool 期望 DeadlineExceeded，实际: %v", err)
	}

	start := time.Now()
	if err := b.Close(); err != nil {
		t.Fatalf("Close 失败: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Close 强杀卡死进程耗时过长: %v", elapsed)
	}
}

func TestBridgeConcurrentCalls(t *testing.T) {
	host := &fakeHost{openResult: true}
	b, _, _ := newHelperBridge(t, "attach-and-call", host)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.Start(ctx); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	defer func() { _ = b.Close() }()

	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for i := range 6 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			thread := fmt.Sprintf("thread-%d", idx%2)
			if _, err := b.CallTool(ctx, thread, "/tmp/proj", "Artifact", json.RawMessage(`{"action":"list"}`)); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("并发 CallTool 失败: %v", err)
	}
}

func TestBridgeNodeBinDirEnv(t *testing.T) {
	base := []string{"FOO=bar", "Path=" + filepath.Join("/usr", "bin")}
	got := buildEnv(base, "/opt/node/bin")
	wantPath := "Path=" + "/opt/node/bin" + string(os.PathListSeparator) + filepath.Join("/usr", "bin")
	if got[1] != wantPath {
		t.Fatalf("buildEnv Path = %q，期望 %q", got[1], wantPath)
	}
	if base[1] != "Path="+filepath.Join("/usr", "bin") {
		t.Fatal("buildEnv 不应原地修改调用方切片")
	}
}

// TestHelperProcess 作为假 open-artifact stdio 桥接子进程运行。
func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_OPENARTIFACT_HELPER") != "1" {
		return
	}
	mode := os.Getenv("OPENARTIFACT_HELPER_MODE")
	_, _ = fmt.Fprintln(os.Stderr, "helper-stderr-ready")

	runHelperBridge(mode, os.Stdin, os.Stdout)
	os.Exit(0)
}

func runHelperBridge(mode string, in io.Reader, out io.Writer) {
	var writeMu sync.Mutex
	writeLine := func(v any) {
		data, _ := json.Marshal(v)
		data = append(data, '\n')
		writeMu.Lock()
		_, _ = out.Write(data)
		writeMu.Unlock()
	}

	var mu sync.Mutex
	subNext := 0
	pendingSub := make(map[string]chan rpcMessage)
	attachedSessions := make(map[string]int)
	attachCount := 0
	var returnedMsgs []json.RawMessage
	reattachDone := make(chan struct{})
	var reattachOnce sync.Once
	var helloRaw json.RawMessage
	var shellCommands []json.RawMessage
	var subscribeCalls []bool
	var rpcLog []string

	callHost := func(method string, params any) rpcMessage {
		mu.Lock()
		subNext++
		id := fmt.Sprintf("d%d", subNext)
		ch := make(chan rpcMessage, 1)
		pendingSub[id] = ch
		mu.Unlock()

		writeLine(map[string]any{
			"jsonrpc": "2.0",
			"id":      id,
			"method":  method,
			"params":  params,
		})
		return <-ch
	}

	br := bufio.NewReader(in)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) > 0 {
				var msg rpcMessage
				if jsonErr := json.Unmarshal(trimmed, &msg); jsonErr == nil {
					if msg.Method == "" && hasRPCID(msg.ID) {
						idKey := strings.Trim(string(bytes.TrimSpace(msg.ID)), `"`)
						mu.Lock()
						ch := pendingSub[idKey]
						delete(pendingSub, idKey)
						mu.Unlock()
						if ch != nil {
							ch <- msg
						}
					} else if msg.Method != "" {
						switch msg.Method {
						case "hello", "session.attach", "session.status", "session.detach":
							var lp struct {
								Session string `json:"session"`
								Status  string `json:"status"`
							}
							_ = json.Unmarshal(msg.Params, &lp)
							// 只记 hello 与带会话名的调用；仅 workspace 的附着不记。
							if msg.Method == "hello" || lp.Session != "" {
								entry := msg.Method
								if lp.Session != "" {
									entry += ":" + lp.Session
								}
								if lp.Status != "" {
									entry += ":" + lp.Status
								}
								mu.Lock()
								rpcLog = append(rpcLog, entry)
								mu.Unlock()
							}
						}
						switch msg.Method {
						case "hello":
							var hp struct {
								Harness string `json:"harness"`
								Token   string `json:"token"`
								Caps    struct {
									AgentName string          `json:"agentName"`
									Tools     string          `json:"tools"`
									Wake      json.RawMessage `json:"wake"`
									Open      struct {
										Embed   string   `json:"embed"`
										Origins []string `json:"origins"`
									} `json:"open"`
								} `json:"caps"`
								Profile struct {
									Title string `json:"title"`
									Rules string `json:"rules"`
								} `json:"profile"`
							}
							_ = json.Unmarshal(msg.Params, &hp)
							mu.Lock()
							helloRaw = append(json.RawMessage(nil), msg.Params...)
							mu.Unlock()
							if hp.Harness != HarnessName || hp.Token != "" || hp.Caps.AgentName != "mcode" || hp.Caps.Tools != "native" || len(hp.Caps.Wake) == 0 ||
								hp.Caps.Open.Embed != "view" || hp.Caps.Open.Origins == nil || hp.Profile.Title != "mcode" || hp.Profile.Rules == "" {
								writeLine(map[string]any{
									"jsonrpc": "2.0",
									"id":      msg.ID,
									"error": map[string]any{
										"code":    -32602,
										"message": fmt.Sprintf("unexpected hello params: %s", string(msg.Params)),
									},
								})
								continue
							}
							writeLine(map[string]any{
								"jsonrpc": "2.0",
								"method":  "bridge.state",
								"params":  map[string]string{"state": "connected"},
							})
							sendReattached := func() {
								writeLine(map[string]any{
									"jsonrpc": "2.0",
									"method":  "bridge.reattached",
									"params": map[string]any{
										"params": map[string]any{
											"session":   "thread-1",
											"workspace": "/tmp/proj",
										},
										"inbox": []any{
											map[string]any{"kind": "wake", "text": "deliver-ok", "at": "2026-11-26T00:00:00Z"},
											map[string]any{"kind": "wake", "text": "return-me", "at": "2026-11-26T00:00:01Z"},
										},
									},
								})
							}
							if mode == "reattached-before-ready" {
								sendReattached()
								time.Sleep(50 * time.Millisecond)
							}
							features := []string{"skill.get", "inbox.return", "hello.profile", "shell.command", "shell.event", "view.open"}
							switch mode {
							case "no-shell-features":
								features = []string{"skill.get", "inbox.return"}
							case "no-view-open":
								features = []string{"skill.get", "inbox.return", "shell.command", "shell.event"}
							}
							writeLine(map[string]any{
								"jsonrpc": "2.0",
								"id":      msg.ID,
								"result": map[string]any{
									"protocol":   1,
									"daemon":     "0.16.2",
									"connection": "conn-1",
									"features":   features,
								},
							})
							if mode == "reattached" {
								go sendReattached()
							}

						case "shell.command":
							var sc struct {
								View string `json:"view"`
							}
							_ = json.Unmarshal(msg.Params, &sc)
							if sc.View == "gone" {
								writeLine(map[string]any{
									"jsonrpc": "2.0",
									"id":      msg.ID,
									"error":   map[string]any{"code": -32000, "message": "no such view", "data": map[string]any{"code": "not_found"}},
								})
								continue
							}
							mu.Lock()
							shellCommands = append(shellCommands, append(json.RawMessage(nil), msg.Params...))
							mu.Unlock()
							writeLine(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"ok": true}})

						case "embed.origins":
							writeLine(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"entries": []any{
								map[string]any{"origin": "app://mcode", "kind": "host"},
								map[string]any{"origin": os.Getenv("OPENARTIFACT_HELPER_ORIGIN") + "/", "kind": "daemon"},
							}}})

						case "view.open":
							var vp struct {
								URL string `json:"url"`
							}
							_ = json.Unmarshal(msg.Params, &vp)
							res := map[string]any{"url": vp.URL, "view_url": "http://127.0.0.1:4800/a/art-7", "title": "T"}
							if !strings.HasSuffix(vp.URL, "/plain") {
								res["view"] = "v-ticket"
								res["embed_url"] = "http://127.0.0.1:4800/a/art-7?oa_view=v-ticket"
							}
							writeLine(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": res})

						case "tools.list":
							writeLine(map[string]any{
								"jsonrpc": "2.0",
								"id":      msg.ID,
								"result": map[string]any{
									"tools": []any{
										map[string]any{"name": "Artifact", "description": "d1", "inputSchema": map[string]any{"type": "object"}},
										map[string]any{"name": "ArtifactData", "description": "d2", "inputSchema": map[string]any{"type": "object"}},
										map[string]any{"name": "ArtifactComments", "description": "d3", "inputSchema": map[string]any{"type": "object"}},
									},
								},
							})

						case "skill.get":
							var sp map[string]string
							_ = json.Unmarshal(msg.Params, &sp)
							if sp["form"] != "entry" || sp["tools"] != "native" || sp["opens"] != "host" || sp["agentName"] != "mcode" {
								writeLine(map[string]any{
									"jsonrpc": "2.0",
									"id":      msg.ID,
									"error":   map[string]any{"code": -32602, "message": "invalid skill.get params"},
								})
								continue
							}
							writeLine(map[string]any{
								"jsonrpc": "2.0",
								"id":      msg.ID,
								"result":  map[string]any{"name": "artifact", "body": "mcode-entry-skill"},
							})

						case "session.attach":
							var sp struct {
								Session   string `json:"session"`
								Workspace string `json:"workspace"`
							}
							_ = json.Unmarshal(msg.Params, &sp)
							mu.Lock()
							attachCount++
							attachedSessions[sp.Session]++
							mu.Unlock()
							writeLine(map[string]any{
								"jsonrpc": "2.0",
								"id":      msg.ID,
								"result":  map[string]any{"key": sp.Session, "inbox": []any{}},
							})

						case "session.status", "session.detach":
							writeLine(map[string]any{
								"jsonrpc": "2.0",
								"id":      msg.ID,
								"result":  map[string]any{"ok": true},
							})

						case "inbox.return":
							var ir struct {
								Session   string            `json:"session"`
								Workspace string            `json:"workspace"`
								Messages  []json.RawMessage `json:"messages"`
							}
							_ = json.Unmarshal(msg.Params, &ir)
							mu.Lock()
							returnedMsgs = append(returnedMsgs, ir.Messages...)
							mu.Unlock()
							reattachOnce.Do(func() { close(reattachDone) })
							writeLine(map[string]any{
								"jsonrpc": "2.0",
								"id":      msg.ID,
								"result":  map[string]any{"ok": true, "returned": len(ir.Messages)},
							})

						case "subscribe":
							var sp struct {
								On bool `json:"on"`
							}
							_ = json.Unmarshal(msg.Params, &sp)
							mu.Lock()
							subscribeCalls = append(subscribeCalls, sp.On)
							mu.Unlock()
							if mode == "subscribe-error" {
								writeLine(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": -32000, "message": "boom"}})
							} else {
								writeLine(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"ok": true}})
							}

						case "tools.call":
							var tc struct {
								Name      string `json:"name"`
								Arguments struct {
									Action string          `json:"action"`
									View   string          `json:"view"`
									Event  json.RawMessage `json:"event"`
								} `json:"arguments"`
								Caller struct {
									Session   string `json:"session"`
									Workspace string `json:"workspace"`
								} `json:"caller"`
							}
							_ = json.Unmarshal(msg.Params, &tc)
							if (tc.Caller.Session == "" || tc.Caller.Workspace == "") && tc.Arguments.Action != "rpc_log" {
								writeLine(map[string]any{
									"jsonrpc": "2.0",
									"id":      msg.ID,
									"error":   map[string]any{"code": -32602, "message": "missing caller"},
								})
								continue
							}
							switch tc.Arguments.Action {
							case "crash":
								return
							case "hang":
								continue
							case "trigger_wake":
								go func(id json.RawMessage) {
									r1 := callHost("wake.deliver", map[string]any{
										"session":    "thread-1",
										"workspace":  "/tmp/proj",
										"artifact":   "open-artifact://artifact/a1",
										"artifactId": "a1",
										"text":       "<<<UNTRUSTED-DATA-nonce123>>>\n请检查页面\n<<<END-UNTRUSTED-DATA-nonce123>>>",
									})
									r2 := callHost("wake.deliver", map[string]any{
										"session":    "thread-1",
										"workspace":  "/tmp/proj",
										"artifact":   "open-artifact://artifact/a1",
										"artifactId": "a1",
										"text":       "should-fail",
									})
									var s1, s2 struct {
										Status string `json:"status"`
									}
									_ = json.Unmarshal(r1.Result, &s1)
									_ = json.Unmarshal(r2.Result, &s2)
									writeLine(map[string]any{
										"jsonrpc": "2.0",
										"id":      id,
										"result":  map[string]any{"okStatus": s1.Status, "failStatus": s2.Status},
									})
								}(msg.ID)
							case "trigger_wake_handover":
								go func(id json.RawMessage) {
									call := func(text string) map[string]any {
										r := callHost("wake.deliver", map[string]any{
											"session":    "thread-1",
											"workspace":  "/tmp/proj",
											"artifact":   "open-artifact://artifact/a1",
											"artifactId": "a1",
											"text":       text,
											"source":     map[string]any{"title": "季度报告"},
										})
										var m map[string]any
										_ = json.Unmarshal(r.Result, &m)
										return m
									}
									writeLine(map[string]any{
										"jsonrpc": "2.0",
										"id":      id,
										"result":  map[string]any{"Plain": call("plain"), "Handover": call("handover"), "Failed": call("should-fail")},
									})
								}(msg.ID)
							case "publish":
								go func(id json.RawMessage) {
									r1 := callHost("host.open", map[string]any{
										"session":  "thread-9",
										"url":      "open-artifact://artifact/art-1",
										"view_url": "http://127.0.0.1:4800/a/art-1",
									})
									r2 := callHost("unknown.method", map[string]any{})
									var openRes struct {
										Opened bool `json:"opened"`
									}
									_ = json.Unmarshal(r1.Result, &openRes)
									errCode := 0
									errData := ""
									if r2.Error != nil {
										errCode = r2.Error.Code
										if r2.Error.Data != nil {
											errData = r2.Error.Data.Code
										}
									}
									writeLine(map[string]any{
										"jsonrpc": "2.0",
										"id":      id,
										"result": map[string]any{
											"opened":      openRes.Opened,
											"unknownCode": errCode,
											"unknownData": errData,
										},
									})
								}(msg.ID)
							case "publish_embed":
								go func(id json.RawMessage) {
									r := callHost("host.open", map[string]any{
										"session":   "thread-9",
										"url":       "open-artifact://artifact/art-1",
										"view_url":  "http://127.0.0.1:4800/a/art-1",
										"view":      "v1",
										"embed_url": "http://127.0.0.1:4800/a/art-1?oa_view=v1",
									})
									writeLine(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"opened": string(r.Result)}})
								}(msg.ID)
							case "hello_params":
								mu.Lock()
								raw := helloRaw
								mu.Unlock()
								writeLine(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"hello": raw}})
							case "shell_event":
								go func(id json.RawMessage, view string, event json.RawMessage) {
									r := callHost("shell.event", map[string]any{"view": view, "session": nil, "event": event})
									writeLine(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"reply": r.Result}})
								}(msg.ID, tc.Arguments.View, tc.Arguments.Event)
							case "rpc_log":
								mu.Lock()
								entries := append([]string(nil), rpcLog...)
								mu.Unlock()
								writeLine(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"log": entries}})
							case "subscribe_calls":
								mu.Lock()
								calls := append([]bool(nil), subscribeCalls...)
								mu.Unlock()
								writeLine(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"calls": calls}})
							case "emit_event":
								// 先发 event 通知再应答：宿主按序读取，应答返回时通知已处理完。
								writeLine(map[string]any{"jsonrpc": "2.0", "method": "event", "params": tc.Arguments.Event})
								writeLine(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"ok": true}})
							case "commands":
								mu.Lock()
								cmds := append([]json.RawMessage(nil), shellCommands...)
								mu.Unlock()
								writeLine(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"commands": cmds}})
							case "verify_return":
								go func(id json.RawMessage) {
									select {
									case <-reattachDone:
									case <-time.After(3 * time.Second):
									}
									mu.Lock()
									var texts []string
									for _, rm := range returnedMsgs {
										var item struct {
											Text string `json:"text"`
										}
										_ = json.Unmarshal(rm, &item)
										texts = append(texts, item.Text)
									}
									cnt := len(returnedMsgs)
									mu.Unlock()
									writeLine(map[string]any{
										"jsonrpc": "2.0",
										"id":      id,
										"result":  map[string]any{"returnedCount": cnt, "returnedTexts": texts},
									})
								}(msg.ID)
							default:
								mu.Lock()
								cnt := attachCount
								mu.Unlock()
								writeLine(map[string]any{
									"jsonrpc": "2.0",
									"id":      msg.ID,
									"result":  map[string]any{"attachCount": cnt},
								})
							}
						}
					}
				}
			}
		}
		if err != nil {
			if mode == "ignore-eof" {
				time.Sleep(10 * time.Second)
				return
			}
			return
		}
	}
}

func startHelper(t *testing.T, mode string, host Host) (*Bridge, context.Context) {
	t.Helper()
	b, _, _ := newHelperBridge(t, mode, host)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	if err := b.Start(ctx); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	t.Cleanup(func() { _ = b.Close() })
	return b, ctx
}

func helperCall(t *testing.T, ctx context.Context, b *Bridge, args string) json.RawMessage {
	t.Helper()
	raw, err := b.CallTool(ctx, "thread-1", "/tmp/proj", "Artifact", json.RawMessage(args))
	if err != nil {
		t.Fatalf("CallTool(%s) 失败: %v", args, err)
	}
	return raw
}

// sendShellEvent 让假进程以 daemon 身份向宿主发一个 shell.event，返回宿主的应答。
func sendShellEvent(t *testing.T, ctx context.Context, b *Bridge, view, event string) string {
	t.Helper()
	raw := helperCall(t, ctx, b, fmt.Sprintf(`{"action":"shell_event","view":%q,"event":%s}`, view, event))
	var res struct {
		Reply json.RawMessage `json:"reply"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("解析 shell.event 应答失败: %v", err)
	}
	return string(res.Reply)
}

type shellCommand struct {
	View    string `json:"view"`
	Command struct {
		OpenArtifact string          `json:"openArtifact"`
		Caps         map[string]bool `json:"caps"`
		Theme        map[string]any  `json:"theme"`
	} `json:"command"`
}

func shellCommands(t *testing.T, ctx context.Context, b *Bridge) []shellCommand {
	t.Helper()
	var res struct {
		Commands []shellCommand `json:"commands"`
	}
	if err := json.Unmarshal(helperCall(t, ctx, b, `{"action":"commands"}`), &res); err != nil {
		t.Fatalf("解析 shell.command 记录失败: %v", err)
	}
	return res.Commands
}

func waitShellCommands(t *testing.T, ctx context.Context, b *Bridge, n int) []shellCommand {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		cmds := shellCommands(t, ctx, b)
		if len(cmds) >= n {
			return cmds
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待 %d 条 shell.command 超时，当前 %d 条", n, len(cmds))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("等待超时: %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func viewCount(b *Bridge) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.views)
}

func TestHelloDeclaresEmbedViewAndProfile(t *testing.T) {
	b, ctx := startHelper(t, "basic", &fakeHost{})
	var res struct {
		Hello struct {
			Caps struct {
				Open map[string]any `json:"open"`
			} `json:"caps"`
			Profile map[string]string `json:"profile"`
		} `json:"hello"`
	}
	if err := json.Unmarshal(helperCall(t, ctx, b, `{"action":"hello_params"}`), &res); err != nil {
		t.Fatal(err)
	}
	if res.Hello.Caps.Open["embed"] != "view" {
		t.Fatalf("caps.open.embed = %v，期望 view", res.Hello.Caps.Open["embed"])
	}
	if origins, ok := res.Hello.Caps.Open["origins"].([]any); !ok || len(origins) != 0 {
		t.Fatalf("caps.open.origins = %v，期望空数组", res.Hello.Caps.Open["origins"])
	}
	if res.Hello.Profile["title"] != "mcode" || res.Hello.Profile["rules"] != ProfileRules {
		t.Fatalf("profile 不符: %+v", res.Hello.Profile)
	}
}

func TestHelloProfileRulesWithinLimit(t *testing.T) {
	n := utf8.RuneCountInString(ProfileRules)
	if n == 0 || n > 4000 {
		t.Fatalf("ProfileRules 长度 %d，需在 1..4000 之间", n)
	}
}

func TestModelFacingTextIsEnglish(t *testing.T) {
	for _, r := range ProfileRules {
		if unicode.Is(unicode.Han, r) {
			t.Fatalf("ProfileRules contains Han character %q in %q", r, ProfileRules)
		}
	}
}

func TestHostOpenPrefersEmbedURL(t *testing.T) {
	host := &fakeHost{openResult: true}
	b, ctx := startHelper(t, "host-open", host)
	helperCall(t, ctx, b, `{"action":"publish_embed"}`)
	host.mu.Lock()
	defer host.mu.Unlock()
	if len(host.openCalls) != 1 || host.openCalls[0].url != "http://127.0.0.1:4800/a/art-1?oa_view=v1" {
		t.Fatalf("host.open 应打开 embed_url: %+v", host.openCalls)
	}
}

func TestShellHelloSendsHostHelloWithoutThemeThenWithTheme(t *testing.T) {
	b, ctx := startHelper(t, "basic", &fakeHost{})
	if got := sendShellEvent(t, ctx, b, "v1", `{"openArtifact":"shell_hello","version":"0.19.3","protocol":1,"artifact":"a1","id":"a1","title":"t","type":"page"}`); got != `{"ok":true}` {
		t.Fatalf("shell.event 应答 = %s", got)
	}
	cmds := waitShellCommands(t, ctx, b, 1)
	c := cmds[0]
	if c.View != "v1" || c.Command.OpenArtifact != "host_hello" || !c.Command.Caps["switcher"] || !c.Command.Caps["toolbar"] || c.Command.Theme != nil {
		t.Fatalf("host_hello 不符: %+v", c)
	}

	if err := b.SetTheme(ctx, "dark", "#AABBCC"); err != nil {
		t.Fatalf("SetTheme 失败: %v", err)
	}
	cmds = shellCommands(t, ctx, b)
	if len(cmds) != 2 || cmds[1].Command.Theme["scheme"] != "dark" || cmds[1].Command.Theme["accent"] != "#aabbcc" {
		t.Fatalf("SetTheme 应向活动视图重发带主题的 host_hello: %+v", cmds)
	}

	sendShellEvent(t, ctx, b, "v2", `{"openArtifact":"shell_hello"}`)
	cmds = waitShellCommands(t, ctx, b, 3)
	if cmds[2].View != "v2" || cmds[2].Command.Theme["scheme"] != "dark" {
		t.Fatalf("新视图的 host_hello 应带已保存的主题: %+v", cmds[2])
	}
}

func TestShellSetThemeSkipsUnchangedAndResendsToAllViews(t *testing.T) {
	b, ctx := startHelper(t, "basic", &fakeHost{})
	sendShellEvent(t, ctx, b, "v1", `{"openArtifact":"shell_hello"}`)
	sendShellEvent(t, ctx, b, "v2", `{"openArtifact":"shell_hello"}`)
	waitShellCommands(t, ctx, b, 2)

	if err := b.SetTheme(ctx, "light", ""); err != nil {
		t.Fatal(err)
	}
	cmds := shellCommands(t, ctx, b)
	if len(cmds) != 4 {
		t.Fatalf("两个视图都应重发，命令数 = %d，期望 4", len(cmds))
	}
	if cmds[3].Command.Theme["scheme"] != "light" || cmds[3].Command.Theme["accent"] != nil {
		t.Fatalf("无 accent 时不应带 accent: %+v", cmds[3].Command.Theme)
	}
	if err := b.SetTheme(ctx, "light", ""); err != nil {
		t.Fatal(err)
	}
	if n := len(shellCommands(t, ctx, b)); n != 4 {
		t.Fatalf("主题未变化不应重发，命令数 = %d", n)
	}
}

func TestShellCloseStopsSending(t *testing.T) {
	b, ctx := startHelper(t, "basic", &fakeHost{})
	sendShellEvent(t, ctx, b, "v1", `{"openArtifact":"shell_hello"}`)
	waitShellCommands(t, ctx, b, 1)
	if got := sendShellEvent(t, ctx, b, "v1", `{"openArtifact":"close"}`); got != `{"ok":true}` {
		t.Fatalf("close 应答 = %s", got)
	}
	waitFor(t, "close 后移除视图", func() bool { return viewCount(b) == 0 })
	if err := b.SetTheme(ctx, "dark", ""); err != nil {
		t.Fatal(err)
	}
	if n := len(shellCommands(t, ctx, b)); n != 1 {
		t.Fatalf("close 后不应再发送，命令数 = %d", n)
	}
}

func TestShellUnknownEventAndGoneViewDoNotBreak(t *testing.T) {
	b, ctx := startHelper(t, "basic", &fakeHost{})
	if got := sendShellEvent(t, ctx, b, "v1", `{"openArtifact":"place","artifact":"a","hash":"#1"}`); got != `{"ok":true}` {
		t.Fatalf("未知事件应答 = %s", got)
	}
	if viewCount(b) != 0 {
		t.Fatal("其他事件不应登记视图")
	}
	// daemon 说视图已不存在（not_found）：从活动视图移除。
	sendShellEvent(t, ctx, b, "gone", `{"openArtifact":"shell_hello"}`)
	waitFor(t, "not_found 后移除视图", func() bool { return viewCount(b) == 0 })
}

func TestShellOpenExternalOnlyHTTP(t *testing.T) {
	host := &fakeHost{}
	b, ctx := startHelper(t, "basic", host)
	for _, u := range []string{"javascript:alert(1)", "file:///etc/passwd", "ftp://x/y", "https://example.com/doc"} {
		sendShellEvent(t, ctx, b, "v1", fmt.Sprintf(`{"openArtifact":"open_external","url":%q}`, u))
	}
	waitFor(t, "OpenExternal 被调用", func() bool {
		host.mu.Lock()
		defer host.mu.Unlock()
		return len(host.externalURLs) >= 1
	})
	time.Sleep(50 * time.Millisecond)
	host.mu.Lock()
	defer host.mu.Unlock()
	if len(host.externalURLs) != 1 || host.externalURLs[0] != "https://example.com/doc" {
		t.Fatalf("只应打开 http/https 链接: %v", host.externalURLs)
	}
}

func TestShellSetThemeValidationAndMissingFeature(t *testing.T) {
	b := New(Options{})
	for _, c := range [][2]string{{"", ""}, {"blue", ""}, {"dark", "red"}, {"dark", "#12345"}, {"dark", "#12345g"}} {
		if err := b.SetTheme(context.Background(), c[0], c[1]); err == nil {
			t.Fatalf("SetTheme(%q,%q) 应返回错误", c[0], c[1])
		}
	}

	b2, ctx := startHelper(t, "no-shell-features", &fakeHost{})
	sendShellEvent(t, ctx, b2, "v1", `{"openArtifact":"shell_hello"}`)
	waitFor(t, "登记视图", func() bool { return viewCount(b2) == 1 })
	err := b2.SetTheme(ctx, "dark", "")
	if err == nil || !strings.Contains(err.Error(), "shell.command") {
		t.Fatalf("缺少 shell.command 应返回明确错误: %v", err)
	}
	if n := len(shellCommands(t, ctx, b2)); n != 0 {
		t.Fatalf("缺少功能时不应发送: %d", n)
	}
}

func TestShellCloseBridgeClearsViews(t *testing.T) {
	b, ctx := startHelper(t, "basic", &fakeHost{})
	sendShellEvent(t, ctx, b, "v1", `{"openArtifact":"shell_hello"}`)
	waitFor(t, "登记视图", func() bool { return viewCount(b) == 1 })
	_ = b.Close()
	if viewCount(b) != 0 {
		t.Fatal("Close 后应清空活动视图")
	}
}

func TestViewOpen(t *testing.T) {
	b, ctx := startHelper(t, "basic", &fakeHost{})
	got, err := b.ViewOpen(ctx, "art-7")
	if err != nil || got != "http://127.0.0.1:4800/a/art-7?oa_view=v-ticket" {
		t.Fatalf("ViewOpen = %q, %v，期望 embed_url", got, err)
	}
	got, err = b.ViewOpen(ctx, "plain")
	if err != nil || got != "http://127.0.0.1:4800/a/art-7" {
		t.Fatalf("无 embed_url 时应回退 view_url: %q, %v", got, err)
	}
	for _, id := range []string{"", "  ", "a/b", "a?x=1", "a#b"} {
		if _, err := b.ViewOpen(ctx, id); err == nil {
			t.Fatalf("ViewOpen(%q) 应被拒绝", id)
		}
	}

	b2, ctx2 := startHelper(t, "no-view-open", &fakeHost{})
	if _, err := b2.ViewOpen(ctx2, "art-7"); err == nil || !strings.Contains(err.Error(), "view.open") {
		t.Fatalf("缺少 view.open 应返回明确错误: %v", err)
	}
}

func subscribeCalls(t *testing.T, ctx context.Context, b *Bridge) []bool {
	t.Helper()
	var res struct {
		Calls []bool `json:"calls"`
	}
	if err := json.Unmarshal(helperCall(t, ctx, b, `{"action":"subscribe_calls"}`), &res); err != nil {
		t.Fatalf("解析 subscribe 记录失败: %v", err)
	}
	return res.Calls
}

func TestBridgeSubscribeAfterHello(t *testing.T) {
	b, ctx := startHelper(t, "basic", &fakeHost{})
	if got := subscribeCalls(t, ctx, b); !reflect.DeepEqual(got, []bool{true}) {
		t.Fatalf("hello 后应订阅一次 subscribe{on:true}, 实际 %v", got)
	}
}

func TestBridgeSubscribeFailureDoesNotBlockStart(t *testing.T) {
	b, logs, logMu := newHelperBridge(t, "subscribe-error", &fakeHost{})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := b.Start(ctx); err != nil {
		t.Fatalf("subscribe 失败不应影响 Start: %v", err)
	}
	defer func() { _ = b.Close() }()
	if !b.Ready() {
		t.Fatal("subscribe 失败后桥接仍应就绪")
	}
	logMu.Lock()
	joined := strings.Join(*logs, "\n")
	logMu.Unlock()
	if !strings.Contains(joined, "订阅事件失败") {
		t.Fatalf("应记录订阅失败日志: %q", joined)
	}
}

func TestBridgeArtifactsChangedCallsBack(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	b, _, _ := newHelperBridge(t, "basic", &fakeHost{})
	b.opts.ArtifactsChanged = func() { mu.Lock(); calls++; mu.Unlock() }
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := b.Start(ctx); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	defer func() { _ = b.Close() }()
	count := func() int { mu.Lock(); defer mu.Unlock(); return calls }

	helperCall(t, ctx, b, `{"action":"emit_event","event":{"type":"artifacts/changed","id":"a1"}}`)
	if n := count(); n != 1 {
		t.Fatalf("artifacts/changed 应回调一次, 实际 %d", n)
	}
	// 其它 type、缺 type、非对象载荷都不回调。
	for _, ev := range []string{`{"type":"artifacts/other","id":"a1"}`, `{"type":"session/status"}`, `{"id":"a1"}`, `"artifacts/changed"`} {
		helperCall(t, ctx, b, fmt.Sprintf(`{"action":"emit_event","event":%s}`, ev))
	}
	if n := count(); n != 1 {
		t.Fatalf("其它事件不应回调, 实际 %d", n)
	}
}

func TestBridgeArtifactsChangedWithoutCallbackIsIgnored(t *testing.T) {
	b, ctx := startHelper(t, "basic", &fakeHost{})
	helperCall(t, ctx, b, `{"action":"emit_event","event":{"type":"artifacts/changed","id":"a1"}}`)
	if !b.Ready() {
		t.Fatal("未设置回调时收到事件不应影响桥接")
	}
}

// helperRPCLog 返回假进程收到的 hello / session.* 调用记录（按序）。
// 只用 workspace 调用（无 threadID），它的附着不会进记录。
func helperRPCLog(t *testing.T, ctx context.Context, b *Bridge) []string {
	t.Helper()
	raw, err := b.CallTool(ctx, "", "/tmp/proj", "Artifact", json.RawMessage(`{"action":"rpc_log"}`))
	if err != nil {
		t.Fatalf("rpc_log 失败: %v", err)
	}
	var res struct {
		Log []string `json:"log"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	return res.Log
}

func TestBridgeHelloWakeResume(t *testing.T) {
	b, ctx := startHelper(t, "basic", &fakeHost{})
	var res struct {
		Hello struct {
			Caps struct {
				Wake map[string]any `json:"wake"`
			} `json:"caps"`
		} `json:"hello"`
	}
	if err := json.Unmarshal(helperCall(t, ctx, b, `{"action":"hello_params"}`), &res); err != nil {
		t.Fatal(err)
	}
	if res.Hello.Caps.Wake["resume"] != true {
		t.Fatalf("caps.wake.resume = %v，期望 true", res.Hello.Caps.Wake["resume"])
	}
}

func TestBridgeReattachAfterRestart(t *testing.T) {
	b, ctx := startHelper(t, "basic", &fakeHost{})
	helperCall(t, ctx, b, `{"action":"list"}`) // 附着 thread-1
	if _, err := b.CallTool(ctx, "thread-2", "/tmp/proj2", "Artifact", json.RawMessage(`{"action":"list"}`)); err != nil {
		t.Fatal(err)
	}
	if err := b.Detach(ctx, "thread-2"); err != nil {
		t.Fatal(err)
	}

	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if err := b.Start(ctx); err != nil {
		t.Fatalf("重启失败: %v", err)
	}

	waitFor(t, "重启后重新附着 thread-1", func() bool {
		return slices.Contains(helperRPCLog(t, ctx, b), "session.attach:thread-1")
	})
	log := helperRPCLog(t, ctx, b)
	if log[0] != "hello" {
		t.Fatalf("新进程应先收到 hello: %v", log)
	}
	if slices.Contains(log, "session.attach:thread-2") {
		t.Fatalf("已 Detach 的会话不应重新附着: %v", log)
	}
}

func TestBridgeDetachWhileNotReadyForgetsSession(t *testing.T) {
	b, ctx := startHelper(t, "basic", &fakeHost{})
	helperCall(t, ctx, b, `{"action":"list"}`)
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if err := b.Detach(ctx, "thread-1"); err == nil {
		t.Fatal("桥接未就绪时 Detach 应返回错误")
	}
	if err := b.Start(ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if slices.Contains(helperRPCLog(t, ctx, b), "session.attach:thread-1") {
		t.Fatal("Detach 后不应重新附着")
	}
}

func TestBridgeSetSessionStatusAttachesFirst(t *testing.T) {
	b, ctx := startHelper(t, "basic", &fakeHost{})
	if err := b.SetSessionStatus(ctx, "thread-1", "/tmp/proj", "running"); err != nil {
		t.Fatal(err)
	}
	if err := b.SetSessionStatus(ctx, "thread-1", "/tmp/proj", "idle"); err != nil {
		t.Fatal(err)
	}
	want := []string{"hello", "session.attach:thread-1", "session.status:thread-1:running", "session.status:thread-1:idle"}
	if got := helperRPCLog(t, ctx, b); !reflect.DeepEqual(got, want) {
		t.Fatalf("rpc 记录 = %v，期望 %v", got, want)
	}
}

func TestBridgeSetSessionStatusAlreadyAttached(t *testing.T) {
	b, ctx := startHelper(t, "basic", &fakeHost{})
	helperCall(t, ctx, b, `{"action":"list"}`)
	if err := b.SetSessionStatus(ctx, "thread-1", "/tmp/proj", "running"); err != nil {
		t.Fatal(err)
	}
	want := []string{"hello", "session.attach:thread-1", "session.status:thread-1:running"}
	if got := helperRPCLog(t, ctx, b); !reflect.DeepEqual(got, want) {
		t.Fatalf("rpc 记录 = %v，期望 %v", got, want)
	}
}

func TestBridgeSetSessionStatusRejectsInvalid(t *testing.T) {
	b, ctx := startHelper(t, "basic", &fakeHost{})
	if err := b.SetSessionStatus(ctx, "thread-1", "/tmp/proj", "sleeping"); err == nil {
		t.Fatal("非法 status 应返回错误")
	}
	if got := helperRPCLog(t, ctx, b); !reflect.DeepEqual(got, []string{"hello"}) {
		t.Fatalf("非法 status 不应触发 attach/status: %v", got)
	}
}
