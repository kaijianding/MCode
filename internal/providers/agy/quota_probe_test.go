package agy

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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

// fakeUsageEnv 返回传给 agy 子命令的 env：loginenv.Environ 不保证带上测试进程的环境变量。
func fakeUsageEnv(t *testing.T, extra ...string) (record string, env []string) {
	t.Helper()
	record = filepath.Join(t.TempDir(), "rec.json")
	return record, append([]string{fakeAgyEnv + "=usage_cmd", "MCODE_TEST_AGY_RECORD_FILE=" + record}, extra...)
}

func readFakeRecords(t *testing.T, path string) []fakeInvocationRecord {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var recs []fakeInvocationRecord
	if err := json.Unmarshal(data, &recs); err != nil {
		t.Fatal(err)
	}
	return recs
}

func TestProbeQuotaUsesUsageCommand(t *testing.T) {
	record, env := fakeUsageEnv(t)
	h := New(Options{Binary: os.Args[0]})
	args := []string{"--gemini_dir=/tmp/x/.gemini"}

	// 刷新：没有存活进程时 ProbeQuota(spawn=false) 不拉起任何进程，随后只跑 usage 子命令。
	if _, err := ProbeQuota(context.Background(), h, os.Args[0], "acc-1", nil, args, false); !errors.Is(err, accounts.ErrNoQuotaProcess) {
		t.Fatalf("ProbeQuota(spawn=false) err = %v", err)
	}
	res, err := ProbeUsage(context.Background(), os.Args[0], env, args)
	if err != nil {
		t.Fatal(err)
	}
	if g := res.Groups[quota.GroupGemini]; g.UsedPercent != 75 {
		t.Fatalf("Groups = %+v", res.Groups)
	}
	recs := readFakeRecords(t, record)
	want := []string{"--gemini_dir=/tmp/x/.gemini", "usage", "--output-format", "json"}
	if len(recs) != 1 || !reflect.DeepEqual(recs[0].Args, want) {
		t.Fatalf("fake agy 调用 = %+v，期望只有 %v", recs, want)
	}

	// 旧版 agy 不认识 usage：返回 ErrUsageUnsupported，交给调用方回退。
	if _, err := ProbeUsage(context.Background(), os.Args[0], append(env, "MCODE_TEST_USAGE_OLD=1"), args); !errors.Is(err, accounts.ErrUsageUnsupported) {
		t.Fatalf("旧版 agy err = %v，期望 ErrUsageUnsupported", err)
	}
}

func TestParseLoginStatus(t *testing.T) {
	for out, want := range map[string]string{
		"Signed in as user@example.com (Google OAuth).\n":  "user@example.com",
		"Fetching...\nSigned in as a@b.co (Google OAuth).": "a@b.co",
		"Not signed in": "",
		"Signed in as ": "",
	} {
		if got := ParseLoginStatus(out); got != want {
			t.Errorf("ParseLoginStatus(%q) = %q，期望 %q", out, got, want)
		}
	}

	record, env := fakeUsageEnv(t, "MCODE_TEST_LOGIN_STATUS=in")
	email, err := RunLoginStatus(context.Background(), os.Args[0], env, []string{"--gemini_dir=/tmp/x/.gemini"})
	if err != nil || email != "user@example.com" {
		t.Fatalf("RunLoginStatus = %q, %v", email, err)
	}
	if recs := readFakeRecords(t, record); !reflect.DeepEqual(recs[0].Args, []string{"--gemini_dir=/tmp/x/.gemini", "login", "--status"}) {
		t.Fatalf("参数 = %v", recs[0].Args)
	}
	_, env = fakeUsageEnv(t, "MCODE_TEST_LOGIN_STATUS=out")
	if _, err := RunLoginStatus(context.Background(), os.Args[0], env, nil); !errors.Is(err, accounts.ErrNotLoggedIn) {
		t.Fatalf("退出码 1 err = %v，期望 ErrNotLoggedIn", err)
	}
	_, env = fakeUsageEnv(t)
	if _, err := RunLoginStatus(context.Background(), os.Args[0], env, nil); !errors.Is(err, accounts.ErrLoginStatusUnsupported) {
		t.Fatalf("退出码 2 err = %v，期望 ErrLoginStatusUnsupported", err)
	}
}
