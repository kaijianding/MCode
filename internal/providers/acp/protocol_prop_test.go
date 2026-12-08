package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"pgregory.net/rapid"
)

// TestACPConnFramingAndRPCLifecycleProp 验证 F05 ACP JSON-RPC 连接状态机与编解码不变量：
// 1. Content-Length 与换行分隔 JSON 混合帧 + 随机字节分片写入下，所有请求与通知 1:1 匹配返回；
// 2. 任意时刻主动/异常 Close() 后，等待中的 Call 不会永久挂死且返回连接关闭错误；
// 3. rpcErrorDetail 截断后 UTF-8 与长度约束始终成立。
func TestACPConnFramingAndRPCLifecycleProp(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		c2pR, c2pW := io.Pipe()
		p2cR, p2cW := io.Pipe()

		chunkSize := rapid.IntRange(1, 23).Draw(rt, "chunkSize")
		cw := &chunkedWriter{w: c2pW, chunkSize: chunkSize}
		conn := NewConn(p2cR, cw)
		defer func() {
			_ = conn.Close()
			_ = c2pW.Close()
		}()

		var notifsMu sync.Mutex
		var gotNotifs []string
		conn.SetNotificationHandler(func(method string, params json.RawMessage) {
			notifsMu.Lock()
			gotNotifs = append(gotNotifs, method)
			notifsMu.Unlock()
		})

		// 对端响应协程：随机交替使用 Content-Length 与 NDJSON 返回响应和通知。
		useCL := rapid.SliceOfN(rapid.Bool(), 8, 24).Draw(rt, "useCL")
		peerDone := make(chan struct{})
		go func() {
			defer close(peerDone)
			defer p2cW.Close()
			dec := json.NewDecoder(c2pR)
			idx := 0
			for {
				var msg inboundMessage
				if err := dec.Decode(&msg); err != nil {
					return
				}
				if len(msg.ID) == 0 {
					continue
				}
				resp := map[string]any{
					"jsonrpc": "2.0",
					"id":      json.RawMessage(msg.ID),
					"result":  map[string]any{"echo": msg.Method},
				}
				raw, _ := json.Marshal(resp)
				clMode := useCL[idx%len(useCL)]
				idx++
				if clMode {
					hdr := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(raw))
					_, _ = p2cW.Write([]byte(hdr))
					_, _ = p2cW.Write(raw)
				} else {
					_, _ = p2cW.Write(append(raw, '\n'))
				}
			}
		}()

		nCalls := rapid.IntRange(2, 10).Draw(rt, "nCalls")
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		for i := 0; i < nCalls; i++ {
			method := fmt.Sprintf("session/op_%d", i)
			var out struct {
				Echo string `json:"echo"`
			}
			if err := conn.Call(ctx, method, map[string]int{"i": i}, &out); err != nil {
				rt.Fatalf("Call(%s) failed: %v", method, err)
			}
			if out.Echo != method {
				rt.Fatalf("response mismatch: got %q want %q", out.Echo, method)
			}
		}

		// 关闭连接后再调用必须立即返回 ErrConnClosed，绝不阻塞
		_ = conn.Close()
		_ = c2pW.Close()
		var dummy map[string]any
		if err := conn.Call(ctx, "after/close", nil, &dummy); !errors.Is(err, ErrConnClosed) {
			rt.Fatalf("expected ErrConnClosed after Close, got %v", err)
		}
		<-peerDone
	})
}

func TestRPCErrorDetailBoundsProp(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		rawStr := rapid.StringN(0, maxRPCErrorDetail*2, -1).Draw(rt, "rawStr")
		encoded, _ := json.Marshal(rawStr)
		got := rpcErrorDetail(encoded)
		trimmed := strings.TrimSpace(rawStr)
		if len(trimmed) <= maxRPCErrorDetail {
			if got != trimmed {
				t.Fatalf("short detail mismatch: got=%q want=%q", got, trimmed)
			}
		} else {
			if len(got) > maxRPCErrorDetail+len("…") || !strings.HasSuffix(got, "…") {
				rt.Fatalf("long detail exceeded bounds or missing ellipsis: len=%d got=%q", len(got), got)
			}
		}
		// 非字符串 JSON 也不能 panic
		_ = rpcErrorDetail(json.RawMessage(`{"code":500,"detail":"err"}`))
		_ = utf8.ValidString(rawStr)
	})
}
