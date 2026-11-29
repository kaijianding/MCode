package quota

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMissingQuotaDoesNotMeanExhausted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1internal:fetchAvailableModels":
			_, _ = w.Write([]byte(`{"models":{"gemini-missing":{},"gemini-empty":{"quotaInfo":{}}}}`))
		case "/v1internal:retrieveUserQuotaSummary":
			_, _ = w.Write([]byte(`{"groups":[{"displayName":"Gemini Models","buckets":[{"window":"5h"}]}]}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	client := Client{HTTPClient: srv.Client(), Hosts: []string{srv.URL}}
	res, err := client.Fetch(context.Background(), "mock", "")
	if err != nil || len(res.Groups) != 0 {
		t.Fatalf("missing quota was fabricated as exhausted: %+v, %v", res, err)
	}
}

func TestGenericForbiddenDoesNotDisableAccount(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "PERMISSION_DENIED", http.StatusForbidden)
	}))
	defer srv.Close()
	client := Client{HTTPClient: srv.Client(), Hosts: []string{srv.URL}}
	_, err := client.Fetch(context.Background(), "mock", "")
	if err == nil || errors.Is(err, ErrForbidden) {
		t.Fatalf("generic project permission error treated as account ban: %v", err)
	}
}
