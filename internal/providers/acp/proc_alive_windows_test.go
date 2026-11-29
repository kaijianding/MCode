//go:build windows

package acp

import (
	"os"

	"golang.org/x/sys/windows"
)

// stillActive 是 GetExitCodeProcess 表示「进程仍在运行」的返回码，x/sys/windows 未导出该常量。
const stillActive = 259

// testProcessAlive 判断进程是否仍存活：能打开句柄且退出码仍是 STILL_ACTIVE。
func testProcessAlive(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)

	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == stillActive
}

// testKillProcess 强制结束进程；进程已退出时返回错误。
func testKillProcess(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}
