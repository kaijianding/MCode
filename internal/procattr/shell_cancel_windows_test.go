//go:build windows

package procattr

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestShellCommandCancelsProcessTree(t *testing.T) {
	oldResolver := windowsShell.Load()
	t.Cleanup(func() { windowsShell.Store(oldResolver) })
	SetWindowsShellResolver(nil)
	command := "ping -n 6 127.0.0.1"
	git, _ := exec.LookPath("git.exe")
	bash := filepath.Join(filepath.Dir(filepath.Dir(git)), "bin", "bash.exe")
	if info, err := os.Stat(bash); err == nil && !info.IsDir() {
		SetWindowsShellResolver(func(command string) (string, []string) {
			return bash, []string{"-c", command}
		})
		command = "while true; do echo running; sleep 1; done"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	cmd := ShellCommand(ctx, command)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	startBegin := time.Now()
	if err := cmd.Start(); err != nil {
		t.Fatalf("命令启动失败：%v", err)
	}
	started := time.Now()
	err := cmd.Wait()
	waited := time.Now()
	if err == nil || ctx.Err() != context.DeadlineExceeded {
		t.Fatalf("命令未按超时结束：%v，context: %v", err, ctx.Err())
	}
	// 从超时到期（或启动完成，取较晚者）开始计时：进程创建耗时随机器负载变化，不属于取消逻辑；
	// 失败信息附带启动耗时，便于区分是启动慢还是取消慢。
	deadline, _ := ctx.Deadline()
	cancelAt := started
	if deadline.After(started) {
		cancelAt = deadline
	}
	if elapsed := waited.Sub(cancelAt); elapsed >= 2500*time.Millisecond {
		t.Fatalf("超时未及时生效：取消后 %v 才结束（启动耗时 %v）", elapsed, started.Sub(startBegin))
	}
}
