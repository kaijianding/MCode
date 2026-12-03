package mcode

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"unicode"

	"mcode/internal/agent/llm"
	"mcode/internal/harness"
)

func TestSystemPolicy(t *testing.T) {
	for _, custom := range []bool{false, true} {
		client := &fakeClient{responses: []*llm.Response{answer(), answer(), answer()}}
		opts := Options{}
		base := "You are a coding agent."
		if custom {
			base = "custom system prompt"
			opts.SystemPrompt = func(harness.Turn, []string) string { return base }
		}
		h := harnessFor(client, opts)
		var carrier harness.SystemPolicyCarrier = h
		if !carrier.CarriesSystemPolicy("thread") {
			t.Fatal("mcode 应承载系统规则")
		}
		sessionID := ""
		for i, policy := range []string{"first policy", "updated policy", ""} {
			turn := harness.Turn{Prompt: "hello", SystemPolicy: policy, SessionID: sessionID}
			if err := h.Run(context.Background(), turn, func(e harness.Event) {
				if e.Type == harness.EventSession {
					sessionID = e.SessionID
				}
			}); err != nil {
				t.Fatal(err)
			}
			want := base
			if policy != "" {
				want += "\n\n" + policy
			}
			if got := client.requests[i].System; got != want {
				t.Fatalf("custom=%v policy=%q system=%q，预期 %q", custom, policy, got, want)
			}
		}
	}
}

func TestModelFacingTextIsEnglish(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "pic.png")
	if err := os.WriteFile(imgPath, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	client := &fakeClient{responses: []*llm.Response{answer()}}
	h := harnessFor(client, Options{AcceptsImages: func(string) bool { return false }})
	if err := h.Run(context.Background(), harness.Turn{
		Model:  "provider/model",
		Prompt: "check",
		Images: []string{imgPath},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if len(client.requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(client.requests))
	}
	req := client.requests[0]
	for _, r := range req.System {
		if unicode.Is(unicode.Han, r) {
			t.Fatalf("system prompt contains Han character %q: %q", r, req.System)
		}
	}
	for _, msg := range req.Messages {
		for _, part := range msg.Content {
			for _, r := range part.Text {
				if unicode.Is(unicode.Han, r) {
					t.Fatalf("message text contains Han character %q: %q", r, part.Text)
				}
			}
		}
	}
}
