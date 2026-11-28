package acp

import (
	"testing"

	"mcode/internal/harness"
)

func TestVibeRequestedMode(t *testing.T) {
	t.Parallel()
	allModes := []string{"ask", "accept-edits", "smart-approve", "auto-approve"}

	tests := []struct {
		name      string
		mode      string
		available []string
		want      string
	}{
		{"readonly 映射 ask", string(harness.ModeReadOnly), allModes, "ask"},
		{"supervised 映射 ask", string(harness.ModeSupervised), allModes, "ask"},
		{"autoAcceptEdits 映射 accept-edits", string(harness.ModeAutoAcceptEdits), allModes, "accept-edits"},
		{"auto 映射 smart-approve", string(harness.ModeAuto), allModes, "smart-approve"},
		{"fullAccess 映射 auto-approve", string(harness.ModeFullAccess), allModes, "auto-approve"},
		{"空串映射 ask", "", allModes, "ask"},
		{"未知档位映射 ask", "unknown", allModes, "ask"},
		{"目标不在可用列表时返回空串", string(harness.ModeAuto), []string{"ask", "auto-approve"}, ""},
		{"可用列表为空时返回空串", string(harness.ModeReadOnly), nil, ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := VibeRequestedMode(tc.mode, tc.available); got != tc.want {
				t.Errorf("VibeRequestedMode(%q, %v) = %q, expected %q", tc.mode, tc.available, got, tc.want)
			}
		})
	}
}
