package agentconf

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	// 隔离宿主进程继承的 MCODE_DATA，避免测试在 opts.DataDir 为空时读到真实配置。
	_ = os.Unsetenv("MCODE_DATA")
	os.Exit(m.Run())
}
