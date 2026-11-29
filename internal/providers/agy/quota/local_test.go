package quota

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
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
