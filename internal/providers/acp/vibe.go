package acp

import (
	"context"
	"log"
	"slices"

	"mcode/internal/harness"
	"mcode/internal/locale"
)

type vibeWorkspaceTrust struct {
	Status  string                     `json:"status"`
	Details *vibeWorkspaceTrustDetails `json:"details"`
}

type vibeWorkspaceTrustDetails struct {
	Cwd                     string   `json:"cwd"`
	RepoRoot                string   `json:"repoRoot"`
	DetectedFiles           []string `json:"detectedFiles"`
	RepoDetectedFiles       []string `json:"repoDetectedFiles"`
	RepoExplicitlyUntrusted bool     `json:"repoExplicitlyUntrusted"`
	SettingsPath            string   `json:"settingsPath"`
	AvailableDecisions      []string `json:"availableDecisions"`
}

// askVibeWorkspaceTrust 在 Vibe 首次新建会话且目录未受信任时询问用户，并将决定下发给 _trust/decision。
func askVibeWorkspaceTrust(ctx context.Context, conn *Conn, turn harness.Turn, sid string, trust *vibeWorkspaceTrust) {
	// shortcut: Vibe 3.1.5 不区分子目录已拒绝与未决定，子目录选不信任后新线程仍会再问，Vibe 给出该状态后改用它
	if trust == nil || trust.Status != "untrusted" || trust.Details == nil || trust.Details.RepoExplicitlyUntrusted || len(trust.Details.AvailableDecisions) == 0 {
		return
	}
	interactor, ok := turn.Approver.(harness.Interactor)
	if !ok || interactor == nil {
		return
	}

	choices := make([]harness.QuestionChoice, 0, len(trust.Details.AvailableDecisions))
	decisionsByLabel := make(map[string]string, len(trust.Details.AvailableDecisions))
	for _, d := range trust.Details.AvailableDecisions {
		var label, detail string
		switch d {
		case "trust_repo":
			label, detail = locale.T("provVibeTrustRepo"), trust.Details.RepoRoot
		case "trust_cwd":
			label, detail = locale.T("provVibeTrustDir"), trust.Details.Cwd
		case "decline":
			label = locale.T("provVibeDeclineTrust")
		default:
			continue
		}
		choices = append(choices, harness.QuestionChoice{Label: label, Detail: detail})
		decisionsByLabel[label] = d
	}
	if len(choices) == 0 {
		return
	}

	questionID := "vibe-trust-" + sid
	req := harness.ApprovalRequest{
		Kind:     harness.RequestKindQuestion,
		ToolName: "ask_question",
		ToolID:   questionID,
		Summary:  locale.T("provVibeTrustDir"),
		Questions: []harness.Question{{
			ID:          questionID,
			Prompt:      locale.T("provVibeTrustPrompt"),
			Choices:     choices,
			AllowsOther: false,
		}},
	}
	response, interactErr := interactor.Interact(ctx, req)
	if interactErr != nil {
		harness.AckDelivery(turn.Approver, req, interactErr)
		return
	}

	var decision string
	if !response.Skipped && len(response.Answers[questionID]) > 0 {
		decision = decisionsByLabel[response.Answers[questionID][0]]
	}
	if decision == "" || ctx.Err() != nil {
		harness.AckDelivery(turn.Approver, req, nil)
		return
	}

	err := conn.Call(ctx, "_trust/decision", map[string]any{
		"sessionId": sid,
		"decision":  decision,
	}, nil)
	harness.AckDelivery(turn.Approver, req, err)
	if err != nil {
		log.Printf("acp: vibe _trust/decision failed: %v", err)
	}
}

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
