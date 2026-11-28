package acp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestConfigOptionModels(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		options []map[string]any
		want    []ProbedModel
	}{
		{
			name: "flat_options",
			options: []map[string]any{
				{"id": "thought_level", "category": "model_config", "currentValue": "low"},
				{
					"id":           "model",
					"category":     "model",
					"type":         "select",
					"currentValue": "devstral-2",
					"options": []any{
						map[string]any{"value": "devstral-2", "name": "Devstral 2", "description": "Default coding model"},
						map[string]any{"value": "mistral-large", "name": "Mistral Large", "description": "General purpose"},
					},
				},
			},
			want: []ProbedModel{
				{ID: "devstral-2", Name: "Devstral 2", Description: "Default coding model", Current: true},
				{ID: "mistral-large", Name: "Mistral Large", Description: "General purpose", Current: false},
			},
		},
		{
			name: "grouped_options",
			options: []map[string]any{
				{
					"id":           "selected_model",
					"category":     "model",
					"type":         "select",
					"currentValue": "codestral",
					"options": []any{
						map[string]any{
							"group": "fast",
							"name":  "Fast",
							"options": []any{
								map[string]any{"value": "devstral-small", "name": "Devstral Small", "description": "Fast"},
							},
						},
						map[string]any{
							"group": "pro",
							"name":  "Pro",
							"options": []any{
								map[string]any{"value": "codestral", "name": "Codestral", "description": "Code specialist"},
							},
						},
					},
				},
			},
			want: []ProbedModel{
				{ID: "devstral-small", Name: "Devstral Small", Description: "Fast", Current: false},
				{ID: "codestral", Name: "Codestral", Description: "Code specialist", Current: true},
			},
		},
		{
			name: "no_model_option",
			options: []map[string]any{
				{"id": "thought_level", "category": "model_config", "currentValue": "medium"},
			},
			want: nil,
		},
		{
			name: "skips_empty_values",
			options: []map[string]any{
				{
					"id":           "model",
					"currentValue": "",
					"options": []any{
						map[string]any{"value": "", "name": "Empty"},
						map[string]any{"value": "   ", "name": "Whitespace"},
						map[string]any{"value": "vibe-default", "name": "Vibe Default"},
						map[string]any{
							"group": "extra",
							"options": []any{
								map[string]any{"value": "", "name": "Nested Empty"},
								map[string]any{"value": "vibe-pro", "name": "Vibe Pro"},
							},
						},
					},
				},
			},
			want: []ProbedModel{
				{ID: "vibe-default", Name: "Vibe Default", Current: false},
				{ID: "vibe-pro", Name: "Vibe Pro", Current: false},
			},
		},
		{
			name: "current_marker",
			options: []map[string]any{
				{
					"id":           "model",
					"currentValue": "beta",
					"options": []any{
						map[string]any{"value": "alpha", "name": "Alpha"},
						map[string]any{"value": "beta", "name": "Beta"},
						map[string]any{"value": "gamma", "name": "Gamma"},
					},
				},
			},
			want: []ProbedModel{
				{ID: "alpha", Name: "Alpha", Current: false},
				{ID: "beta", Name: "Beta", Current: true},
				{ID: "gamma", Name: "Gamma", Current: false},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := configOptionModels(tc.options)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("configOptionModels() = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestProbeModelsConfigOptionEfforts(t *testing.T) {
	trace := filepath.Join(t.TempDir(), "trace.jsonl")
	h := New(Options{
		Agent:                AgentVibe,
		Binary:               os.Args[0],
		DisableLaunchSpacing: true,
		Env:                  []string{fakeACPEnv + "=feature_probe_config_efforts", "MCODE_TEST_ACP_TRACE=" + trace},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	got, err := h.ProbeModels(ctx)
	if err != nil {
		t.Fatalf("ProbeModels failed: %v", err)
	}
	want := []ProbedModel{
		{
			ID:            "model-a",
			Name:          "Model A",
			Efforts:       []string{"off", "low", "high", "max"},
			DefaultEffort: "max",
			Current:       true,
		},
		{
			ID:            "model-b",
			Name:          "Model B",
			Efforts:       []string{"low", "medium", "high"},
			DefaultEffort: "medium",
			Current:       false,
		},
		{
			ID:      "model-c",
			Name:    "Model C",
			Current: false,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ProbeModels() = %#v, want %#v", got, want)
	}

	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	var messages []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var msg map[string]any
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Fatal(err)
		}
		messages = append(messages, msg)
	}
	configs := featureParams(messages, "session/set_config_option")
	if len(configs) != 4 {
		t.Fatalf("session/set_config_option count = %d, want 4: %v", len(configs), configs)
	}
	if configs[2]["configId"] != "model" || configs[2]["value"] != "model-a" {
		t.Fatalf("restore model call = %v, want model=model-a", configs[2])
	}
	if configs[3]["configId"] != "thinking" || configs[3]["value"] != "max" {
		t.Fatalf("restore thinking call = %v, want thinking=max", configs[3])
	}
}
