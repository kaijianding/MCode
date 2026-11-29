//go:build !windows

package acp

import "syscall"

// testProcessAlive 判断进程是否仍存活；信号 0 只做存在性与权限检查，不投递信号。
func testProcessAlive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

// testKillProcess 用 SIGKILL 强制结束进程。
func testKillProcess(pid int) error {
	return syscall.Kill(pid, syscall.SIGKILL)
}
