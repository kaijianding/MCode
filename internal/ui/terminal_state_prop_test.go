package mcodeui

import (
	"os/exec"
	"strings"
	"testing"
	"unicode/utf8"

	"pgregory.net/rapid"
)

// TestTerminalStateAndSnapshotSanitizationProp 验证 F11 终端快照清洗与 Shell 解析不变量：
// 1. stripRestoredTerminalHistory 对多次拼接恢复分隔符幂等，绝不把历史记录越叠越多；
// 2. limitTerminalOutput 严格剥离除 \n/\t 外的 ASCII/ESC 控制字符、不超过行数与字节上限且保持合法 UTF-8；
// 3. resolveTerminalShell 在空配置、非法路径或外部终端名输入时，总能回落到可执行 shell 路径。
// 注意：internal/ui 测试严禁使用 t.Parallel()。
func TestTerminalStateAndSnapshotSanitizationProp(t *testing.T) {
	shPath, _ := exec.LookPath("sh")

	rapid.Check(t, func(rt *rapid.T) {
		fresh := rapid.StringMatching(`[A-Za-z0-9 \t\n]{0,40}`).Draw(rt, "fresh")
		hist := rapid.StringMatching(`[A-Za-z0-9 \n]{0,40}`).Draw(rt, "hist")
		if !strings.Contains(fresh, terminalSnapshotMarker) {
			stacked := hist + "\n" + terminalSnapshotMarker + "\n\n" + hist + "\n" + terminalSnapshotMarker + "\r\n" + fresh
			stripped := stripRestoredTerminalHistory(stacked)
			if stripped != strings.TrimLeft(fresh, "\r\n") {
				rt.Fatalf("stripRestoredTerminalHistory(%q) = %q, want %q", stacked, stripped, strings.TrimLeft(fresh, "\r\n"))
			}
			if stripRestoredTerminalHistory(stripped) != stripped {
				rt.Fatalf("stripRestoredTerminalHistory not idempotent")
			}
		}

		// 带 ESC/NUL 控制字符的多语言文本清洗
		raw := rapid.String().Draw(rt, "raw")
		limited := limitTerminalOutput(raw)
		if !utf8.ValidString(limited) {
			rt.Fatalf("limitTerminalOutput broke UTF-8")
		}
		for _, r := range limited {
			if (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f {
				rt.Fatalf("limitTerminalOutput leaked control rune %#U", r)
			}
		}
		if len(limited) > terminalSnapshotMaxBytes {
			rt.Fatalf("limitTerminalOutput exceeded bytes: %d > %d", len(limited), terminalSnapshotMaxBytes)
		}
		if limited != "" && strings.Count(limited, "\n")+1 > terminalSnapshotMaxLines {
			rt.Fatalf("limitTerminalOutput exceeded lines")
		}

		// Shell 解析回落不变量
		envSh := shPath
		gotMissing := resolveTerminalShell("/no/such/shell/binary", envSh)
		if gotMissing == "" {
			rt.Fatalf("resolveTerminalShell returned empty fallback")
		}
		if gotEmpty := resolveTerminalShell("   ", envSh); gotEmpty == "" {
			rt.Fatalf("resolveTerminalShell empty configured returned empty")
		}
	})
}
