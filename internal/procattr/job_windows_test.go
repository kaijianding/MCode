//go:build windows

package procattr

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	jobTestChildEnv  = "MCODE_PROCATTR_JOB_TEST_CHILD"
	jobTestParentEnv = "MCODE_PROCATTR_JOB_TEST_PARENT"
)

func envWith(key, val string) []string {
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, jobTestChildEnv+"=") || strings.HasPrefix(kv, jobTestParentEnv+"=") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, key+"="+val)
}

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
	if os.Getenv(jobTestParentEnv) == "1" {
		grandchild := HideWindow(exec.Command(os.Args[0]))
		// 清掉父分支环境变量，避免孙进程递归进入父分支。
		grandchild.Env = envWith(jobTestChildEnv, "1")
		if err := grandchild.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "启动孙进程失败: %v\n", err)
			os.Exit(2)
		}
		if err := BindToParent(grandchild); err != nil {
			_ = grandchild.Process.Kill()
			_ = grandchild.Wait()
			fmt.Fprintf(os.Stderr, "BindToParent 失败: %v\n", err)
			os.Exit(2)
		}
		fmt.Fprintln(os.Stdout, grandchild.Process.Pid)
		time.Sleep(60 * time.Second)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// TestBindToParentAssignsJob 验证 Start 后调用 BindToParent 会把子进程放入包内 Job Object。
func TestBindToParentAssignsJob(t *testing.T) {
	cmd := HideWindow(exec.Command(os.Args[0]))
	cmd.Env = envWith(jobTestChildEnv, "1")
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

// TestBindToParentKillsChildWhenParentKilled 验证强杀父进程后，绑定的子进程会被内核回收。
func TestBindToParentKillsChildWhenParentKilled(t *testing.T) {
	parent := HideWindow(exec.Command(os.Args[0]))
	parent.Env = envWith(jobTestParentEnv, "1")
	stdout, err := parent.StdoutPipe()
	if err != nil {
		t.Fatalf("获取父进程 stdout 管道失败: %v", err)
	}
	var stderr bytes.Buffer
	parent.Stderr = &stderr
	if err := parent.Start(); err != nil {
		t.Fatalf("启动测试父进程失败: %v", err)
	}

	var parentWaited bool
	t.Cleanup(func() {
		if !parentWaited {
			if parent.Process != nil {
				_ = parent.Process.Kill()
			}
			_ = parent.Wait()
		}
	})

	type pidResult struct {
		pid uint32
		err error
	}
	pidCh := make(chan pidResult, 1)
	go func() {
		line, err := bufio.NewReader(stdout).ReadString('\n')
		if err != nil {
			pidCh <- pidResult{err: err}
			return
		}
		n, err := strconv.ParseUint(strings.TrimSpace(line), 10, 32)
		if err != nil {
			pidCh <- pidResult{err: err}
			return
		}
		pidCh <- pidResult{pid: uint32(n)}
	}()

	var grandchildPID uint32
	select {
	case res := <-pidCh:
		if res.err != nil {
			t.Fatalf("读取孙进程 pid 失败: %v (stderr=%q)", res.err, stderr.String())
		}
		grandchildPID = res.pid
	case <-time.After(10 * time.Second):
		if parent.Process != nil {
			_ = parent.Process.Kill()
		}
		<-pidCh
		parentWaited = true
		_ = parent.Wait()
		t.Fatalf("等待父进程输出孙进程 pid 超时 (stderr=%q)", stderr.String())
	}

	// 杀父进程前先持有孙进程句柄，避免等待期间 pid 被复用导致误判。
	grandchildProc, err := windows.OpenProcess(
		windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE,
		false,
		grandchildPID,
	)
	if err != nil {
		t.Fatalf("打开孙进程 %d 句柄失败: %v", grandchildPID, err)
	}
	t.Cleanup(func() {
		_ = windows.TerminateProcess(grandchildProc, 1)
		_ = windows.CloseHandle(grandchildProc)
	})

	if err := parent.Process.Kill(); err != nil {
		t.Fatalf("强杀父进程失败: %v", err)
	}
	parentWaited = true
	// Kill 触发 TerminateProcess 会返回非零退出码，此处只等待父进程彻底退出。
	_ = parent.Wait()

	event, err := windows.WaitForSingleObject(grandchildProc, 10000)
	if err != nil {
		t.Fatalf("WaitForSingleObject 失败: %v", err)
	}
	if event != windows.WAIT_OBJECT_0 {
		t.Fatalf("父进程被强杀后孙进程 %d 在 10s 内仍未退出 (event=%d)", grandchildPID, event)
	}
}
