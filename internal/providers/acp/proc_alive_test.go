package acp

import (
	"io"
	"os"
	"os/exec"
	"testing"
	"time"
)

// TestProcessAliveHelperChild 是 TestProcessAliveHelpers 启动的子进程，只负责挂起等待被杀。
func TestProcessAliveHelperChild(t *testing.T) {
	if os.Getenv("MCODE_TEST_PROC_ALIVE_CHILD") != "1" {
		t.Skip("只在父测试里作为子进程运行")
	}
	time.Sleep(time.Minute)
}

func TestProcessAliveHelpers(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestProcessAliveHelperChild$")
	cmd.Env = append(os.Environ(), "MCODE_TEST_PROC_ALIVE_CHILD=1")
	cmd.Stdout, cmd.Stderr, cmd.Stdin = io.Discard, io.Discard, nil
	if err := cmd.Start(); err != nil {
		t.Fatalf("启动子进程: %v", err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = testKillProcess(cmd.Process.Pid)
			_, _ = cmd.Process.Wait()
		}
	})

	deadline := time.Now().Add(10 * time.Second)
	for !testProcessAlive(cmd.Process.Pid) {
		if time.Now().After(deadline) {
			t.Fatal("子进程未进入运行状态")
		}
		time.Sleep(10 * time.Millisecond)
	}

	if err := testKillProcess(cmd.Process.Pid); err != nil {
		t.Fatalf("结束子进程: %v", err)
	}
	_, _ = cmd.Process.Wait()

	deadline = time.Now().Add(10 * time.Second)
	for testProcessAlive(cmd.Process.Pid) {
		if time.Now().After(deadline) {
			t.Fatal("子进程已结束但仍报告存活")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
