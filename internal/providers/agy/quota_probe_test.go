package agy

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"mcode/internal/harness"
	"mcode/internal/providers/agy/accounts"
	"mcode/internal/providers/agy/quota"
)

func TestProbeQuotaNoSpawnWithoutProcess(t *testing.T) {
	h := New(Options{Binary: os.Args[0]})
	_, err := ProbeQuota(context.Background(), h, os.Args[0], "acc-1", nil, nil, false)
	if !errors.Is(err, accounts.ErrNoQuotaProcess) {
		t.Fatalf("expected ErrNoQuotaProcess, got %v", err)
	}
}

func TestAccountACPPIDsTracksResidentAndExcludesPrintMode(t *testing.T) {
	router := &acpTestRouter{bound: map[string]string{}}
	h := New(Options{Binary: os.Args[0], Router: router})
	turn := harness.Turn{
		ThreadID:  "quota-probe-resident",
		SessionID: "bound-account",
		WorkDir:   t.TempDir(),
		Env:       []string{fakeAgyEnv + "=acp_transport", "MCODE_TEST_ACP_HOLD=1"},
	}
	t.Cleanup(func() { h.EvictThread(turn.ThreadID) })

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := h.runACP(ctx, turn, func(harness.Event) {}); err != nil {
		t.Fatalf("runACP failed: %v", err)
	}

	wantPIDs := h.acp.ProcessRootPIDs(turn.ThreadID)
	if len(wantPIDs) != 1 {
		t.Fatalf("expected 1 resident ACP PID, got %v", wantPIDs)
	}

	// print mode 进程只记录在 h.roots 中，不得混入 AccountACPPIDs。
	h.roots.Set("print-thread", 999999)
	t.Cleanup(func() { h.roots.Clear("print-thread", 999999) })

	got := h.AccountACPPIDs("bound-account")
	if !reflect.DeepEqual(got, wantPIDs) {
		t.Fatalf("AccountACPPIDs = %v, want %v", got, wantPIDs)
	}

	h.EvictThread(turn.ThreadID)
	if after := h.AccountACPPIDs("bound-account"); len(after) != 0 {
		t.Fatalf("expected empty AccountACPPIDs after evict, got %v", after)
	}
}

func TestLiveAgyLocalQuota(t *testing.T) {
	if os.Getenv("MCODE_AGY_QUOTA_LIVE") != "1" {
		t.Skip("set MCODE_AGY_QUOTA_LIVE=1 to run live agy local quota test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	res, err := ProbeQuota(ctx, nil, DefaultBinary, accounts.SystemAccountID, []string{"AGY_CLI_DISABLE_AUTO_UPDATE=true"}, nil, true)
	if err != nil {
		t.Fatalf("ProbeQuota live failed: %v", err)
	}
	b7d, ok := res.Groups[quota.GroupGemini+" 7d"]
	if !ok {
		t.Fatalf("missing %q in result groups: %+v", quota.GroupGemini+" 7d", res.Groups)
	}
	t.Logf("Tier=%q, %s 7d: used=%.1f%% reset=%s, %s 5h: %+v",
		res.Tier, quota.GroupGemini, b7d.UsedPercent, b7d.ResetAt.Format(time.RFC3339),
		quota.GroupGemini, res.Groups[quota.GroupGemini])
}
