// Package nativesess 列出用户在终端里开启的 Claude Code / Codex 会话，供 mcode 接续。
//
// 只读 transcript 文件的开头（id、cwd、第一条用户消息），不返回其他项目的会话。
package nativesess

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"
)

const (
	AgentClaude = "claude"
	AgentCodex  = "codex"

	maxSessions  = 50
	maxTitle     = 80
	headBytes    = 2 << 20 // Codex 的 session_meta、AGENTS.md 等行常有数十 KB，第一条用户消息可能在 200KB 之后
	maxCodexOpen = 1000    // 只打开最新的这么多个 rollout 文件
	maxCodexWalk = 20000   // 遍历 ~/.codex/sessions 时最多收集的文件数
)

// mcodeMarkers 是 mcode 拉起会话时注入的提示词标记；首条用户记录命中任一标记即排除。
var mcodeMarkers = []string{
	// 来自 internal/harness/policy/policy.go 的 Marker，不能 import harness 包以免引入依赖。
	"<mcode_harness_policy",
	"<workspace_snapshot>",
	"[mcode skill catalog]",
	"[mcode enabled skills]",
}

func hasMcodeMarker(texts []string) bool {
	for _, t := range texts {
		for _, m := range mcodeMarkers {
			if strings.Contains(t, m) {
				return true
			}
		}
	}
	return false
}

// Session 是一个可接续的终端会话。
type Session struct {
	Agent     string // "claude" 或 "codex"
	ID        string
	Title     string
	UpdatedAt time.Time
	Active    bool // 另一个活动进程正在写这个会话（仅 Claude 检测）
}

// List 返回 projectPath 下的 Claude 与 Codex 会话，最新在前，最多 maxSessions 条。
func List(home, projectPath string) ([]Session, error) {
	if home == "" || projectPath == "" {
		return nil, errors.New("nativesess: home and project path required")
	}
	out := append(listClaude(home, projectPath), listCodex(home, projectPath)...)
	slices.SortStableFunc(out, func(a, b Session) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	if len(out) > maxSessions {
		out = out[:maxSessions]
	}
	return out, nil
}

// claudeDirName 与 Claude Code 一致：路径里所有非字母数字字符换成 "-"。
func claudeDirName(path string) string {
	return strings.Map(func(r rune) rune {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return r
		}
		return '-'
	}, path)
}

func listClaude(home, projectPath string) []Session {
	dir := filepath.Join(home, ".claude", "projects", claudeDirName(projectPath))
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	var out []Session
	for _, p := range files {
		info, err := os.Stat(p)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		s := Session{Agent: AgentClaude, ID: strings.TrimSuffix(filepath.Base(p), ".jsonl"), UpdatedAt: info.ModTime()}
		cwd := ""
		mcode := false
		eachHeadLine(p, func(line []byte) bool {
			var r claudeRecord
			if json.Unmarshal(line, &r) != nil {
				return true
			}
			if cwd == "" {
				cwd = r.Cwd
			}
			if s.Title == "" {
				if hasMcodeMarker(r.texts()) {
					mcode = true
					return false
				}
				s.Title = collapse(r.prompt())
			}
			return s.Title == "" || cwd == ""
		})
		// 目录名编码有损（"/a/b" 与 "/a.b" 同名），以 transcript 里的 cwd 为准。
		if mcode || s.Title == "" || cwd != projectPath {
			continue
		}
		s.Active = ClaudeActive(home, s.ID)
		out = append(out, s)
	}
	return out
}

type claudeRecord struct {
	Type             string          `json:"type"`
	Cwd              string          `json:"cwd"`
	IsSidechain      bool            `json:"isSidechain"`
	IsMeta           bool            `json:"isMeta"`
	IsCompactSummary bool            `json:"isCompactSummary"`
	Message          json.RawMessage `json:"message"`
}

func (r *claudeRecord) texts() []string {
	if r.Type != "user" || r.IsMeta || r.IsCompactSummary || r.IsSidechain {
		return nil
	}
	var m struct {
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(r.Message, &m) != nil {
		return nil
	}
	var s string
	if json.Unmarshal(m.Content, &s) == nil {
		return []string{s}
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	_ = json.Unmarshal(m.Content, &blocks)
	var texts []string
	for _, b := range blocks {
		if b.Type == "text" {
			texts = append(texts, b.Text)
		}
	}
	return texts
}

// prompt 是 user 记录里用户自己的话；工具结果、系统提醒、本地命令输出不算。
func (r *claudeRecord) prompt() string {
	return joinPrompt(r.texts(), "<system-reminder>", "<local-command-", "<command-")
}

func joinPrompt(texts []string, skipPrefixes ...string) string {
	var out []string
next:
	for _, t := range texts {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		for _, p := range skipPrefixes {
			if strings.HasPrefix(t, p) {
				continue next
			}
		}
		out = append(out, t)
	}
	return strings.Join(out, "\n\n")
}

func listCodex(home, projectPath string) []Session {
	root := filepath.Join(home, ".codex", "sessions")
	var files []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.IsDir() && strings.HasPrefix(d.Name(), "rollout-") && strings.HasSuffix(d.Name(), ".jsonl") {
			files = append(files, p)
			if len(files) >= maxCodexWalk {
				return fs.SkipAll
			}
		}
		return nil
	})
	// 文件名里是开始时间，倒序即新到旧。
	slices.SortFunc(files, func(a, b string) int { return strings.Compare(filepath.Base(b), filepath.Base(a)) })
	if len(files) > maxCodexOpen {
		files = files[:maxCodexOpen]
	}
	var out []Session
	for _, p := range files {
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		s := Session{Agent: AgentCodex, UpdatedAt: info.ModTime()}
		matched := false
		mcode := false
		eachHeadLine(p, func(line []byte) bool {
			var r codexRecord
			if json.Unmarshal(line, &r) != nil {
				return true
			}
			if r.Type == "session_meta" && s.ID == "" {
				var meta struct {
					ID  string `json:"id"`
					Cwd string `json:"cwd"`
				}
				if json.Unmarshal(r.Payload, &meta) != nil || meta.ID == "" || meta.Cwd != projectPath {
					return false // 别的项目：不再读下去
				}
				s.ID, matched = meta.ID, true
				return true
			}
			if matched && s.Title == "" {
				if hasMcodeMarker(r.texts()) {
					mcode = true
					return false
				}
				s.Title = collapse(r.prompt())
			}
			return s.Title == ""
		})
		if matched && !mcode && s.Title != "" {
			out = append(out, s)
		}
	}
	return out
}

type codexRecord struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

func (r *codexRecord) texts() []string {
	var p struct {
		Type    string `json:"type"`
		Role    string `json:"role"`
		Message string `json:"message"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if json.Unmarshal(r.Payload, &p) != nil {
		return nil
	}
	switch {
	case r.Type == "event_msg" && p.Type == "user_message":
		return []string{p.Message}
	case r.Type == "response_item" && p.Type == "message" && p.Role == "user":
		var texts []string
		for _, c := range p.Content {
			if c.Type == "input_text" {
				texts = append(texts, c.Text)
			}
		}
		return texts
	}
	return nil
}

// prompt 取用户消息：旧版是 event_msg/user_message，新版是 role=user 的 response_item；
// 以 "<" 或 "# AGENTS.md" 开头的是 Codex 与 mcode 注入的上下文，不算。
func (r *codexRecord) prompt() string {
	return joinPrompt(r.texts(), "<", "# AGENTS.md")
}

// eachHeadLine 逐行读取文件开头 headBytes 字节，fn 返回 false 即停；被截断的末行解析失败会被调用方跳过。
func eachHeadLine(path string, fn func(line []byte) bool) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	br := bufio.NewReaderSize(io.LimitReader(f, headBytes), 64<<10)
	for {
		line, err := br.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 && !fn(line) {
			return
		}
		if err != nil {
			return
		}
	}
}

// collapse 把空白折成单个空格并截到 maxTitle 个 rune。
func collapse(s string) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > maxTitle {
		r = r[:maxTitle]
	}
	return string(r)
}

// ClaudeActive 报告是否有别的存活进程正持有该 Claude 会话。
// Claude Code 把每个运行中的进程登记在 ~/.claude/sessions/<pid>.json。
func ClaudeActive(home, sessionID string) bool {
	if home == "" || sessionID == "" {
		return false
	}
	files, _ := filepath.Glob(filepath.Join(home, ".claude", "sessions", "*.json"))
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var s struct {
			PID       int    `json:"pid"`
			SessionID string `json:"sessionId"`
		}
		if json.Unmarshal(b, &s) == nil && s.SessionID == sessionID && s.PID > 0 && s.PID != os.Getpid() && processAlive(s.PID) {
			return true
		}
	}
	return false
}

func processAlive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return p.Signal(syscall.Signal(0)) == nil
}
