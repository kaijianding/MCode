package nativesess

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const maxPreviewRunes = 300

// Turn 是终端原会话里的一条纯文本发言。
type Turn struct {
	Role string // "user" 或 "assistant"
	Text string
}

// Recent 返回指定终端会话最后 n 条有文字的消息，按时间先后排列。
func Recent(home, projectPath, agent, id string, n int) ([]Turn, error) {
	if home == "" {
		return nil, errors.New("nativesess: home required")
	}
	if id == "" || strings.Contains(id, "..") || strings.ContainsAny(id, "/\\") {
		return nil, errors.New("nativesess: invalid session id")
	}
	if n <= 0 {
		return nil, nil
	}

	var path string
	switch agent {
	case AgentClaude:
		if projectPath == "" {
			return nil, errors.New("nativesess: project path required")
		}
		path = filepath.Join(home, ".claude", "projects", claudeDirName(projectPath), id+".jsonl")
	case AgentCodex:
		var err error
		path, err = findCodexRollout(home, id)
		if err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("nativesess: unsupported agent %q", agent)
	}

	turns, err := readTranscriptTurns(path, agent)
	if err != nil {
		return nil, err
	}
	if len(turns) > n {
		turns = append([]Turn(nil), turns[len(turns)-n:]...)
	}
	return turns, nil
}

func findCodexRollout(home, id string) (string, error) {
	root := filepath.Join(home, ".codex", "sessions")
	exactSuffix := "-" + id + ".jsonl"
	var fallback string
	var walked int
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		if !strings.HasPrefix(name, "rollout-") || !strings.HasSuffix(name, ".jsonl") {
			return nil
		}
		walked++
		if strings.HasSuffix(name, exactSuffix) {
			fallback = p
			return fs.SkipAll
		}
		if fallback == "" && strings.Contains(name, id) {
			fallback = p
		}
		if walked >= maxCodexWalk {
			return fs.SkipAll
		}
		return nil
	})
	if fallback == "" {
		return "", fmt.Errorf("nativesess: codex session %s not found: %w", id, os.ErrNotExist)
	}
	return fallback, nil
}

func readTranscriptTurns(path, agent string) ([]Turn, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	// jsonl 单行可能很大（工具输出、上下文），不用默认 Scanner。
	br := bufio.NewReaderSize(f, 64<<10)
	var turns []Turn
	for {
		line, err := br.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			if turn, ok := parseTranscriptLine(line, agent); ok {
				turns = append(turns, turn)
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, err
		}
	}
	return turns, nil
}

func parseTranscriptLine(line []byte, agent string) (Turn, bool) {
	switch agent {
	case AgentClaude:
		var r claudeRecord
		if json.Unmarshal(line, &r) != nil {
			return Turn{}, false
		}
		if p := formatTurnText(r.prompt()); p != "" {
			return Turn{Role: "user", Text: p}, true
		}
		if a := formatTurnText(claudeAssistantText(&r)); a != "" {
			return Turn{Role: "assistant", Text: a}, true
		}
	case AgentCodex:
		var r codexRecord
		if json.Unmarshal(line, &r) != nil {
			return Turn{}, false
		}
		if p := formatTurnText(r.prompt()); p != "" {
			return Turn{Role: "user", Text: p}, true
		}
		if a := formatTurnText(codexAssistantText(&r)); a != "" {
			return Turn{Role: "assistant", Text: a}, true
		}
	}
	return Turn{}, false
}

func claudeAssistantText(r *claudeRecord) string {
	if r.Type != "assistant" || r.IsSidechain {
		return ""
	}
	var m struct {
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(r.Message, &m) != nil {
		return ""
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(m.Content, &blocks) != nil {
		return ""
	}
	var texts []string
	for _, b := range blocks {
		if b.Type == "text" {
			if t := strings.TrimSpace(b.Text); t != "" {
				texts = append(texts, t)
			}
		}
	}
	return strings.TrimSpace(strings.Join(texts, "\n\n"))
}

func codexAssistantText(r *codexRecord) string {
	if r.Type != "event_msg" {
		return ""
	}
	var p struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	}
	if json.Unmarshal(r.Payload, &p) != nil || p.Type != "agent_message" {
		return ""
	}
	return strings.TrimSpace(p.Message)
}

func formatTurnText(s string) string {
	collapsed := collapse(s)
	if collapsed == "" {
		return ""
	}
	// collapse 会把文本截到 maxTitle（80）rune；超出该长度时改用 300 rune 截断。
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) <= maxTitle {
		return collapsed
	}
	if len(r) > maxPreviewRunes {
		return string(r[:maxPreviewRunes]) + "…"
	}
	return string(r)
}
