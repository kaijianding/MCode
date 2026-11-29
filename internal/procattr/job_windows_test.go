//go:build windows

package procattr

import (
	"os"
	"os/exec"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const jobTestChildEnv = "MCODE_PROCATTR_JOB_TEST_CHILD"

// golang.org/x/sys/windows 未导出 IsProcessInJob，直接经 kernel32 调用。
var procIsProcessInJob = windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob")

func isProcessInJob(process, job windows.Handle, in *bool) error {
	var raw uint32
	r1, _, err := procIsProcessInJob.Call(
		uintptr(process),
		uintptr(job),
		uintptr(unsafe.Pointer(&raw)),
	)
	if r1 == 0 {
		return err
	}
	*in = raw != 0
	return nil
}

func TestMain(m *testing.M) {
	if os.Getenv(jobTestChildEnv) == "1" {
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// TestBindToParentAssignsJob 验证 Start 后调用 BindToParent 会把子进程放入包内 Job Object。
func TestBindToParentAssignsJob(t *testing.T) {
	cmd := HideWindow(exec.Command(os.Args[0]))
	cmd.Env = append(os.Environ(), jobTestChildEnv+"=1")
	if err := cmd.Start(); err != nil {
		t.Fatalf("启动测试子进程失败: %v", err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	})

	if err := BindToParent(cmd); err != nil {
		t.Fatalf("BindToParent 失败: %v", err)
	}

	job, err := parentJobHandle()
	if err != nil {
		t.Fatalf("获取父进程 Job 句柄失败: %v", err)
	}
	proc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(cmd.Process.Pid))
	if err != nil {
		t.Fatalf("打开测试子进程句柄失败: %v", err)
	}
	defer windows.CloseHandle(proc)

	var in bool
	if err := isProcessInJob(proc, job, &in); err != nil {
		t.Fatalf("IsProcessInJob 失败: %v", err)
	}
	if !in {
		t.Fatalf("子进程 pid=%d 未加入父进程 Job Object", cmd.Process.Pid)
	}
}
