// shortcut: blobs 不做垃圾回收；会话删除后索引与内容都保留，磁盘占用成问题时再按索引引用计数清理。

// Package snapshot 保存内置写文件工具的写前写后内容快照：内容按 sha256 寻址存成文件，
// 每个会话一份 jsonl 索引，记录每次写入前后的内容哈希。
package snapshot

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"mcode/internal/fsutil"
)

// MaxSize 是单文件快照的大小上限；超过时不存内容。
const MaxSize = 16 << 20

// Record 是索引里的一条写入记录。
type Record struct {
	TurnID     string `json:"turn_id"`
	ToolCallID string `json:"tool_call_id"`
	Path       string `json:"path"` // 绝对路径
	Before     string `json:"before"`
	After      string `json:"after"`
	Created    bool   `json:"created"`
	TooLarge   bool   `json:"too_large"`
	Time       int64  `json:"time"` // Unix 毫秒
}

// Store 是快照存储；nil 接收者上的所有方法都什么都不做。
type Store struct {
	dir string
	mu  sync.Mutex
}

// New 返回以 dir 为根的存储；dir 为空时返回 nil。
func New(dir string) *Store {
	if dir == "" {
		return nil
	}
	return &Store{dir: dir}
}

// safeName 报告 s 是否只含 [A-Za-z0-9_-]，用于防止文件名里的路径穿越。
func safeName(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func (s *Store) blobPath(hash string) (string, error) {
	if len(hash) != sha256.Size*2 {
		return "", fmt.Errorf("snapshot: invalid hash %q", hash)
	}
	if _, err := hex.DecodeString(hash); err != nil {
		return "", fmt.Errorf("snapshot: invalid hash %q", hash)
	}
	return filepath.Join(s.dir, "blobs", hash), nil
}

func (s *Store) indexPath(threadID string) (string, error) {
	if !safeName(threadID) {
		return "", fmt.Errorf("snapshot: invalid thread id %q", threadID)
	}
	return filepath.Join(s.dir, "threads", threadID+".jsonl"), nil
}

// Put 保存内容并返回哈希；已存在则跳过写入，超过 MaxSize 时不落盘并返回 tooLarge。
func (s *Store) Put(data []byte) (hash string, tooLarge bool, err error) {
	if s == nil {
		return "", false, nil
	}
	if len(data) > MaxSize {
		return "", true, nil
	}
	sum := sha256.Sum256(data)
	hash = hex.EncodeToString(sum[:])
	path, err := s.blobPath(hash)
	if err != nil {
		return "", false, err
	}
	if _, err := os.Stat(path); err == nil {
		return hash, false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", false, err
	}
	if err := fsutil.WriteFileAtomic(path, data, 0o644); err != nil {
		return "", false, err
	}
	return hash, false, nil
}

// Get 读取哈希对应的内容。
func (s *Store) Get(hash string) ([]byte, error) {
	if s == nil {
		return nil, errors.New("snapshot: store disabled")
	}
	path, err := s.blobPath(hash)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// Append 向会话索引追加一行记录。
func (s *Store) Append(threadID string, r Record) error {
	if s == nil {
		return nil
	}
	path, err := s.indexPath(threadID)
	if err != nil {
		return err
	}
	line, err := json.Marshal(r)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	// 单次 Write 写入整行，避免崩溃时留下半行之外的交错内容。
	if _, err := f.Write(line); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// Records 按写入顺序返回会话的全部记录；索引不存在时返回空。
func (s *Store) Records(threadID string) ([]Record, error) {
	if s == nil {
		return nil, nil
	}
	path, err := s.indexPath(threadID)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	data, err := os.ReadFile(path)
	s.mu.Unlock()
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Record
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		if len(bytes.TrimSpace(sc.Bytes())) == 0 {
			continue
		}
		var r Record
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			continue // 崩溃留下的残行不拖累其余记录
		}
		out = append(out, r)
	}
	return out, sc.Err()
}
