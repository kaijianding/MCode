package mcodeui

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"mcode/internal/testenv"
)

type inspectorUploadRequest struct {
	name, mime string
	data       []byte
	finish     chan error
}

type inspectorPathRequest struct {
	path, name string
	finish     chan error
}

type inspectorContextClient struct {
	*FakeClient
	requests     chan inspectorUploadRequest
	pathRequests chan inspectorPathRequest
}

func (f *inspectorContextClient) UploadAttachment(ctx context.Context, name, mime string, data []byte) (Attachment, error) {
	req := inspectorUploadRequest{name: name, mime: mime, data: append([]byte(nil), data...), finish: make(chan error, 1)}
	f.requests <- req
	select {
	case err := <-req.finish:
		if err != nil {
			return Attachment{}, err
		}
		return f.FakeClient.UploadAttachment(ctx, name, mime, data)
	case <-time.After(5 * time.Second):
		return Attachment{}, errors.New("测试未结束上传")
	}
}

func (f *inspectorContextClient) AttachPath(ctx context.Context, path, name string) (Attachment, error) {
	if f.pathRequests == nil {
		return f.FakeClient.AttachPath(ctx, path, name)
	}
	req := inspectorPathRequest{path: path, name: name, finish: make(chan error, 1)}
	f.pathRequests <- req
	select {
	case err := <-req.finish:
		if err != nil {
			return Attachment{}, err
		}
		return f.FakeClient.AttachPath(ctx, path, name)
	case <-time.After(5 * time.Second):
		return Attachment{}, errors.New("测试未结束路径登记")
	}
}

func inspectorContextSetup(t *testing.T) (*chatState, *inspectorContextClient) {
	t.Helper()
	testenv.TempHome(t)
	client := &inspectorContextClient{
		FakeClient:   treeTestBase(),
		requests:     make(chan inspectorUploadRequest, 64),
		pathRequests: make(chan inspectorPathRequest, 64),
	}
	s := newChatState(client)
	s.selectedThreadID = "t1"
	s.projects = []Project{{ID: "p1", Path: "/workspace"}}
	s.threads = []Thread{{ID: "t1", ProjectID: "p1"}, {ID: "t2", ProjectID: "p1"}}
	st := getFileManagerState(s)
	fileManagerMu.Lock()
	st.threadID = "t1"
	ensureFileTreeLocked(st)
	fileManagerMu.Unlock()
	t.Cleanup(s.close)
	return s, client
}

func inspectorUpload(t *testing.T, client *inspectorContextClient) inspectorUploadRequest {
	t.Helper()
	select {
	case req := <-client.requests:
		return req
	case <-time.After(2 * time.Second):
		t.Fatal("未收到上传请求")
		return inspectorUploadRequest{}
	}
}

func inspectorPathAttach(t *testing.T, client *inspectorContextClient) inspectorPathRequest {
	t.Helper()
	select {
	case req := <-client.pathRequests:
		return req
	case <-time.After(2 * time.Second):
		t.Fatal("未收到路径附件请求")
		return inspectorPathRequest{}
	}
}

func waitInspectorContext(t *testing.T, s *chatState, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		ok := check()
		s.mu.Unlock()
		if ok {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("附件状态未达到预期")
}

func TestInspectorContextAddsWithoutSending(t *testing.T) {
	s, client := inspectorContextSetup(t)
	s.draft = "保留正文"
	_, root, _ := getSelectedThreadDirs(s)
	ref := inspectorFileReference(s, "t1", "assets/picture.png", 2, 4)
	s.addInspectorFileRefs([]inspectorFileRef{ref})
	wantPath := filepath.Join(root, "assets", "picture.png")
	if len(client.pathRequests) != 0 || len(client.requests) != 0 {
		t.Fatal("工作区引用添加时不应调用 AttachPath 或 UploadAttachment")
	}
	s.mu.Lock()
	if len(s.attachments) != 1 || s.draft != "保留正文" || !s.attachments[0].ByPath || s.attachments[0].SourcePath != wantPath || s.attachments[0].Name != "assets/picture.png:2-4" || attachmentTokensFor(s.attachments[0]) != 0 {
		t.Errorf("引用状态错误：draft=%q atts=%+v", s.draft, s.attachments)
	}
	s.mu.Unlock()
	client.mu.Lock()
	defer client.mu.Unlock()
	if len(client.sendCalls) != 0 || len(client.sendWithAttachCalls) != 0 {
		t.Fatal("添加附件触发了发送")
	}
}

func TestInspectorContextImagePathUploadsAsText(t *testing.T) {
	s, client := inspectorContextSetup(t)
	_, root, _ := getSelectedThreadDirs(s)
	ref := inspectorFileReference(s, "t1", "assets/picture.png", 0, 0)
	s.addInspectorFileRefs([]inspectorFileRef{ref})
	wantPath := filepath.Join(root, "assets", "picture.png")
	if len(client.pathRequests) != 0 || len(client.requests) != 0 {
		t.Fatal("工作区图片引用添加时不应上传或登记")
	}
	s.mu.Lock()
	if len(s.attachments) != 1 || s.attachments[0].Name != "assets/picture.png" || !s.attachments[0].ByPath || s.attachments[0].SourcePath != wantPath {
		s.mu.Unlock()
		t.Fatalf("引用属性错误：%+v", s.attachments)
	}
	s.mu.Unlock()

	s.sendMessage("发送图片路径")
	req := inspectorPathAttach(t, client)
	if req.path != wantPath || req.name != "assets/picture.png" {
		t.Fatalf("图片路径引用参数错误：%+v", req)
	}
	if len(client.requests) != 0 {
		t.Fatal("工作区图片引用不应走字节上传")
	}
	req.finish <- nil
	waitInspectorContext(t, s, func() bool { return !s.sending && len(s.attachments) == 0 })
}

func TestInspectorContextStaysInOriginThread(t *testing.T) {
	s, client := inspectorContextSetup(t)
	ref := inspectorFileReference(s, "t1", "a.txt", 0, 0)
	s.addInspectorFileRefs([]inspectorFileRef{ref})
	s.selectThread("t2")
	waitInspectorContext(t, s, func() bool {
		atts := s.drafts["t1"].Attachments
		return len(atts) == 1 && atts[0].ByPath && len(s.attachments) == 0
	})
	s.selectThread("t1")
	waitInspectorContext(t, s, func() bool { return len(s.attachments) == 1 })
	s.sendMessage("发送原会话引用")
	req := inspectorPathAttach(t, client)
	req.finish <- nil
	waitInspectorContext(t, s, func() bool { return !s.sending && len(s.attachments) == 0 })
}

func TestInspectorContextFailureKeepsSource(t *testing.T) {
	s, client := inspectorContextSetup(t)
	st := getFileManagerState(s)
	fileManagerMu.Lock()
	st.tree.selection.Add("a.txt")
	fileManagerMu.Unlock()
	s.addInspectorFileRefs([]inspectorFileRef{inspectorFileReference(s, "t1", "a.txt", 0, 0)})
	s.selectThread("t2")
	s.selectThread("t1")
	s.sendMessage("触发登记失败")
	req := inspectorPathAttach(t, client)
	req.finish <- errors.New("登记失败")
	waitInspectorContext(t, s, func() bool {
		return !s.sending && len(s.attachments) == 1 && s.attachments[0].Err != "" && s.attachments[0].ByPath && s.attachments[0].SourcePath != ""
	})
	fileManagerMu.Lock()
	selected := st.tree.selection.Has("a.txt")
	fileManagerMu.Unlock()
	if !selected {
		t.Fatal("失败清除了来源选择")
	}
	// 再次发送会清除 Err 并重调 AttachPath。
	s.sendMessage("重发")
	retry := inspectorPathAttach(t, client)
	if retry.path != req.path || retry.name != req.name {
		t.Fatal("重发改变了路径引用")
	}
	retry.finish <- nil
	waitInspectorContext(t, s, func() bool { return !s.sending && len(s.attachments) == 0 })
}

func TestInspectorContextRespectsAttachmentLimits(t *testing.T) {
	t.Run("CountLimitRejects", func(t *testing.T) {
		s, client := inspectorContextSetup(t)
		limit := s.attachmentLimit()
		s.mu.Lock()
		s.attachments = make([]composerAttachment, limit)
		s.mu.Unlock()
		s.addInspectorFileRefs([]inspectorFileRef{inspectorFileReference(s, "t1", "a.txt", 0, 0)})
		if s.attachmentNotice() == "" || len(client.pathRequests) != 0 {
			t.Fatal("超过数量上限的引用未被拒绝")
		}
	})

	t.Run("TotalBytesDoNotBlockPathRef", func(t *testing.T) {
		s, _ := inspectorContextSetup(t)
		s.mu.Lock()
		s.attachments = []composerAttachment{{LocalID: "existing", Size: maxTotalAttachmentBytes}}
		s.mu.Unlock()
		s.addInspectorFileRefs([]inspectorFileRef{inspectorFileReference(s, "t1", "a.txt", 0, 0)})
		waitInspectorContext(t, s, func() bool { return len(s.attachments) == 2 && s.attachments[1].ByPath })
	})
}

func TestInspectorContextDeduplicates(t *testing.T) {
	s, client := inspectorContextSetup(t)
	ref := inspectorFileReference(s, "t1", "a.txt", 0, 0)
	s.addInspectorFileRefs([]inspectorFileRef{ref, ref})
	s.addInspectorFileRefs([]inspectorFileRef{ref})
	waitInspectorContext(t, s, func() bool { return len(s.attachments) == 1 })
	s.addInspectorFileRefs([]inspectorFileRef{ref})
	ranged := ref
	ranged.First, ranged.Last = 1, 2
	s.addInspectorFileRefs([]inspectorFileRef{ranged})
	waitInspectorContext(t, s, func() bool { return len(s.attachments) == 2 })
	if len(client.pathRequests) != 0 || len(client.requests) != 0 {
		t.Fatal("添加重复引用触发了额外请求")
	}
}

func TestInspectorContextRejectsStaleOrInvalidReference(t *testing.T) {
	s, client := inspectorContextSetup(t)
	base := inspectorFileReference(s, "t1", "a.txt", 0, 0)
	refs := []inspectorFileRef{}
	for _, path := range []string{"", ".", "../secret", "/absolute", "a/../secret", ".git/config", "a\\b", "a\nb"} {
		ref := base
		ref.Path = path
		refs = append(refs, ref)
	}
	wrongThread, wrongIdentity, invalidRange := base, base, base
	wrongThread.ThreadID = "t2"
	wrongIdentity.Identity = "changed"
	invalidRange.First, invalidRange.Last = 3, 2
	refs = append(refs, wrongThread, wrongIdentity, invalidRange)
	st := getFileManagerState(s)
	fileManagerMu.Lock()
	st.tree.entries["protected"] = FileEntry{Path: "protected", Protected: true}
	fileManagerMu.Unlock()
	protected := base
	protected.Path = "protected/child"
	refs = append(refs, protected)
	s.addInspectorFileRefs(refs)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.attachments) != 0 || len(client.pathRequests) != 0 || len(client.requests) != 0 {
		t.Fatal("无效引用被添加")
	}
}
