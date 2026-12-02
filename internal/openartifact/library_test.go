package openartifact

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestListArtifacts(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(`{"artifacts":[
			{"id":"a1","title":"一","type":"slides","root":"/w/p/a1","project":"/w/p","thumbnail":"/t/a1.png","updatedAt":"2026-12-01T10:00:00.123Z"},
			{"id":"a2","title":"二","type":"page","root":"/x/a2","project":null,"thumbnail":null,"updatedAt":"bad"},
			{"title":"无 id 的忽略"}]}`))
	}))
	defer srv.Close()

	items, err := fetchArtifacts(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("fetchArtifacts 失败: %v", err)
	}
	if gotPath != "/api/open-artifact.artifacts" {
		t.Fatalf("请求路径 = %q", gotPath)
	}
	if len(items) != 2 {
		t.Fatalf("应跳过无 id 项，得到 %d 项", len(items))
	}
	a := items[0]
	if a.ID != "a1" || a.Title != "一" || a.Type != "slides" || a.Root != "/w/p/a1" || a.Project != "/w/p" || a.Thumbnail != "/t/a1.png" || a.UpdatedAt.IsZero() {
		t.Fatalf("字段不符: %+v", a)
	}
	if b := items[1]; b.Project != "" || b.Thumbnail != "" || !b.UpdatedAt.IsZero() {
		t.Fatalf("缺字段应为空: %+v", b)
	}
}

func TestListArtifactsRejectsNonLoopbackAndHTTPError(t *testing.T) {
	for _, origin := range []string{"http://example.com:4800", "http://192.168.1.5:4800", "ftp://127.0.0.1", "not a url"} {
		if _, err := fetchArtifacts(context.Background(), origin); err == nil || !strings.Contains(err.Error(), "回环") {
			t.Fatalf("fetchArtifacts(%q) 应拒绝非回环地址: %v", origin, err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	if _, err := fetchArtifacts(context.Background(), srv.URL); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("HTTP 500 应返回错误: %v", err)
	}
}

func TestListArtifactsViaEmbedOrigins(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"artifacts":[{"id":"a1","title":"一","root":"/r"}]}`))
	}))
	defer srv.Close()

	b, _, _ := newHelperBridge(t, "basic", &fakeHost{}, "OPENARTIFACT_HELPER_ORIGIN="+srv.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := New(Options{}).ListArtifacts(ctx); err == nil {
		t.Fatal("桥接未就绪时应返回错误")
	}
	if err := b.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	items, err := b.ListArtifacts(ctx)
	if err != nil || len(items) != 1 || items[0].ID != "a1" {
		t.Fatalf("ListArtifacts = %+v, %v", items, err)
	}
}

func TestFilterArtifactsForWorkspace(t *testing.T) {
	at := func(h int) time.Time { return time.Date(2026, 12, 1, h, 0, 0, 0, time.UTC) }
	items := []ArtifactSummary{
		{ID: "same", Project: "/a/b", UpdatedAt: at(1)},
		{ID: "inside", Root: "/a/b/art/x", UpdatedAt: at(3)},
		{ID: "parent", Project: "/a", UpdatedAt: at(2)},
		{ID: "sibling-prefix", Project: "/a/bc", Root: "/a/bc/x", UpdatedAt: at(9)},
		{ID: "other", Project: "/z", Root: "/z/q", UpdatedAt: at(8)},
		{ID: "empty"},
	}
	ids := func(in []ArtifactSummary) string {
		var s []string
		for _, it := range in {
			s = append(s, it.ID)
		}
		return strings.Join(s, ",")
	}

	if got := ids(FilterArtifactsForWorkspace(items, "/a/b")); got != "inside,parent,same" {
		t.Fatalf("cwd=/a/b 得到 %q，期望 inside,parent,same（/a/bc 不得匹配，按更新时间降序）", got)
	}
	if got := ids(FilterArtifactsForWorkspace(items, "/a/b/")); got != "inside,parent,same" {
		t.Fatalf("cwd 带尾斜杠得到 %q", got)
	}
	if got := ids(FilterArtifactsForWorkspace(items, "/a/bc/deep")); got != "sibling-prefix,parent" {
		t.Fatalf("cwd 在作品目录内得到 %q，期望 sibling-prefix,parent", got)
	}
	if got := FilterArtifactsForWorkspace(items, ""); len(got) != len(items) || got[0].ID != "sibling-prefix" {
		t.Fatalf("cwd 为空应全保留并按时间降序: %q", ids(got))
	}
	if got := FilterArtifactsForWorkspace(nil, "/a"); got == nil || len(got) != 0 {
		t.Fatalf("空输入应得到空切片: %v", got)
	}
}

func TestListArtifactsOwnerNull(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"artifacts":[{"id":"a1","title":"一","root":"/r","owner":null},{"id":"a2","title":"二","root":"/r2"}]}`))
	}))
	defer srv.Close()
	items, err := fetchArtifacts(context.Background(), srv.URL)
	if err != nil || len(items) != 2 {
		t.Fatalf("fetchArtifacts = %+v, %v", items, err)
	}
	for _, it := range items {
		if it.OwnerHarness != "" || it.OwnerSession != "" || it.Working {
			t.Fatalf("owner 为 null 或缺省时应为空: %+v", it)
		}
	}
}

func TestListArtifactsOwnerSession(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"artifacts":[
			{"id":"a1","root":"/r","owner":{"harness":"mcode","session":"thread-1","workspace":"/w","live":true,"status":"running"}},
			{"id":"a2","root":"/r","owner":{"harness":"claude","session":null,"workspace":"/w","live":false,"status":"offline"}}]}`))
	}))
	defer srv.Close()
	items, err := fetchArtifacts(context.Background(), srv.URL)
	if err != nil || len(items) != 2 {
		t.Fatalf("fetchArtifacts = %+v, %v", items, err)
	}
	// 旧版 daemon 不返回 working：status 为 running 也不算修改中。
	if items[0].OwnerHarness != "mcode" || items[0].OwnerSession != "thread-1" || items[0].Working {
		t.Fatalf("a1 = %+v", items[0])
	}
	if items[1].OwnerHarness != "claude" || items[1].OwnerSession != "" || items[1].Working {
		t.Fatalf("a2 = %+v", items[1])
	}
}

func TestListArtifactsOwnerWorking(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"artifacts":[
			{"id":"a1","root":"/r","view_url":"http://127.0.0.1:4800/a/a1","owner":{"harness":"mcode","session":"thread-1","live":true,"status":"running","working":true}},
			{"id":"a2","root":"/r","owner":{"harness":"mcode","session":"thread-1","live":true,"status":"running","working":false}}]}`))
	}))
	defer srv.Close()
	items, err := fetchArtifacts(context.Background(), srv.URL)
	if err != nil || len(items) != 2 {
		t.Fatalf("fetchArtifacts = %+v, %v", items, err)
	}
	if items[0].ViewURL != "http://127.0.0.1:4800/a/a1" || items[1].ViewURL != "" {
		t.Fatalf("view_url = %q, %q", items[0].ViewURL, items[1].ViewURL)
	}
	if items[0].OwnerHarness != "mcode" || items[1].OwnerHarness != "mcode" {
		t.Fatalf("ownerHarness = %q, %q", items[0].OwnerHarness, items[1].OwnerHarness)
	}
	if !items[0].Working || items[1].Working {
		t.Fatalf("working = %v, %v", items[0].Working, items[1].Working)
	}
}
