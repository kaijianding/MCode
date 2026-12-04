package remote

import (
	"encoding/json"
	"strings"
	"testing"

	"mcode/internal/remote/wire"
)

func TestQuestionAnswerTextMasksSecret(t *testing.T) {
	const rawSecret = "sk-test-secret-value-12345"
	req := wire.RemoteRequest{
		RequestID: "req-secret-1",
		Questions: []wire.RemoteQuestion{
			{ID: "q-secret", Header: "API Key", Prompt: "Enter API key", IsSecret: true},
			{ID: "q-normal", Header: "Env", Prompt: "Target environment", IsSecret: false},
		},
	}
	answers := map[string][]string{
		"q-secret": {rawSecret, "   "},
		"q-normal": {"production"},
	}

	got := questionAnswerText(req, answers, false)
	if strings.Contains(got, rawSecret) {
		t.Fatalf("raw secret must not appear in output: %s", got)
	}

	var record questionAnswerRecord
	if err := json.Unmarshal([]byte(got), &record); err != nil {
		t.Fatalf("questionAnswerText is not valid JSON: %v", err)
	}
	if len(record.Items) != 2 {
		t.Fatalf("expected 2 items, got %+v", record.Items)
	}
	if len(record.Items[0].Answers) != 1 || record.Items[0].Answers[0] != "******" {
		t.Errorf("expected masked secret answer [******], got %+v", record.Items[0].Answers)
	}
	if len(record.Items[1].Answers) != 1 || record.Items[1].Answers[0] != "production" {
		t.Errorf("expected normal answer [production], got %+v", record.Items[1].Answers)
	}
}
