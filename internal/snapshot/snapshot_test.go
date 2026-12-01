package snapshot

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestSnapshotPutGet(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	data := []byte("hello\n")
	hash, tooLarge, err := s.Put(data)
	if err != nil || tooLarge {
		t.Fatalf("Put() = %q, %v, %v", hash, tooLarge, err)
	}
	sum := sha256.Sum256(data)
	if hash != hex.EncodeToString(sum[:]) {
		t.Fatalf("hash = %s", hash)
	}
	got, err := s.Get(hash)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("Get() = %q, %v", got, err)
	}
	// 空内容也有哈希，且能取回。
	empty, _, err := s.Put(nil)
	if err != nil || empty == "" {
		t.Fatalf("Put(nil) = %q, %v", empty, err)
	}
}

func TestSnapshotPutSkipsExisting(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	hash, _, err := s.Put([]byte("same"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "blobs", hash)
	old := mustStat(t, path)
	if _, _, err := s.Put([]byte("same")); err != nil {
		t.Fatal(err)
	}
	if now := mustStat(t, path); !now.ModTime().Equal(old.ModTime()) || now.Size() != old.Size() {
		t.Fatal("重复 Put 重写了 blob")
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "blobs"))
	if len(entries) != 1 {
		t.Fatalf("blobs 目录有 %d 项（含临时文件残留）", len(entries))
	}
}

func mustStat(t *testing.T, path string) os.FileInfo {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func TestSnapshotTooLarge(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	hash, tooLarge, err := s.Put(make([]byte, MaxSize+1))
	if err != nil || !tooLarge || hash != "" {
		t.Fatalf("Put() = %q, %v, %v", hash, tooLarge, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "blobs")); !os.IsNotExist(err) {
		t.Fatalf("超限内容落盘了：%v", err)
	}
	// 恰好等于上限仍保存。
	if hash, tooLarge, err := s.Put(make([]byte, MaxSize)); err != nil || tooLarge || hash == "" {
		t.Fatalf("Put(MaxSize) = %q, %v, %v", hash, tooLarge, err)
	}
}

func TestSnapshotRecordsRoundTrip(t *testing.T) {
	s := New(t.TempDir())
	if got, err := s.Records("t1"); err != nil || len(got) != 0 {
		t.Fatalf("空索引 Records() = %v, %v", got, err)
	}
	want := []Record{
		{TurnID: "turn1", ToolCallID: "c1", Path: "/a/b", Before: "x", After: "y", Time: 1},
		{TurnID: "turn1", ToolCallID: "c2", Path: "/a/c", Created: true, After: "z", Time: 2},
		{TurnID: "turn2", ToolCallID: "c3", Path: "/a/d", TooLarge: true, Time: 3},
	}
	for _, r := range want {
		if err := s.Append("t1", r); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Records("t1")
	if err != nil || len(got) != len(want) {
		t.Fatalf("Records() = %v, %v", got, err)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("record %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestSnapshotAppendConcurrent(t *testing.T) {
	s := New(t.TempDir())
	const n = 50
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.Append("t1", Record{Path: strings.Repeat("p", 5000)}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	got, err := s.Records("t1")
	if err != nil || len(got) != n {
		t.Fatalf("Records() = %d 条, %v", len(got), err)
	}
}

func TestSnapshotRecordsSkipsBrokenLine(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	if err := s.Append("t1", Record{Path: "/a"}); err != nil {
		t.Fatal(err)
	}
	f, _ := os.OpenFile(filepath.Join(dir, "threads", "t1.jsonl"), os.O_APPEND|os.O_WRONLY, 0o644)
	f.WriteString("{\"path\":\"/b\"\n")
	f.Close()
	if err := s.Append("t1", Record{Path: "/c"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Records("t1")
	if err != nil || len(got) != 2 || got[0].Path != "/a" || got[1].Path != "/c" {
		t.Fatalf("Records() = %+v, %v", got, err)
	}
}

func TestSnapshotRejectsUnsafeNames(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	for _, id := range []string{"", "../x", "a/b", `a\b`, "a.b", "a b"} {
		if err := s.Append(id, Record{}); err == nil {
			t.Errorf("Append(%q) 未拒绝", id)
		}
		if _, err := s.Records(id); err == nil {
			t.Errorf("Records(%q) 未拒绝", id)
		}
	}
	for _, h := range []string{"", "../etc/passwd", "abc", strings.Repeat("g", 64), strings.Repeat("a", 63) + "/"} {
		if _, err := s.Get(h); err == nil {
			t.Errorf("Get(%q) 未拒绝", h)
		}
	}
	if err := s.Append("thread_1-A", Record{}); err != nil {
		t.Fatalf("合法 threadID 被拒绝：%v", err)
	}
}

func TestSnapshotNilStore(t *testing.T) {
	if New("") != nil {
		t.Fatal("空目录应返回 nil")
	}
	var s *Store
	if hash, tooLarge, err := s.Put([]byte("x")); hash != "" || tooLarge || err != nil {
		t.Fatalf("nil Put() = %q, %v, %v", hash, tooLarge, err)
	}
	if err := s.Append("t1", Record{}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Records("t1"); got != nil || err != nil {
		t.Fatalf("nil Records() = %v, %v", got, err)
	}
	if _, err := s.Get("x"); err == nil {
		t.Fatal("nil Get 应返回错误")
	}
}
