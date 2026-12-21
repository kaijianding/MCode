package quota

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"
)

func TestParseLsofPorts(t *testing.T) {
	output := `COMMAND   PID   USER   FD   TYPE             DEVICE SIZE/OFF NODE NAME
agy     12345 user   23u  IPv4 0x1234567890      0t0  TCP 127.0.0.1:54322 (LISTEN)
agy     12345 user   24u  IPv4 0x1234567891      0t0  TCP 127.0.0.1:54321 (LISTEN)
agy     12345 user   25u  IPv6 0x1234567892      0t0  TCP [::1]:54321 (LISTEN)
agy     12345 user   26u  IPv4 0x1234567893      0t0  TCP 127.0.0.1:54330 (ESTABLISHED)
agy     12345 user   27u  IPv4 0x1234567894      0t0  TCP *:54325 (LISTEN)
`
	got := parseLsofPorts(output)
	want := []int{54321, 54322, 54325}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseLsofPorts = %v, want %v", got, want)
	}
}

func TestParseNetstatPorts(t *testing.T) {
	output := `
Active Connections

  Proto  Local Address          Foreign Address        State           PID
  TCP    127.0.0.1:50002        0.0.0.0:0              LISTENING       4321
  TCP    127.0.0.1:50001        0.0.0.0:0              LISTENING       4321
  TCP    [::1]:50003            [::]:0                 LISTENING       4321
  TCP    127.0.0.1:50004        0.0.0.0:0              ESTABLISHED     4321
  TCP    127.0.0.1:50005        0.0.0.0:0              LISTENING       9999
`
	got := parseNetstatPorts(output, 4321)
	want := []int{50001, 50002, 50003}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseNetstatPorts = %v, want %v", got, want)
	}
}

func TestParseProcNetTCPListenPorts(t *testing.T) {
	inodes := map[string]struct{}{
		"1001": {},
		"1002": {},
		"1003": {},
		"1004": {},
		"1005": {},
		"2001": {},
		"2002": {},
		"2003": {},
		"2004": {},
	}

	tcpContent := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:D432 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 1001 1 0000000000000000 100 0 0 10 0
   1: 00000000:D431 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 1002 1 0000000000000000 100 0 0 10 0
   2: 0100007F:D432 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 1003 1 0000000000000000 100 0 0 10 0
   3: 0100007F:D43A 0100007F:9999 01 00000000:00000000 00:00000000 00000000  1000        0 1004 1 0000000000000000 100 0 0 10 0
   4: 0100007F:D433 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 9999 1 0000000000000000 100 0 0 10 0
   5: 0A00000A:D434 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 1005 1 0000000000000000 100 0 0 10 0
`
	gotTCP := parseProcNetTCPListenPorts(tcpContent, inodes)
	wantTCP := []int{54322, 54321}
	if !reflect.DeepEqual(gotTCP, wantTCP) {
		t.Fatalf("parseProcNetTCPListenPorts(tcp) = %v, want %v", gotTCP, wantTCP)
	}

	tcp6Content := `  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000001000000:D435 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 2001 1 0000000000000000 100 0 0 10 0
   1: 00000000000000000000000000000000:D436 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 2002 1 0000000000000000 100 0 0 10 0
   2: 20010DB8000000000000000000000001:D437 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 2003 1 0000000000000000 100 0 0 10 0
   3: 00000000000000000000000001000000:D438 00000000000000000000000001000000:9999 01 00000000:00000000 00:00000000 00000000  1000        0 2004 1 0000000000000000 100 0 0 10 0
   4: 00000000000000000000000001000000:D439 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 8888 1 0000000000000000 100 0 0 10 0
`
	gotTCP6 := parseProcNetTCPListenPorts(tcp6Content, inodes)
	wantTCP6 := []int{54325, 54326}
	if !reflect.DeepEqual(gotTCP6, wantTCP6) {
		t.Fatalf("parseProcNetTCPListenPorts(tcp6) = %v, want %v", gotTCP6, wantTCP6)
	}

	if gotEmpty := parseProcNetTCPListenPorts(tcpContent, nil); gotEmpty != nil {
		t.Fatalf("parseProcNetTCPListenPorts(nil inodes) = %v, want nil", gotEmpty)
	}
}

func TestListenPortsFromProcDir(t *testing.T) {
	root := t.TempDir()
	pid := 4321
	fdDir := filepath.Join(root, strconv.Itoa(pid), "fd")
	netDir := filepath.Join(root, strconv.Itoa(pid), "net")
	if err := os.MkdirAll(fdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(netDir, 0o755); err != nil {
		t.Fatal(err)
	}

	links := map[string]string{
		"0": "/dev/null",
		"3": "socket:[12345]",
		"4": "socket:[12346]",
		"5": "pipe:[99999]",
	}
	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(fdDir, name)); err != nil {
			t.Fatal(err)
		}
	}

	tcpContent := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:D432 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 12345 1 0000000000000000 100 0 0 10 0
   1: 0100007F:D433 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 77777 1 0000000000000000 100 0 0 10 0
`
	if err := os.WriteFile(filepath.Join(netDir, "tcp"), []byte(tcpContent), 0o644); err != nil {
		t.Fatal(err)
	}

	// tcp6 不存在时应正常跳过。
	got, err := listenPortsFromProcDir(root, pid)
	if err != nil {
		t.Fatalf("listenPortsFromProcDir failed: %v", err)
	}
	want := []int{54322}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("listenPortsFromProcDir = %v, want %v", got, want)
	}

	// 补充 tcp6 并验证跨 tcp/tcp6 去重和顺序。
	tcp6Content := `  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000001000000:D432 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 12346 1 0000000000000000 100 0 0 10 0
`
	if err := os.WriteFile(filepath.Join(netDir, "tcp6"), []byte(tcp6Content), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err = listenPortsFromProcDir(root, pid)
	if err != nil {
		t.Fatalf("listenPortsFromProcDir with tcp6 failed: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("listenPortsFromProcDir with tcp6 = %v, want %v", got, want)
	}

	// 还没有监听时返回 nil, nil。
	noListenPID := 4322
	if err := os.MkdirAll(filepath.Join(root, strconv.Itoa(noListenPID), "fd"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err = listenPortsFromProcDir(root, noListenPID)
	if err != nil || got != nil {
		t.Fatalf("listenPortsFromProcDir(no listen) = (%v, %v), want (nil, nil)", got, err)
	}

	// 进程不存在时返回错误。
	if _, err := listenPortsFromProcDir(root, 99999); err == nil {
		t.Fatal("expected error for missing proc pid, got nil")
	}
}

func TestLocalClient_FetchSuccessAndTierFallback(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Connect-Protocol-Version") != "1" {
			t.Errorf("missing Connect-Protocol-Version header: %q", r.Header.Get("Connect-Protocol-Version"))
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("unexpected Content-Type: %q", r.Header.Get("Content-Type"))
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case localSummaryPath:
			var req struct {
				ForceRefresh bool `json:"forceRefresh"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !req.ForceRefresh {
				t.Fatalf("unexpected summary req: err=%v, req=%+v", err, req)
			}
			_, _ = w.Write([]byte(`{"response":{"groups":[{"displayName":"Gemini Models","buckets":[{"bucketId":"gemini-weekly","window":"weekly","remainingFraction":0.66,"resetTime":"2026-12-03T07:01:54Z"},{"bucketId":"gemini-5h","window":"5h","remainingFraction":0.91,"resetTime":"2026-11-29T05:26:12Z"}]}]}}`))
		case localUserStatusPath:
			var req struct {
				Metadata map[string]string `json:"metadata"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Metadata["ideName"] != "antigravity" {
				t.Fatalf("unexpected userStatus req: err=%v, req=%+v", err, req)
			}
			_, _ = w.Write([]byte(`{
				"userStatus": {
					"email": "user@example.com",
					"name": "Test User",
					"cascadeModelConfigData": {
						"clientModelConfigs": [
							{
								"modelId": "gemini-2.5-pro",
								"label": "Gemini 2.5 Pro",
								"quotaInfo": {"remainingFraction": 0.95, "resetTime": "2026-11-29T05:26:12Z"}
							},
							{
								"modelId": "gemini-2.5-flash",
								"label": "Gemini 2.5 Flash",
								"quotaInfo": {"remainingFraction": 0.50, "resetTime": "2026-11-29T05:26:12Z"}
							},
							{
								"modelId": "claude-sonnet-4-5",
								"label": "Claude Sonnet 4.5",
								"quotaInfo": {"remainingFraction": 0.40, "resetTime": "2026-11-29T06:00:00Z"}
							}
						]
					},
					"userTier": {"name": "Google AI Ultra"},
					"planStatus": {"planInfo": {"planName": "Fallback Plan"}}
				}
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}

	client := &LocalClient{}
	res, err := client.Fetch(context.Background(), []int{port})
	if err != nil {
		t.Fatalf("LocalClient.Fetch failed: %v", err)
	}

	if res.Email != "user@example.com" {
		t.Errorf("Email = %q, want user@example.com", res.Email)
	}
	if res.Name != "Test User" {
		t.Errorf("Name = %q, want Test User", res.Name)
	}
	if res.Tier != "Google AI Ultra" {
		t.Errorf("Tier = %q, want Google AI Ultra", res.Tier)
	}

	g5h, ok := res.Groups[GroupGemini]
	if !ok {
		t.Fatalf("missing %s", GroupGemini)
	}
	if math.Abs(g5h.UsedPercent-9.0) > 1e-9 {
		t.Errorf("Gemini 5h UsedPercent = %f, want 9.0", g5h.UsedPercent)
	}
	if !g5h.ResetAt.Equal(time.Date(2026, 11, 29, 5, 26, 12, 0, time.UTC)) {
		t.Errorf("Gemini 5h ResetAt = %v", g5h.ResetAt)
	}

	g7d, ok := res.Groups[GroupGemini+" 7d"]
	if !ok {
		t.Fatalf("missing %s 7d", GroupGemini)
	}
	if math.Abs(g7d.UsedPercent-34.0) > 1e-9 {
		t.Errorf("Gemini 7d UsedPercent = %f, want 34.0", g7d.UsedPercent)
	}
	if !g7d.ResetAt.Equal(time.Date(2026, 12, 3, 7, 1, 54, 0, time.UTC)) {
		t.Errorf("Gemini 7d ResetAt = %v", g7d.ResetAt)
	}

	// gemini-2.5-pro (used 5%) 与 Gemini Models 5h (9%) 融合，取较大值 9%
	if got := res.Groups["gemini-2.5-pro"].UsedPercent; math.Abs(got-9.0) > 1e-9 {
		t.Errorf("gemini-2.5-pro UsedPercent = %f, want 9.0", got)
	}
	// gemini-2.5-flash (used 50%) 与 Gemini Models 5h (9%) 融合，取较大值 50%
	if got := res.Groups["gemini-2.5-flash"].UsedPercent; math.Abs(got-50.0) > 1e-9 {
		t.Errorf("gemini-2.5-flash UsedPercent = %f, want 50.0", got)
	}
	// Claude and GPT models 缺失 5h，用 claude-sonnet-4-5 的 60% 回填
	if got := res.Groups[GroupClaudeGPT].UsedPercent; math.Abs(got-60.0) > 1e-9 {
		t.Errorf("%s UsedPercent = %f, want 60.0", GroupClaudeGPT, got)
	}
}

func TestLocalClient_SendsCSRFTokenFromDaemonFile(t *testing.T) {
	const token = "csrf-token-1"
	var gotToken string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(csrfHeader) == "" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"unauthenticated","message":"unauthenticated: missing CSRF token"}`))
			return
		}
		gotToken = r.Header.Get(csrfHeader)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case localSummaryPath:
			_, _ = w.Write([]byte(`{"response":{"groups":[{"displayName":"Gemini Models","buckets":[{"bucketId":"gemini-5h","window":"5h","remainingFraction":0.9,"resetTime":"2026-12-20T20:15:44Z"}]}]}}`))
		case localUserStatusPath:
			_, _ = w.Write([]byte(`{"userStatus":{"email":"user@example.com","userTier":{"name":"Google AI Pro"}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	disc := fmt.Sprintf(`{"pid":1,"httpPort":%d,"csrfToken":%q}`, port, token)
	if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("cli_%d.json", port)), []byte(disc), 0o600); err != nil {
		t.Fatal(err)
	}

	client := &LocalClient{HTTPClient: srv.Client(), DaemonDir: dir}
	res, err := client.Fetch(context.Background(), []int{port})
	if err != nil {
		t.Fatalf("LocalClient.Fetch failed: %v", err)
	}
	if gotToken != token {
		t.Errorf("csrf header = %q, want %q", gotToken, token)
	}
	if res.Tier != "Google AI Pro" {
		t.Errorf("Tier = %q, want Google AI Pro", res.Tier)
	}
}

func TestLocalClient_TOSViolationReturnsForbidden(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"code":"permission_denied","message":"TOS_VIOLATION"}`))
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())

	client := &LocalClient{HTTPClient: srv.Client()}
	_, err := client.Fetch(context.Background(), []int{port})
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden, got %v", err)
	}
	var fErr *ForbiddenError
	if !errors.As(err, &fErr) || fErr.Reason == "" {
		t.Fatalf("expected *ForbiddenError with reason, got %v", err)
	}
}
