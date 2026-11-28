package acp

import (
	"slices"

	"mcode/internal/harness"
)

// Mistral Vibe 的 ACP 会话审批策略 ID。
const (
	vibeModeAsk          = "ask"
	vibeModeAcceptEdits  = "accept-edits"
	vibeModeSmartApprove = "smart-approve"
	vibeModeAutoApprove  = "auto-approve"
)

// VibeRequestedMode 返回本轮应切换到的 Mistral Vibe 会话审批策略 ID，空串表示不切换。
func VibeRequestedMode(mode string, available []string) string {
	var wanted string
	switch harness.PermissionMode(mode) {
	case harness.ModeReadOnly, harness.ModeSupervised:
		wanted = vibeModeAsk
	case harness.ModeAutoAcceptEdits:
		wanted = vibeModeAcceptEdits
	case harness.ModeAuto:
		wanted = vibeModeSmartApprove
	case harness.ModeFullAccess:
		wanted = vibeModeAutoApprove
	default:
		wanted = vibeModeAsk
	}
	if !slices.Contains(available, wanted) {
		return ""
	}
	return wanted
}
