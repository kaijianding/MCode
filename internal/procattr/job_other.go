//go:build !windows

package procattr

import "os/exec"

// BindToParent 在非 Windows 平台上为空操作，由进程组与信号机制清理子进程。
func BindToParent(cmd *exec.Cmd) error {
	return nil
}
