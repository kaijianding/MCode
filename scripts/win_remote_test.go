package scripts_test

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

func TestWinRemoteScript(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("win_remote.sh 是 macOS/Linux 的 bash 脚本")
	}
	data, err := os.ReadFile("win_remote.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := string(data)
	for _, want := range []string{
		"sync",
		"test",
		"install",
		"relaunch_app.ps1",
		"-LogonType Interactive",
		"windows/amd64",
		"-skip-notarize",
		"BatchMode=yes",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("win_remote.sh 缺少 %q", want)
		}
	}

	bashPath, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("系统缺少 bash，跳过帮助输出检查")
	}
	cmd := exec.Command(bashPath, "win_remote.sh", "-h")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("error=%v\n%s", err, output)
	}
	if !strings.Contains(string(output), "install") {
		t.Fatalf("帮助信息缺少 install:\n%s", output)
	}
}
