package quota

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMissingQuotaDoesNotMeanExhausted(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case localSummaryPath:
			_, _ = w.Write([]byte(`{"groups":[{"displayName":"Gemini Models","buckets":[{"window":"5h"}]}]}`))
		case localUserStatusPath:
			_, _ = w.Write([]byte(`{"userStatus":{"cascadeModelConfigData":{"clientModelConfigs":[{"modelId":"gemini-missing"},{"modelId":"gemini-empty","quotaInfo":{}}]}}}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	client := &LocalClient{HTTPClient: srv.Client()}
	res, err := client.Fetch(context.Background(), []int{serverPort(t, srv)})
	if err != nil || len(res.Groups) != 0 {
		t.Fatalf("missing quota was fabricated as exhausted: %+v, %v", res, err)
	}
}

func TestGenericForbiddenDoesNotDisableAccount(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "PERMISSION_DENIED", http.StatusForbidden)
	}))
	defer srv.Close()

	client := &LocalClient{HTTPClient: srv.Client()}
	_, err := client.Fetch(context.Background(), []int{serverPort(t, srv)})
	if err == nil || errors.Is(err, ErrForbidden) {
		t.Fatalf("generic project permission error treated as account ban: %v", err)
	}
}
