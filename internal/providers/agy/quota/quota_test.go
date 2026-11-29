package quota

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
)

func serverPort(t *testing.T, srv *httptest.Server) int {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func TestQuota_TopLevelGroupsAndFusion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case localSummaryPath:
			res := map[string]any{
				"groups": []map[string]any{
					{
						"displayName": "Gemini Models",
						"buckets": []map[string]any{
							{
								"window":            "5h",
								"remainingFraction": 0.6, // used = 40%
								"resetTime":         "2026-10-17T15:00:00Z",
							},
							{
								"window":            "7d",
								"remainingFraction": 0.75, // used = 25%
								"resetTime":         "2026-10-24T00:00:00Z",
							},
						},
					},
				},
			}
			_ = json.NewEncoder(w).Encode(res)
		case localUserStatusPath:
			res := map[string]any{
				"userStatus": map[string]any{
					"cascadeModelConfigData": map[string]any{
						"clientModelConfigs": []map[string]any{
							{
								"modelId": "gemini-1.5-flash",
								"quotaInfo": map[string]any{
									"remainingFraction": 0.8, // used = 20%
									"resetTime":         "2026-10-17T15:00:00Z",
								},
							},
							{
								"modelId": "gemini-1.5-pro",
								"quotaInfo": map[string]any{
									"remainingFraction": 0.3, // used = 70%
									"resetTime":         "2026-10-17T15:00:00Z",
								},
							},
							{
								"modelId": "claude-3-5-sonnet",
								"quotaInfo": map[string]any{
									"remainingFraction": 0.5, // used = 50%
									"resetTime":         "2026-10-17T16:00:00Z",
								},
							},
						},
					},
					"planStatus": map[string]any{
						"planInfo": map[string]any{
							"planName": "Standard Paid",
						},
					},
				},
			}
			_ = json.NewEncoder(w).Encode(res)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := &LocalClient{HTTPClient: srv.Client()}
	res, err := client.Fetch(context.Background(), []int{serverPort(t, srv)})
	if err != nil {
		t.Fatalf("unexpected fetch error: %v", err)
	}

	if res.Tier != "Standard Paid" {
		t.Errorf("expected tier 'Standard Paid', got %s", res.Tier)
	}

	gemini5h, ok := res.Groups[GroupGemini]
	if !ok {
		t.Fatalf("missing group %s in result", GroupGemini)
	}
	if math.Abs(gemini5h.UsedPercent-40.0) > 1e-9 {
		t.Errorf("expected gemini 5h used 40%%, got %f", gemini5h.UsedPercent)
	}

	gemini7d, ok := res.Groups[GroupGemini+" 7d"]
	if !ok {
		t.Fatalf("missing group %s 7d in result", GroupGemini)
	}
	if math.Abs(gemini7d.UsedPercent-25.0) > 1e-9 {
		t.Errorf("expected gemini 7d used 25%%, got %f", gemini7d.UsedPercent)
	}

	flash := res.Groups["gemini-1.5-flash"]
	if math.Abs(flash.UsedPercent-40.0) > 1e-9 {
		t.Errorf("expected gemini-1.5-flash used 40%%, got %f", flash.UsedPercent)
	}

	pro := res.Groups["gemini-1.5-pro"]
	if math.Abs(pro.UsedPercent-70.0) > 1e-9 {
		t.Errorf("expected gemini-1.5-pro used 70%%, got %f", pro.UsedPercent)
	}

	claudeGroup, ok := res.Groups[GroupClaudeGPT]
	if !ok {
		t.Fatalf("missing group %s in result", GroupClaudeGPT)
	}
	if math.Abs(claudeGroup.UsedPercent-50.0) > 1e-9 {
		t.Errorf("expected %s used 50%%, got %f", GroupClaudeGPT, claudeGroup.UsedPercent)
	}
}

func TestQuota_ForbiddenMappings(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"message":"USER_INELIGIBLE"}}`))
	}))
	defer srv.Close()

	client := &LocalClient{HTTPClient: srv.Client()}
	_, err := client.Fetch(context.Background(), []int{serverPort(t, srv)})
	if !errors.Is(err, ErrForbidden) {
		t.Errorf("expected ErrForbidden, got %v", err)
	}
	var fErr *ForbiddenError
	if !errors.As(err, &fErr) {
		t.Fatalf("expected ForbiddenError type, got %T", err)
	}
	if fErr.Reason != "用户不符合使用条件 (USER_INELIGIBLE)" {
		t.Errorf("unexpected forbidden reason: %s", fErr.Reason)
	}
}
