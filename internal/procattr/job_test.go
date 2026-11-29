package procattr

import (
	"os/exec"
	"testing"
)

// TestBindToParentNilProcess 验证未启动的命令调用 BindToParent 返回 nil。
func TestBindToParentNilProcess(t *testing.T) {
	if err := BindToParent(nil); err != nil {
		t.Fatalf("BindToParent(nil) = %v，期望 nil", err)
	}
	cmd := exec.Command("echo", "ok")
	if err := BindToParent(cmd); err != nil {
		t.Fatalf("BindToParent(未启动命令) = %v，期望 nil", err)
	}
}
