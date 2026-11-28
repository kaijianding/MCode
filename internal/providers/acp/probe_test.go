package acp

import (
	"reflect"
	"testing"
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
