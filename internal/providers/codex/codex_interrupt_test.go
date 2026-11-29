package codex

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"mcode/internal/harness"
	"mcode/internal/procs"
)

func processInSnapshot(t *testing.T, pid int) bool {
	t.Helper()
	table, err := procs.Snapshot()
	if err != nil {
		if errors.Is(err, procs.ErrNotSupported) {
			t.Skipf("platform does not support process snapshot: %v", err)
		}
		t.Fatalf("procs.Snapshot failed: %v", err)
	}
	for _, p := range table {
		if p.PID == pid {
			return true
		}
	}
	return false
}

func waitForChildPID(t *testing.T, path string, timeout time.Duration) int {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil {
			if pid, convErr := strconv.Atoi(strings.TrimSpace(string(data))); convErr == nil && pid > 0 {
				return pid
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for child pid file %s", path)
	return 0
}

func TestCodexInterruptKillsTurnChildren(t *testing.T) {
	if _, err := procs.Snapshot(); errors.Is(err, procs.ErrNotSupported) {
		t.Skipf("platform does not support process tree inspection: %v", err)
	}

	h := newEvictHarness(t)
	childPIDPath := filepath.Join(t.TempDir(), "child.pid")
	sb := &mockSandbox{
		cmdFunc: func(ctx context.Context) *exec.Cmd {
			return codexAppServerCommandWithConfig(ctx, codexAppServerConfig{
				Mode:         appServerInterruptChild,
				ChildPIDPath: childPIDPath,
			})
		},
	}

	workDir := t.TempDir()
	turnCtx, cancelTurn := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelTurn()

	var sessionID string
	runDone := make(chan error, 1)
	go func() {
		runDone <- h.Run(turnCtx, harness.Turn{
			ThreadID: "th_interrupt_child",
			WorkDir:  workDir,
			Mode:     harness.ModeAgent,
			Prompt:   "SPAWN long running child",
			Sandbox:  sb,
		}, func(e harness.Event) {
			if e.Type == harness.EventSession && e.SessionID != "" {
				sessionID = e.SessionID
			}
		})
	}()

	childPID := waitForChildPID(t, childPIDPath, 5*time.Second)
	if !processInSnapshot(t, childPID) {
		t.Fatalf("expected spawned child process %d to be alive before interrupt", childPID)
	}

	pool := h.poolProcs()
	if len(pool) != 1 || pool[0].cmd == nil || pool[0].cmd.Process == nil {
		t.Fatalf("expected 1 running app-server process, got %d", len(pool))
	}
	appServerPID := pool[0].cmd.Process.Pid

	cancelTurn()

	select {
	case err := <-runDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled after interrupt, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for interrupted Run to return")
	}

	if processInSnapshot(t, childPID) {
		t.Fatalf("expected turn child process %d to be killed after interrupt", childPID)
	}

	pool = h.poolProcs()
	if len(pool) != 1 || pool[0].isDead() {
		t.Fatalf("expected app-server process %d to remain alive in pool, pool=%d", appServerPID, len(pool))
	}
	if !processInSnapshot(t, appServerPID) {
		t.Fatalf("expected app-server process %d to still exist in process table", appServerPID)
	}

	// 复用同一个常驻 app-server 再跑一轮，确认它未受误杀且可继续处理后续请求。
	reuseCtx, cancelReuse := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelReuse()
	var texts []string
	if err := h.Run(reuseCtx, harness.Turn{
		ThreadID:  "th_interrupt_child",
		SessionID: sessionID,
		WorkDir:   workDir,
		Mode:      harness.ModeAgent,
		Prompt:    "PING",
		Sandbox:   sb,
	}, func(e harness.Event) {
		if e.Type == harness.EventText {
			texts = append(texts, e.Text)
		}
	}); err != nil {
		t.Fatalf("reuse Run failed: %v", err)
	}
	if len(texts) != 1 || texts[0] != "PONG" {
		t.Fatalf("unexpected text from reused app-server: %v", texts)
	}
	pool = h.poolProcs()
	if len(pool) != 1 || pool[0].cmd == nil || pool[0].cmd.Process == nil || pool[0].cmd.Process.Pid != appServerPID {
		t.Fatalf("expected reused app-server PID %d, got pool=%d", appServerPID, len(pool))
	}
}
