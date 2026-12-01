package remote

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"mcode/internal/remote/wire"
	"mcode/internal/store"
)

// (a) 本机 context 登记文件和目录成功，非本机 context 被拒绝，相对路径和不存在路径被拒绝。
func TestPathAttachment_RegisterValidation(t *testing.T) {
	hub := NewStreamHub(StreamHubOptions{})
	defer hub.Close()
	b := NewMemoryBackend(hub)
	defer b.Close()
	b.SetDataDir(t.TempDir())

	srcDir := t.TempDir()
	filePath := filepath.Join(srcDir, "report.pdf")
	if err := os.WriteFile(filePath, []byte("%PDF-1.4 test"), 0600); err != nil {
		t.Fatal(err)
	}
	subDir := filepath.Join(srcDir, "docs")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatal(err)
	}

	// 非本机 context 被拒绝
	if _, err := b.RegisterPathAttachment(context.Background(), filePath, ""); err == nil {
		t.Fatal("expected non-local context to be rejected")
	} else if rpcErr, ok := err.(*wire.RPCError); !ok || rpcErr.Code != wire.ErrCodeUnauthorized {
		t.Fatalf("expected ErrCodeUnauthorized, got %v", err)
	}

	// 支持 context.WithValue(ctx, "local_upload", true) 与 WithLocalUpload
	legacyLocalCtx := context.WithValue(context.Background(), "local_upload", true)
	localCtx := WithLocalUpload(context.Background())

	// 相对路径被拒绝
	if _, err := b.RegisterPathAttachment(localCtx, "relative/file.txt", ""); err == nil {
		t.Fatal("expected relative path to be rejected")
	} else if rpcErr, ok := err.(*wire.RPCError); !ok || rpcErr.Code != wire.InvalidParams {
		t.Fatalf("expected InvalidParams for relative path, got %v", err)
	}

	// 不存在路径被拒绝
	missingPath := filepath.Join(srcDir, "missing.txt")
	if _, err := b.RegisterPathAttachment(localCtx, missingPath, ""); err == nil {
		t.Fatal("expected missing path to be rejected")
	} else if rpcErr, ok := err.(*wire.RPCError); !ok || rpcErr.Code != wire.ErrCodeResourceNotFound {
		t.Fatalf("expected ErrCodeResourceNotFound for missing path, got %v", err)
	}

	// 登记文件成功（含 filepath.Clean 与默认 name）
	dirtyFilePath := filepath.Join(srcDir, ".", "report.pdf")
	resFile, err := b.RegisterPathAttachment(legacyLocalCtx, dirtyFilePath, "")
	if err != nil {
		t.Fatalf("RegisterPathAttachment file failed: %v", err)
	}
	if resFile.AttachmentID == "" {
		t.Fatal("expected non-empty AttachmentID")
	}
	if resFile.Name != "report.pdf" {
		t.Errorf("expected name report.pdf, got %q", resFile.Name)
	}
	if resFile.MimeType != "application/pdf" {
		t.Errorf("expected mimeType application/pdf, got %q", resFile.MimeType)
	}
	if resFile.ByteCount != len("%PDF-1.4 test") {
		t.Errorf("expected byteCount %d, got %d", len("%PDF-1.4 test"), resFile.ByteCount)
	}

	// 登记目录成功
	resDir, err := b.RegisterPathAttachment(localCtx, subDir, "")
	if err != nil {
		t.Fatalf("RegisterPathAttachment dir failed: %v", err)
	}
	if resDir.Name != "docs" {
		t.Errorf("expected dir name docs, got %q", resDir.Name)
	}
	if resDir.MimeType != "inode/directory" {
		t.Errorf("expected dir mimeType inode/directory, got %q", resDir.MimeType)
	}
	if resDir.ByteCount != 0 {
		t.Errorf("expected dir byteCount 0, got %d", resDir.ByteCount)
	}

	// 外部记录不过期也不影响上传配额
	currentTime := time.Now().Add(2 * time.Hour)
	b.SetClock(func() time.Time { return currentTime })
	if cleaned := b.attachments.cleanupExpired(); cleaned != 0 {
		t.Fatalf("expected 0 expired external attachments, got %d", cleaned)
	}
	if _, ok := b.attachments.get(resFile.AttachmentID); !ok {
		t.Fatal("expected external file attachment to remain in store after expiry window")
	}
	if _, ok := b.attachments.get(resDir.AttachmentID); !ok {
		t.Fatal("expected external dir attachment to remain in store after expiry window")
	}
}

// (b) 发送带路径附件的消息后，消息 MediaRef.Path 等于原路径、media 目录里没有副本、原文件仍在。
// (c) runHarness 构造的 Turn 的 AdditionalDirs 含文件所在目录和文件夹本身，提示词含原路径。
func TestPathAttachment_SendAndHarnessAdditionalDirs(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	workDir := t.TempDir()
	extDir := t.TempDir()

	extFile := filepath.Join(extDir, "notes.txt")
	if err := os.WriteFile(extFile, []byte("hello path attachment"), 0600); err != nil {
		t.Fatal(err)
	}
	extSubFile := filepath.Join(extDir, "second.txt")
	if err := os.WriteFile(extSubFile, []byte("second"), 0600); err != nil {
		t.Fatal(err)
	}
	extFolder := filepath.Join(t.TempDir(), "attached-folder")
	if err := os.MkdirAll(extFolder, 0755); err != nil {
		t.Fatal(err)
	}
	workFile := filepath.Join(workDir, "inside.txt")
	if err := os.WriteFile(workFile, []byte("in workdir"), 0600); err != nil {
		t.Fatal(err)
	}

	hub := NewStreamHub(StreamHubOptions{})
	defer hub.Close()
	b := NewMemoryBackend(hub)
	defer b.Close()
	b.SetDataDir(dataDir)

	fakeH := &persistMediaTestHarness{startedCh: make(chan struct{}, 2)}
	b.RegisterHarness(fakeH)
	b.AddProject(wire.ProjectSummary{ID: "proj-path", Name: "path-proj", Path: workDir})

	thRes, err := b.CreateThread(ctx, wire.ThreadCreateParams{
		ProjectID: "proj-path",
		ActionID:  newUUID(),
	})
	if err != nil {
		t.Fatalf("CreateThread failed: %v", err)
	}
	thID := thRes.ThreadID

	localCtx := WithLocalUpload(ctx)
	att1, err := b.RegisterPathAttachment(localCtx, extFile, "")
	if err != nil {
		t.Fatalf("RegisterPathAttachment extFile failed: %v", err)
	}
	att2, err := b.RegisterPathAttachment(localCtx, extSubFile, "")
	if err != nil {
		t.Fatalf("RegisterPathAttachment extSubFile failed: %v", err)
	}
	attDir, err := b.RegisterPathAttachment(localCtx, extFolder, "")
	if err != nil {
		t.Fatalf("RegisterPathAttachment extFolder failed: %v", err)
	}
	attWork, err := b.RegisterPathAttachment(localCtx, workFile, "")
	if err != nil {
		t.Fatalf("RegisterPathAttachment workFile failed: %v", err)
	}

	sendRes, err := b.SendMessage(ctx, wire.SendMessageParams{
		ThreadID:    thID,
		Text:        "检查这些路径附件",
		ActionID:    newUUID(),
		Attachments: []string{att1.AttachmentID, att2.AttachmentID, attDir.AttachmentID, attWork.AttachmentID},
	})
	if err != nil {
		t.Fatalf("SendMessage failed: %v", err)
	}

	waitMediaTurn(t, fakeH.startedCh)
	waitThreadIdle(t, b, ctx, thID)

	// 检查消息 MediaRef.Path 等于原路径
	hist, err := b.ThreadHistory(ctx, wire.HistoryParams{ThreadID: thID})
	if err != nil {
		t.Fatalf("ThreadHistory failed: %v", err)
	}
	var userMsg *wire.ThreadMessage
	for i := range hist.Messages {
		if hist.Messages[i].ID == *sendRes.MessageID {
			userMsg = &hist.Messages[i]
			break
		}
	}
	if userMsg == nil {
		t.Fatal("user message not found in history")
	}
	if len(userMsg.Media) != 4 {
		t.Fatalf("expected 4 MediaRefs, got %d", len(userMsg.Media))
	}
	wantPaths := []string{extFile, extSubFile, extFolder, workFile}
	for i, want := range wantPaths {
		if userMsg.Media[i].Path != want {
			t.Errorf("Media[%d].Path = %q, want %q", i, userMsg.Media[i].Path, want)
		}
	}

	// 检查会话 media 目录没有副本
	threadMediaDir := filepath.Join(dataDir, "media", thID)
	if entries, err := os.ReadDir(threadMediaDir); err == nil && len(entries) > 0 {
		t.Fatalf("expected no media copies in %s, got %d entries", threadMediaDir, len(entries))
	}

	// 检查原文件与文件夹仍在
	for _, p := range wantPaths {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("expected original path %q to still exist: %v", p, err)
		}
	}

	// 检查 Turn.AdditionalDirs 与 Prompt
	turn := fakeH.getLastTurn()
	wantAdditional := []string{extDir, extFolder}
	if !slices.Equal(turn.AdditionalDirs, wantAdditional) {
		t.Fatalf("Turn.AdditionalDirs = %v, want %v", turn.AdditionalDirs, wantAdditional)
	}
	for _, p := range wantPaths {
		if !strings.Contains(turn.Prompt, p) {
			t.Errorf("Turn.Prompt missing path %q: %s", p, turn.Prompt)
		}
	}
	if !strings.Contains(turn.Prompt, extFolder+"（文件夹）") {
		t.Errorf("Turn.Prompt missing folder annotation for %q: %s", extFolder, turn.Prompt)
	}
	if len(turn.Images) != 4 {
		t.Fatalf("expected 4 paths in Turn.Images, got %d: %v", len(turn.Images), turn.Images)
	}
}

// (d) 排队后出队、重启恢复排队附件仍是原路径。
func TestPathAttachment_QueueDequeueAndRestartRecovery(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "mcode.db")
	extDir := t.TempDir()
	queuedFile := filepath.Join(extDir, "queued.md")
	if err := os.WriteFile(queuedFile, []byte("# queued"), 0600); err != nil {
		t.Fatal(err)
	}
	queuedFolder := filepath.Join(t.TempDir(), "queued-dir")
	if err := os.MkdirAll(queuedFolder, 0755); err != nil {
		t.Fatal(err)
	}

	s, err := store.OpenTestPath(dbPath)
	if err != nil {
		t.Fatalf("open store failed: %v", err)
	}
	defer s.Close()

	hub1 := NewStreamHub(StreamHubOptions{})
	defer hub1.Close()
	b1 := NewMemoryBackend(hub1)
	b1.SetDataDir(dataDir)
	if err := b1.AttachStore(ctx, s); err != nil {
		t.Fatalf("attach store failed: %v", err)
	}

	started1 := make(chan struct{}, 2)
	release1 := make(chan struct{}, 2)
	h1 := &persistMediaTestHarness{startedCh: started1, releaseCh: release1}
	b1.RegisterHarness(h1)
	b1.AddProject(wire.ProjectSummary{ID: "proj-q", Name: "q-proj", Path: t.TempDir()})

	thRes, err := b1.CreateThread(ctx, wire.ThreadCreateParams{
		ProjectID: "proj-q",
		ActionID:  newUUID(),
	})
	if err != nil {
		t.Fatalf("CreateThread failed: %v", err)
	}
	thID := thRes.ThreadID

	// 第 1 轮占住会话，让后续消息进入队列
	if _, err := b1.SendMessage(ctx, wire.SendMessageParams{
		ThreadID: thID,
		Text:     "first turn",
		ActionID: newUUID(),
	}); err != nil {
		t.Fatalf("SendMessage 1 failed: %v", err)
	}
	waitMediaTurn(t, started1)

	localCtx := WithLocalUpload(ctx)
	attAuto, err := b1.RegisterPathAttachment(localCtx, queuedFile, "")
	if err != nil {
		t.Fatalf("RegisterPathAttachment queuedFile failed: %v", err)
	}

	// 排队 1：自动出队消费
	if _, err := b1.SendMessage(ctx, wire.SendMessageParams{
		ThreadID:    thID,
		Text:        "auto dequeue path",
		WhenRunning: "queue",
		Attachments: []string{attAuto.AttachmentID},
		ActionID:    newUUID(),
	}); err != nil {
		t.Fatalf("SendMessage queue 1 failed: %v", err)
	}

	// 释放第 1 轮，等待第 2 轮自动出队并完成后再验证
	release1 <- struct{}{}
	waitMediaTurn(t, started1)
	release1 <- struct{}{}
	waitThreadIdle(t, b1, ctx, thID)

	turns1 := h1.getTurns()
	if len(turns1) != 2 {
		t.Fatalf("expected 2 turns before restart, got %d", len(turns1))
	}
	if !slices.Equal(turns1[1].Images, []string{queuedFile}) {
		t.Fatalf("auto-dequeued turn.Images = %v, want [%s]", turns1[1].Images, queuedFile)
	}
	if !slices.Equal(turns1[1].AdditionalDirs, []string{extDir}) {
		t.Fatalf("auto-dequeued turn.AdditionalDirs = %v, want [%s]", turns1[1].AdditionalDirs, extDir)
	}

	// 占住新一轮并排队重启测试项
	if _, err := b1.SendMessage(ctx, wire.SendMessageParams{
		ThreadID: thID,
		Text:     "block before restart",
		ActionID: newUUID(),
	}); err != nil {
		t.Fatalf("SendMessage block failed: %v", err)
	}
	waitMediaTurn(t, started1)

	attPersist, err := b1.RegisterPathAttachment(localCtx, queuedFolder, "")
	if err != nil {
		t.Fatalf("RegisterPathAttachment queuedFolder failed: %v", err)
	}
	if _, err := b1.SendMessage(ctx, wire.SendMessageParams{
		ThreadID:    thID,
		Text:        "persisted queue item",
		WhenRunning: "queue",
		Attachments: []string{attPersist.AttachmentID},
		ActionID:    newUUID(),
	}); err != nil {
		t.Fatalf("SendMessage queue persist failed: %v", err)
	}
	b1.Close()

	// 重启并从 store 恢复
	hub2 := NewStreamHub(StreamHubOptions{})
	defer hub2.Close()
	b2 := NewMemoryBackend(hub2)
	b2.SetDataDir(dataDir)
	if err := b2.AttachStore(ctx, s); err != nil {
		t.Fatalf("attach store to b2 failed: %v", err)
	}
	defer b2.Close()

	h2 := &persistMediaTestHarness{startedCh: make(chan struct{}, 1)}
	b2.RegisterHarness(h2)

	// 推进时钟后清理，确保重启恢复的 external 排队附件不会被过期清理
	b2.SetClock(func() time.Time { return time.Now().Add(3 * time.Hour) })
	if cleaned := b2.attachments.cleanupExpired(); cleaned != 0 {
		t.Fatalf("expected 0 cleaned after restart, got %d", cleaned)
	}

	qList, err := b2.QueueList(ctx, thID)
	if err != nil {
		t.Fatalf("QueueList after restart failed: %v", err)
	}
	if len(qList.FollowUps) == 0 {
		t.Fatal("expected restored follow-up after restart")
	}
	lastFU := qList.FollowUps[len(qList.FollowUps)-1]
	if _, err := b2.QueueSendNow(ctx, wire.ThreadsQueueSendNowParams{
		ThreadID:   thID,
		FollowUpID: lastFU.ID,
		ActionID:   newUUID(),
	}); err != nil {
		t.Fatalf("QueueSendNow after restart failed: %v", err)
	}

	waitMediaTurn(t, h2.startedCh)
	waitThreadIdle(t, b2, ctx, thID)

	turnAfterRestart := h2.getLastTurn()
	if !slices.Equal(turnAfterRestart.Images, []string{queuedFolder}) {
		t.Fatalf("restarted turn.Images = %v, want [%s]", turnAfterRestart.Images, queuedFolder)
	}
	if !slices.Equal(turnAfterRestart.AdditionalDirs, []string{queuedFolder}) {
		t.Fatalf("restarted turn.AdditionalDirs = %v, want [%s]", turnAfterRestart.AdditionalDirs, queuedFolder)
	}
	if _, err := os.Stat(queuedFile); err != nil {
		t.Fatalf("expected queuedFile to still exist: %v", err)
	}
	if _, err := os.Stat(queuedFolder); err != nil {
		t.Fatalf("expected queuedFolder to still exist: %v", err)
	}
}

// (e) ThreadsMediaRead 读路径附件返回原文件内容，原文件删除后返回 ResourceNotFound，目录返回 InvalidParams。
func TestPathAttachment_ThreadsMediaRead(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "mcode.db")
	srcDir := t.TempDir()

	pngBytes := makeTestPNG(24, 16)
	imgPath := filepath.Join(srcDir, "origin.png")
	if err := os.WriteFile(imgPath, pngBytes, 0600); err != nil {
		t.Fatal(err)
	}
	dirPath := filepath.Join(srcDir, "folder")
	if err := os.MkdirAll(dirPath, 0755); err != nil {
		t.Fatal(err)
	}

	s, err := store.OpenTestPath(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	hub := NewStreamHub(StreamHubOptions{})
	defer hub.Close()
	b := NewMemoryBackend(hub)
	b.SetDataDir(dataDir)
	if err := b.AttachStore(ctx, s); err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	h := &persistMediaTestHarness{startedCh: make(chan struct{}, 1)}
	b.RegisterHarness(h)
	b.AddProject(wire.ProjectSummary{ID: "proj-read", Name: "read-proj", Path: t.TempDir()})
	thRes, err := b.CreateThread(ctx, wire.ThreadCreateParams{ProjectID: "proj-read", ActionID: newUUID()})
	if err != nil {
		t.Fatal(err)
	}

	localCtx := WithLocalUpload(ctx)
	imgAtt, err := b.RegisterPathAttachment(localCtx, imgPath, "")
	if err != nil {
		t.Fatal(err)
	}
	dirAtt, err := b.RegisterPathAttachment(localCtx, dirPath, "")
	if err != nil {
		t.Fatal(err)
	}

	sendRes, err := b.SendMessage(ctx, wire.SendMessageParams{
		ThreadID:    thRes.ThreadID,
		Text:        "read media",
		ActionID:    newUUID(),
		Attachments: []string{imgAtt.AttachmentID, dirAtt.AttachmentID},
	})
	if err != nil {
		t.Fatal(err)
	}
	waitMediaTurn(t, h.startedCh)
	waitThreadIdle(t, b, ctx, thRes.ThreadID)

	// 读取原文件内容
	readFull, err := b.ThreadsMediaRead(ctx, wire.ThreadsMediaReadParams{
		ThreadID:  thRes.ThreadID,
		MessageID: *sendRes.MessageID,
		MediaID:   imgAtt.AttachmentID,
		Variant:   wire.MediaVariantFull,
	})
	if err != nil {
		t.Fatalf("ThreadsMediaRead full failed: %v", err)
	}
	gotBytes, err := base64.StdEncoding.DecodeString(readFull.Base64)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotBytes) != string(pngBytes) {
		t.Fatalf("decoded bytes mismatch: got %d bytes, want %d bytes", len(gotBytes), len(pngBytes))
	}

	// 图片路径附件也支持缩略图
	readThumb, err := b.ThreadsMediaRead(ctx, wire.ThreadsMediaReadParams{
		ThreadID:  thRes.ThreadID,
		MessageID: *sendRes.MessageID,
		MediaID:   imgAtt.AttachmentID,
		Variant:   wire.MediaVariantThumb,
	})
	if err != nil {
		t.Fatalf("ThreadsMediaRead thumb failed: %v", err)
	}
	if readThumb.MimeType != "image/jpeg" {
		t.Errorf("expected thumb mimeType image/jpeg, got %q", readThumb.MimeType)
	}

	// 目录路径附件返回 InvalidParams
	if _, err := b.ThreadsMediaRead(ctx, wire.ThreadsMediaReadParams{
		ThreadID:  thRes.ThreadID,
		MessageID: *sendRes.MessageID,
		MediaID:   dirAtt.AttachmentID,
		Variant:   wire.MediaVariantFull,
	}); err == nil {
		t.Fatal("expected directory read to fail")
	} else if rpcErr, ok := err.(*wire.RPCError); !ok || rpcErr.Code != wire.InvalidParams {
		t.Fatalf("expected InvalidParams for directory read, got %v", err)
	}

	// 删除原文件后返回 ResourceNotFound 且消息含「原文件已不存在」
	if err := os.Remove(imgPath); err != nil {
		t.Fatal(err)
	}
	if _, err := b.ThreadsMediaRead(ctx, wire.ThreadsMediaReadParams{
		ThreadID:  thRes.ThreadID,
		MessageID: *sendRes.MessageID,
		MediaID:   imgAtt.AttachmentID,
		Variant:   wire.MediaVariantFull,
	}); err == nil {
		t.Fatal("expected missing original file to fail")
	} else if rpcErr, ok := err.(*wire.RPCError); !ok || rpcErr.Code != wire.ErrCodeResourceNotFound || !strings.Contains(rpcErr.Message, "原文件已不存在") {
		t.Fatalf("expected ResourceNotFound with '原文件已不存在', got %v", err)
	}
}

// (f) 分叉会话不复制路径附件，并保留 MediaRef.Path（含 store 持久化与重启恢复）。
func TestPathAttachment_BranchThreadDoesNotCopy(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "mcode.db")
	srcFile := filepath.Join(t.TempDir(), "spec.txt")
	if err := os.WriteFile(srcFile, []byte("spec content"), 0600); err != nil {
		t.Fatal(err)
	}

	s, err := store.OpenTestPath(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	hub := NewStreamHub(StreamHubOptions{})
	defer hub.Close()
	b := NewMemoryBackend(hub)
	b.SetDataDir(dataDir)
	if err := b.AttachStore(ctx, s); err != nil {
		t.Fatal(err)
	}

	h := &persistMediaTestHarness{startedCh: make(chan struct{}, 1)}
	b.RegisterHarness(h)
	b.AddProject(wire.ProjectSummary{ID: "proj-branch", Name: "branch-proj", Path: t.TempDir()})
	thRes, err := b.CreateThread(ctx, wire.ThreadCreateParams{ProjectID: "proj-branch", ActionID: newUUID()})
	if err != nil {
		t.Fatal(err)
	}

	att, err := b.RegisterPathAttachment(WithLocalUpload(ctx), srcFile, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.SendMessage(ctx, wire.SendMessageParams{
		ThreadID:    thRes.ThreadID,
		Text:        "before branch",
		ActionID:    newUUID(),
		Attachments: []string{att.AttachmentID},
	}); err != nil {
		t.Fatal(err)
	}
	waitMediaTurn(t, h.startedCh)
	waitThreadIdle(t, b, ctx, thRes.ThreadID)

	hist, err := b.ThreadHistory(ctx, wire.HistoryParams{ThreadID: thRes.ThreadID})
	if err != nil {
		t.Fatal(err)
	}
	var assistantMsgID string
	for i := len(hist.Messages) - 1; i >= 0; i-- {
		m := hist.Messages[i]
		if m.Role == "assistant" && m.IsFinalResponse != nil && *m.IsFinalResponse {
			assistantMsgID = m.ID
			break
		}
	}
	if assistantMsgID == "" {
		t.Fatalf("expected completed assistant final response in history: %+v", hist.Messages)
	}

	branchRes, err := b.BranchThread(ctx, wire.ThreadsBranchParams{
		ThreadID:  thRes.ThreadID,
		MessageID: assistantMsgID,
		ActionID:  newUUID(),
	})
	if err != nil {
		t.Fatalf("BranchThread failed: %v", err)
	}

	// 新会话 media 目录没有副本
	newMediaDir := filepath.Join(dataDir, "media", branchRes.ThreadID)
	if _, err := os.Stat(newMediaDir); !os.IsNotExist(err) {
		t.Fatalf("expected no media dir %q for branched thread, stat err: %v", newMediaDir, err)
	}

	// 分叉会话消息保留 MediaRef.Path
	bHist, err := b.ThreadHistory(ctx, wire.HistoryParams{ThreadID: branchRes.ThreadID})
	if err != nil {
		t.Fatal(err)
	}
	if len(bHist.Messages) == 0 || len(bHist.Messages[0].Media) != 1 || bHist.Messages[0].Media[0].Path != srcFile {
		t.Fatalf("expected branched message Media[0].Path=%q, got %+v", srcFile, bHist.Messages)
	}
	b.Close()

	// 重启恢复后消息 MediaRef.Path 仍在
	hub2 := NewStreamHub(StreamHubOptions{})
	defer hub2.Close()
	b2 := NewMemoryBackend(hub2)
	b2.SetDataDir(dataDir)
	if err := b2.AttachStore(ctx, s); err != nil {
		t.Fatal(err)
	}
	defer b2.Close()

	reloaded, err := b2.ThreadHistory(ctx, wire.HistoryParams{ThreadID: branchRes.ThreadID})
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Messages) == 0 || len(reloaded.Messages[0].Media) != 1 || reloaded.Messages[0].Media[0].Path != srcFile {
		t.Fatalf("expected reloaded branched message Media[0].Path=%q, got %+v", srcFile, reloaded.Messages)
	}
}
