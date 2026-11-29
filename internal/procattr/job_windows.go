//go:build windows

package procattr

import (
	"fmt"
	"os/exec"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	parentJobOnce sync.Once
	parentJob     windows.Handle
	parentJobErr  error
)

func ensureParentJob() (windows.Handle, error) {
	parentJobOnce.Do(func() {
		job, err := windows.CreateJobObject(nil, nil)
		if err != nil {
			parentJobErr = fmt.Errorf("procattr: 创建 Job Object 失败: %w", err)
			return
		}
		var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if _, err := windows.SetInformationJobObject(
			job,
			windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)),
			uint32(unsafe.Sizeof(info)),
		); err != nil {
			_ = windows.CloseHandle(job)
			parentJobErr = fmt.Errorf("procattr: 配置 Job Object 失败: %w", err)
			return
		}
		// 句柄在进程生命周期内永不关闭，确保主进程意外强杀时由内核关闭句柄并触发 KILL_ON_JOB_CLOSE。
		parentJob = job
	})
	return parentJob, parentJobErr
}

func parentJobHandle() (windows.Handle, error) {
	return ensureParentJob()
}

// BindToParent 将已启动的 cmd 绑定到进程级 KILL_ON_JOB_CLOSE Job Object。
func BindToParent(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	pid := cmd.Process.Pid
	if pid <= 0 {
		return nil
	}
	job, err := ensureParentJob()
	if err != nil {
		return err
	}
	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return fmt.Errorf("procattr: 打开进程 %d 失败: %w", pid, err)
	}
	defer windows.CloseHandle(proc)
	if err := windows.AssignProcessToJobObject(job, proc); err != nil {
		return fmt.Errorf("procattr: 绑定进程 %d 到 Job Object 失败: %w", pid, err)
	}
	return nil
}
