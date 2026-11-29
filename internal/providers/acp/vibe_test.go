package acp

import (
	"context"
	"testing"

	"mcode/internal/harness"
)

type panicOnInteractApprover struct {
	t *testing.T
}

func (a panicOnInteractApprover) Approve(context.Context, harness.ApprovalRequest) (harness.Decision, error) {
	return harness.DecisionDeny, nil
}

func (a panicOnInteractApprover) Interact(_ context.Context, req harness.ApprovalRequest) (harness.ApprovalResponse, error) {
	a.t.Fatalf("unexpected Interact call: %+v", req)
	return harness.ApprovalResponse{}, nil
}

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

func TestVibeWorkspaceTrustNoPromptWhenRepoDeclined(t *testing.T) {
	t.Parallel()
	approver := panicOnInteractApprover{t: t}

	tests := []struct {
		name     string
		approver harness.Approver
		trust    *vibeWorkspaceTrust
	}{
		{
			name:     "repoExplicitlyUntrusted 为 true",
			approver: approver,
			trust: &vibeWorkspaceTrust{
				Status: "untrusted",
				Details: &vibeWorkspaceTrustDetails{
					Cwd:                     "/work/repo",
					RepoRoot:                "/work/repo",
					RepoExplicitlyUntrusted: true,
					AvailableDecisions:      []string{"trust_cwd", "decline"},
				},
			},
		},
		{
			name:     "details 为 nil",
			approver: approver,
			trust: &vibeWorkspaceTrust{
				Status:  "untrusted",
				Details: nil,
			},
		},
		{
			name:     "status 为 trusted",
			approver: approver,
			trust: &vibeWorkspaceTrust{
				Status: "trusted",
				Details: &vibeWorkspaceTrustDetails{
					Cwd:                "/work/repo/sub",
					RepoRoot:           "/work/repo",
					AvailableDecisions: []string{"trust_repo", "trust_cwd", "decline"},
				},
			},
		},
		{
			name:     "Approver 为 nil",
			approver: nil,
			trust: &vibeWorkspaceTrust{
				Status: "untrusted",
				Details: &vibeWorkspaceTrustDetails{
					Cwd:                "/work/repo/sub",
					RepoRoot:           "/work/repo",
					AvailableDecisions: []string{"trust_repo", "trust_cwd", "decline"},
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			askVibeWorkspaceTrust(context.Background(), nil, harness.Turn{Approver: tc.approver}, "sid-1", tc.trust)
		})
	}
}
