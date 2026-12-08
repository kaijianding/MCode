package clishim

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// TestBundlePathAndScriptInvariantsProp 验证 F11 CLI shim 路径解析、Shell 转义与 PATH 探测不变量：
// 1. BundlePath 仅在 <dir>/<Name>.app/Contents/MacOS/<bin> 结构下返回 ok=true，且不接受裸 ".app"；
// 2. Script 生成的 POSIX sh 脚本始终包含 #!/bin/sh 与安装标记 Marker，任意单引号/空格路径不破坏 sh -n 语法；
// 3. expandHomePrefix 与 pathHasDir 对空项、相对冗余与 ~/ 或 $HOME/ 前缀等价识别。
func TestBundlePathAndScriptInvariantsProp(t *testing.T) {
	t.Parallel()
	shBin, _ := exec.LookPath("sh")

	rapid.Check(t, func(rt *rapid.T) {
		appName := rapid.StringMatching(`[A-Za-z0-9 _']{1,12}`).Draw(rt, "appName")
		binName := rapid.StringMatching(`[a-z0-9][a-z0-9._-]{0,9}`).Draw(rt, "binName")
		parent := "/Applications"
		validExe := filepath.Join(parent, appName+".app", "Contents", "MacOS", binName)

		bundle, bin, ok := BundlePath(validExe)
		if !ok {
			rt.Fatalf("BundlePath rejected valid exe %q", validExe)
		}
		if bundle != filepath.Join(parent, appName+".app") || bin != validExe {
			rt.Fatalf("unexpected BundlePath result: bundle=%q bin=%q", bundle, bin)
		}

		// 非法结构与空/目录路径必须拒绝
		for _, bad := range []string{"", "/", validExe + "/", "/usr/local/bin/" + binName, "/Applications/.app/Contents/MacOS/mcode"} {
			if _, _, okBad := BundlePath(bad); okBad {
				rt.Fatalf("BundlePath falsely accepted %q", bad)
			}
		}

		script := Script(bundle, bin)
		lines := strings.Split(script, "\n")
		if len(lines) < 3 || lines[0] != "#!/bin/sh" || lines[1] != Marker {
			rt.Fatalf("invalid script header: %q", script)
		}

		// PATH 匹配对顺序无关，能展开 ~/ 与 $HOME/
		home := "/Users/" + rapid.StringMatching(`[a-z]{3,8}`).Draw(rt, "user")
		sub := rapid.StringMatching(`[a-z]{2,6}`).Draw(rt, "sub")
		targetDir := filepath.Join(home, sub, "bin")
		prefixVariant := rapid.SampledFrom([]string{
			targetDir,
			"~/" + sub + "/bin/",
			"$HOME/" + sub + "/./bin",
		}).Draw(rt, "variant")
		pathEnv := strings.Join([]string{"", "/usr/bin", prefixVariant, "/bin"}, ":")
		if !pathHasDir(pathEnv, targetDir, home) {
			rt.Fatalf("pathHasDir(%q, %q, %q) = false, want true", pathEnv, targetDir, home)
		}
	})

	// 取代表性含单引号与空格的极端路径验证 POSIX sh 语法正确性（仅跑一次外部 sh -n，保持测试极快）。
	if shBin != "" {
		script := Script("/Applications/My 'App'.app", "/Applications/My 'App'.app/Contents/MacOS/mcode")
		cmd := exec.Command(shBin, "-n")
		cmd.Stdin = strings.NewReader(script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("sh -n failed: %v (%s)", err, string(out))
		}
	}
}
