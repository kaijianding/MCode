package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mcode/internal/config"
	"mcode/internal/remote"
	"mcode/internal/remote/wire"
	mcodeui "mcode/internal/ui"
)

// BenchmarkLocalConnStreamFlush 测量本地桌面连接通过 StreamHub 聚合刷新携带大正文事件的派发耗时与分配。
func BenchmarkLocalConnStreamFlush(b *testing.B) {
	hub := remote.NewStreamHub(remote.StreamHubOptions{Interval: time.Hour})
	defer hub.Close()

	const threadID = "bench-local-thread"
	conn := &localConn{
		threadID:        threadID,
		snapshotApplied: true,
		onUpdate:        func(mcodeui.ThreadUpdate) {},
	}
	hub.Subscribe(conn, threadID)

	longText := strings.Repeat("正在输出模型流式回复正文，包含多行代码块与中文字符。\n", 400)
	kind := "text"
	msg := wire.ThreadMessage{
		ID:        "msg-1",
		Role:      "assistant",
		Kind:      &kind,
		Text:      longText,
		TurnIndex: 1,
	}
	summary := wire.ThreadSummary{
		ID:        threadID,
		ProjectID: "proj-1",
		Title:     "Bench Thread",
		Provider:  "claude",
		IsRunning: true,
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		hub.Publish(threadID, []wire.ThreadMessage{msg}, nil, summary)
		hub.Flush(threadID)
	}
}

// BenchmarkConfigLoadHot 测量高频读取同一配置文件的耗时与内存分配。
func BenchmarkConfigLoadHot(b *testing.B) {
	dataDir := b.TempDir()
	cfg := config.Defaults()
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		b.Fatal(err)
	}
	if err := config.Save(dataDir, cfg); err != nil {
		b.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "config.json")); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := config.Load(dataDir); err != nil {
			b.Fatal(err)
		}
	}
}
