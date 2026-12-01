package mcodeui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mcode/internal/testenv"
)

// TestComposerDraftsSaveLoadRoundTrip 验证 composer-drafts.json 的保存与读取往返。
func TestComposerDraftsSaveLoadRoundTrip(t *testing.T) {
	dataDir := settingsTestDir(t)
	t.Setenv("MCODE_DATA", dataDir)
	t.Cleanup(waitUIStateWrites)
	testenv.TempHome(t)

	want := map[string]composerDraftRecord{
		"t1": {Text: "草稿A"},
		"":   {Text: "新会话草稿"},
	}
	if err := saveComposerDrafts(want); err != nil {
		t.Fatalf("saveComposerDrafts failed: %v", err)
	}
	path := filepath.Join(dataDir, composerDraftsFileName)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("expected %s written: %v", composerDraftsFileName, err)
	}
	if !strings.Contains(string(raw), `"drafts"`) || !strings.Contains(string(raw), `"text"`) {
		t.Fatalf(`磁盘结构应为 {"drafts": {id: {"text": ...}}}, got %s`, raw)
	}
	got := loadComposerDrafts()
	if len(got) != len(want) || got["t1"].Text != "草稿A" || got[""].Text != "新会话草稿" {
		t.Fatalf("loadComposerDrafts = %+v, want %+v", got, want)
	}

	// 清空草稿也要写出文件（而不是删文件）
	if err := saveComposerDrafts(map[string]composerDraftRecord{}); err != nil {
		t.Fatalf("saveComposerDrafts(empty) failed: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("空 map 也应写出文件: %v", err)
	}
	if got := loadComposerDrafts(); len(got) != 0 {
		t.Fatalf("清空后应读回空 map, got %+v", got)
	}
}

// TestComposerDraftsLoadMissingOrCorrupt 验证草稿文件缺失或损坏时回落到空 map。
func TestComposerDraftsLoadMissingOrCorrupt(t *testing.T) {
	dataDir := settingsTestDir(t)
	t.Setenv("MCODE_DATA", dataDir)
	t.Cleanup(waitUIStateWrites)
	testenv.TempHome(t)

	got := loadComposerDrafts()
	if got == nil || len(got) != 0 {
		t.Fatalf("缺失文件时应返回可写的空 map, got %+v", got)
	}
	if err := os.WriteFile(filepath.Join(dataDir, composerDraftsFileName), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := loadComposerDrafts(); got == nil || len(got) != 0 {
		t.Fatalf("损坏文件时应返回空 map, got %+v", got)
	}
}

// TestComposerDraftsStashTakeClear 验证草稿表写入/读取/清空语义与附件过滤。
func TestComposerDraftsStashTakeClear(t *testing.T) {
	t.Setenv("MCODE_DATA", t.TempDir())
	t.Cleanup(waitUIStateWrites)
	testenv.TempHome(t)
	s := newChatState(NewFakeClient())
	t.Cleanup(s.close)

	withID := composerAttachment{LocalID: "loc-1", ID: "up-1", Name: "a.txt"}
	empty := composerAttachment{LocalID: "loc-2", Name: "empty.txt"}
	withData := composerAttachment{LocalID: "loc-3", RetryData: []byte("data"), Err: "boom", Name: "c.txt"}

	s.mu.Lock()
	defer s.mu.Unlock()

	// 空白文本且没有有效附件：不留下条目
	s.stashDraftLocked("t1", "   ", []composerAttachment{empty}, nil)
	if _, ok := s.drafts["t1"]; ok {
		t.Fatalf("空草稿不应留下条目: %+v", s.drafts["t1"])
	}
	// 文本 + 附件：只保留有本地数据、路径或后端 ID 的附件
	s.stashDraftLocked("t1", "草稿A", []composerAttachment{withID, empty, withData}, nil)
	entry := s.drafts["t1"]
	if entry.Text != "草稿A" || len(entry.Attachments) != 2 || entry.Attachments[0].ID != "up-1" || entry.Attachments[1].LocalID != "loc-3" {
		t.Fatalf("stashDraftLocked = %+v, want 文本 + up-1 与 loc-3", entry)
	}
	// 已有草稿后清空文本且没有附件：删除条目
	s.stashDraftLocked("t1", "", nil, nil)
	if _, ok := s.drafts["t1"]; ok {
		t.Fatal("清空后不应保留条目")
	}
	// take 返回附件切片拷贝，缺失条目返回零值
	s.stashDraftLocked("t2", "草稿B", []composerAttachment{withID}, nil)
	d := s.takeDraftLocked("t2")
	if d.Text != "草稿B" || len(d.Attachments) != 1 {
		t.Fatalf("takeDraftLocked = %+v", d)
	}
	d.Attachments[0].Name = "changed"
	if s.drafts["t2"].Attachments[0].Name != "a.txt" {
		t.Fatal("takeDraftLocked 应返回附件切片拷贝")
	}
	s.clearDraftLocked("t2")
	if _, ok := s.drafts["t2"]; ok {
		t.Fatal("clearDraftLocked 应删除条目")
	}
	if d2 := s.takeDraftLocked("t2"); d2.Text != "" || d2.Attachments != nil {
		t.Fatalf("缺失条目应返回零值, got %+v", d2)
	}
}

// TestComposerDraftsSwapOnSelectThread 验证切换会话时草稿互不串台。
func TestComposerDraftsSwapOnSelectThread(t *testing.T) {
	t.Setenv("MCODE_DATA", t.TempDir())
	t.Cleanup(waitUIStateWrites)
	testenv.TempHome(t)
	s := newChatState(NewFakeClient())
	t.Cleanup(s.close)

	s.mu.Lock()
	s.selectedThreadID = "t1"
	s.draft = "草稿A"
	s.mu.Unlock()

	s.selectThread("t2")

	s.mu.Lock()
	if s.drafts["t1"].Text != "草稿A" {
		s.mu.Unlock()
		t.Fatalf("切换前应把 t1 的草稿写回草稿表: %+v", s.drafts)
	}
	if s.pendingDraftFill == nil || *s.pendingDraftFill != "" {
		fill := ""
		if s.pendingDraftFill != nil {
			fill = *s.pendingDraftFill
		}
		s.mu.Unlock()
		t.Fatalf("切到无草稿会话应回填空文本以清空输入框, got %q", fill)
	}
	s.draft, _ = s.consumePendingDraftFillLocked()
	s.draft = "草稿B"
	s.mu.Unlock()

	s.selectThread("t1")

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drafts["t2"].Text != "草稿B" {
		t.Fatalf("切换前应把 t2 的草稿写回草稿表: %+v", s.drafts)
	}
	if s.pendingDraftFill == nil || *s.pendingDraftFill != "草稿A" {
		fill := ""
		if s.pendingDraftFill != nil {
			fill = *s.pendingDraftFill
		}
		t.Fatalf("切回 t1 应回填草稿A, got %q", fill)
	}
}

func TestComposerDraftNoteSkipsRetainForRegularThread(t *testing.T) {
	fake, s := newPendingTestState(t)
	for _, text := range []string{"草稿", "草稿更新", ""} {
		s.noteComposerDraft("t1", text)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.retainThreadCalls) != 0 {
		t.Fatalf("普通会话输入不应请求转正，got %v", fake.retainThreadCalls)
	}
}

// TestComposerDraftNoteUpdatesMemoryAndSkipsWriteWhenDisabled 验证 noteComposerDraft 更新内存草稿
// 并保留附件；未开启持久化时防抖结束后也不写文件。
func TestComposerDraftNoteUpdatesMemoryAndSkipsWriteWhenDisabled(t *testing.T) {
	origDebounce := composerDraftSaveDebounce
	composerDraftSaveDebounce = 25 * time.Millisecond
	t.Cleanup(func() { composerDraftSaveDebounce = origDebounce })
	dataDir := settingsTestDir(t)
	t.Setenv("MCODE_DATA", dataDir)
	t.Cleanup(waitUIStateWrites)
	testenv.TempHome(t)
	s := newChatState(NewFakeClient())
	t.Cleanup(s.close)

	s.mu.Lock()
	s.drafts["t1"] = composerDraft{Text: "旧草稿", Attachments: []composerAttachment{{LocalID: "loc-1", ID: "up-1", Name: "a.txt"}}}
	s.mu.Unlock()

	s.noteComposerDraft("t1", "新草稿")
	// 文本与已记录相同时是空操作
	s.noteComposerDraft("t1", "新草稿")

	s.mu.Lock()
	entry := s.drafts["t1"]
	s.mu.Unlock()
	if entry.Text != "新草稿" || len(entry.Attachments) != 1 || entry.Attachments[0].ID != "up-1" {
		t.Fatalf("noteComposerDraft 应更新文本并保留附件, got %+v", entry)
	}

	// 等防抖窗口过去，持久化关闭时不应写出文件
	time.Sleep(composerDraftSaveDebounce + 30*time.Millisecond)
	if _, err := os.Stat(filepath.Join(dataDir, composerDraftsFileName)); !os.IsNotExist(err) {
		t.Fatalf("持久化关闭时不应写出草稿文件, stat err = %v", err)
	}
}

// TestComposerDraftPersistWhenEnabled 验证开启持久化后草稿会写入 composer-drafts.json。
func TestComposerDraftPersistWhenEnabled(t *testing.T) {
	dataDir := settingsTestDir(t)
	t.Setenv("MCODE_DATA", dataDir)
	t.Cleanup(waitUIStateWrites)
	testenv.TempHome(t)
	s := newChatState(NewFakeClient())
	WithUIStatePersistence()(s)
	t.Cleanup(s.close)

	s.noteComposerDraft("t7", "持久化草稿")
	s.persistDraftsAsync()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if got := loadComposerDrafts(); got["t7"].Text == "持久化草稿" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("草稿应写入 composer-drafts.json, got %+v", loadComposerDrafts())
}

// TestComposerDraftFlushOnClose 验证关窗时把当前输入框文本同步落盘。
func TestComposerDraftFlushOnClose(t *testing.T) {
	t.Setenv("MCODE_DATA", t.TempDir())
	t.Cleanup(waitUIStateWrites)
	testenv.TempHome(t)
	s := newChatState(NewFakeClient())
	WithUIStatePersistence()(s)

	s.mu.Lock()
	s.selectedThreadID = "t9"
	s.draft = "关闭前草稿"
	s.mu.Unlock()

	s.close()

	if got := loadComposerDrafts(); got["t9"].Text != "关闭前草稿" {
		t.Fatalf("关窗应同步落盘当前会话草稿, got %+v", got)
	}
}

func makeDraftTestPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode failed: %v", err)
	}
	return buf.Bytes()
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// TestComposerDraftAttachmentsSurviveRestart 验证草稿附件跨重启持久化、重上传、blob 清理与旧格式兼容。
func TestComposerDraftAttachmentsSurviveRestart(t *testing.T) {
	t.Run("TextAndAttachmentsRoundTripAndPrune", func(t *testing.T) {
		dataDir := settingsTestDir(t)
		t.Setenv("MCODE_DATA", dataDir)
		t.Cleanup(waitUIStateWrites)
		testenv.TempHome(t)

		textBytes := []byte("pasted plain text draft")
		pngBytes := makeDraftTestPNG(t)

		s1 := newChatState(NewFakeClient())
		WithUIStatePersistence()(s1)
		t.Cleanup(s1.close)

		s1.mu.Lock()
		s1.selectedThreadID = "t-restart"
		s1.draft = "草稿正文"
		s1.attachments = []composerAttachment{
			{
				LocalID:     "loc-txt",
				ID:          "old-up-txt",
				Name:        "pasted.txt",
				MimeType:    "text/plain",
				Size:        len(textBytes),
				RetryData:   textBytes,
				ContextKind: contextKindText,
				PreviewText: string(textBytes),
			},
			{
				LocalID:   "loc-png",
				ID:        "old-up-png",
				Name:      "shot.png",
				MimeType:  "image/png",
				Size:      len(pngBytes),
				Thumb:     attachmentThumbnail("image/png", pngBytes),
				Data:      pngBytes,
				RetryData: pngBytes,
			},
		}
		s1.mu.Unlock()
		s1.flushComposerDrafts()

		blobDir := filepath.Join(dataDir, composerDraftAttachmentsDirName)
		txtBlob := filepath.Join(blobDir, sha256Hex(textBytes))
		pngBlob := filepath.Join(blobDir, sha256Hex(pngBytes))
		if _, err := os.Stat(txtBlob); err != nil {
			t.Fatalf("expected text blob %s: %v", txtBlob, err)
		}
		if _, err := os.Stat(pngBlob); err != nil {
			t.Fatalf("expected png blob %s: %v", pngBlob, err)
		}

		fake2 := NewFakeClient()
		s2 := newChatState(fake2)
		WithUIStatePersistence()(s2)
		t.Cleanup(s2.close)
		applyComposerDrafts(s2, loadComposerDrafts())

		fake2.mu.Lock()
		if len(fake2.uploadCalls) != 0 {
			fake2.mu.Unlock()
			t.Fatalf("重启恢复草稿时不应立即上传，got %d", len(fake2.uploadCalls))
		}
		fake2.mu.Unlock()

		s2.mu.Lock()
		restored := s2.drafts["t-restart"]
		s2.mu.Unlock()
		if restored.Text != "草稿正文" {
			t.Fatalf("restored text = %q, want %q", restored.Text, "草稿正文")
		}
		if len(restored.Attachments) != 2 {
			t.Fatalf("restored attachments len = %d, want 2", len(restored.Attachments))
		}
		attTxt := restored.Attachments[0]
		if attTxt.Name != "pasted.txt" || attTxt.MimeType != "text/plain" || attTxt.Size != len(textBytes) || !bytes.Equal(attTxt.RetryData, textBytes) {
			t.Fatalf("restored text attachment mismatch: %+v", attTxt)
		}
		if attTxt.ID != "" {
			t.Fatalf("restored text attachment should not carry old ID, got %q", attTxt.ID)
		}
		attPNG := restored.Attachments[1]
		if attPNG.Name != "shot.png" || attPNG.MimeType != "image/png" || attPNG.Size != len(pngBytes) || !bytes.Equal(attPNG.RetryData, pngBytes) || !bytes.Equal(attPNG.Data, pngBytes) {
			t.Fatalf("restored png attachment mismatch: %+v", attPNG)
		}
		if attPNG.Thumb == nil {
			t.Fatal("restored png Thumb should not be nil")
		}
		if attPNG.ID != "" {
			t.Fatalf("restored png attachment should not carry old ID, got %q", attPNG.ID)
		}

		// 发送恢复后的草稿应上传获取新 ID。
		s2.selectThread("t-restart")
		s2.sendMessage("草稿正文")
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			fake2.mu.Lock()
			sent := len(fake2.sendWithAttachCalls)
			fake2.mu.Unlock()
			s2.mu.Lock()
			sending := s2.sending
			s2.mu.Unlock()
			if sent == 1 && !sending {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		fake2.mu.Lock()
		if len(fake2.uploadCalls) != 2 || len(fake2.sendWithAttachCalls) != 1 {
			fake2.mu.Unlock()
			t.Fatalf("expected 2 uploads & 1 send after sending restored draft, got upload=%d send=%d", len(fake2.uploadCalls), len(fake2.sendWithAttachCalls))
		}
		sentIDs := fake2.sendWithAttachCalls[0].AttachmentIDs
		fake2.mu.Unlock()
		if len(sentIDs) != 2 || sentIDs[0] == "old-up-txt" || sentIDs[1] == "old-up-png" {
			t.Fatalf("expected fresh IDs on send, got %v", sentIDs)
		}

		// 删除附件并重新落盘后，孤立的 blob 文件应被清理。
		s2.mu.Lock()
		s2.sentDraft = nil
		s2.draft = ""
		s2.mu.Unlock()
		s2.clearContextDrafts()
		s2.flushComposerDrafts()
		entries, err := os.ReadDir(blobDir)
		if err != nil && !os.IsNotExist(err) {
			t.Fatalf("ReadDir(%s) failed: %v", blobDir, err)
		}
		if len(entries) != 0 {
			t.Fatalf("expected orphaned blobs pruned, remaining=%d", len(entries))
		}
	})

	t.Run("AttachmentOnlyDraftSurvives", func(t *testing.T) {
		dataDir := settingsTestDir(t)
		t.Setenv("MCODE_DATA", dataDir)
		t.Cleanup(waitUIStateWrites)
		testenv.TempHome(t)

		payload := []byte("attachment without text")
		s1 := newChatState(NewFakeClient())
		WithUIStatePersistence()(s1)
		t.Cleanup(s1.close)

		s1.mu.Lock()
		s1.selectedThreadID = "t-only-att"
		s1.draft = ""
		s1.attachments = []composerAttachment{{
			LocalID:   "loc-only",
			ID:        "up-only",
			Name:      "only.txt",
			MimeType:  "text/plain",
			Size:      len(payload),
			RetryData: payload,
		}}
		s1.mu.Unlock()
		s1.flushComposerDrafts()

		s2 := newChatState(nil)
		WithUIStatePersistence()(s2)
		t.Cleanup(s2.close)
		applyComposerDrafts(s2, loadComposerDrafts())

		s2.mu.Lock()
		d := s2.drafts["t-only-att"]
		s2.mu.Unlock()
		if d.Text != "" || len(d.Attachments) != 1 {
			t.Fatalf("attachment-only draft not restored: %+v", d)
		}
		if d.Attachments[0].Name != "only.txt" || !bytes.Equal(d.Attachments[0].RetryData, payload) {
			t.Fatalf("attachment-only payload mismatch: %+v", d.Attachments[0])
		}
	})

	t.Run("LegacyTextOnlyJSONLoads", func(t *testing.T) {
		dataDir := settingsTestDir(t)
		t.Setenv("MCODE_DATA", dataDir)
		t.Cleanup(waitUIStateWrites)
		testenv.TempHome(t)

		legacy := `{"drafts":{"t-legacy":{"text":"旧格式文本草稿"}}}`
		if err := os.WriteFile(filepath.Join(dataDir, composerDraftsFileName), []byte(legacy), 0o600); err != nil {
			t.Fatal(err)
		}

		loaded := loadComposerDrafts()
		if loaded["t-legacy"].Text != "旧格式文本草稿" || len(loaded["t-legacy"].Attachments) != 0 {
			t.Fatalf("legacy load = %+v", loaded)
		}

		s := newChatState(nil)
		t.Cleanup(s.close)
		applyComposerDrafts(s, loaded)
		s.mu.Lock()
		got := s.drafts["t-legacy"]
		s.mu.Unlock()
		if got.Text != "旧格式文本草稿" || len(got.Attachments) != 0 {
			t.Fatalf("legacy apply = %+v", got)
		}
	})
}
