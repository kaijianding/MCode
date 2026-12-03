package mcodeui

import (
	"errors"
	"os"
	"runtime"
	"sync"

	"mcode/internal/clishim"
	"mcode/internal/locale"
)

var aboutBundleExePath = sync.OnceValue(func() string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if _, bin, ok := clishim.BundlePath(exe); ok {
		return bin
	}
	return ""
})

// aboutCLIExecutable 与 aboutInstallCLI 为包级钩子，测试时替换以避免依赖真实 .app bundle 或修改系统目录。
var (
	aboutCLIExecutable = aboutBundleExePath
	aboutInstallCLI    = clishim.Install
)

// startAboutCLIInstall 在后台安装 mcode 命令行脚本，结果写入关于页状态并触发重绘。
func startAboutCLIInstall(st *SettingsState) {
	globalAboutState.mu.Lock()
	if globalAboutState.installingCLI {
		globalAboutState.mu.Unlock()
		return
	}
	globalAboutState.installingCLI = true
	globalAboutState.cliMsg = ""
	globalAboutState.cliErr = ""
	globalAboutState.mu.Unlock()

	if st != nil {
		st.invalidate()
	}

	go runAboutCLIInstall(st, aboutCLIExecutable())
}

// runAboutCLIInstall 同步执行一次命令行安装并写入页面状态；拆出便于单元测试直接驱动。
func runAboutCLIInstall(st *SettingsState, exe string) {
	target, err := aboutInstallCLI(exe)

	globalAboutState.mu.Lock()
	globalAboutState.installingCLI = false
	switch {
	case errors.Is(err, clishim.ErrCanceled):
		globalAboutState.cliMsg = ""
		globalAboutState.cliErr = ""
	case err != nil:
		globalAboutState.cliErr = err.Error()
		globalAboutState.cliMsg = ""
	default:
		globalAboutState.cliMsg = locale.T("setExtAboutCLIInstalled", "path", target)
		globalAboutState.cliErr = ""
	}
	globalAboutState.mu.Unlock()

	if st != nil {
		st.invalidate()
	}
}
