package swarm

import "testing"

func TestEffectiveBeeRuntimeSkipsUnavailableProvider(t *testing.T) {
	t.Parallel()

	mgr := NewManager(Options{
		DefaultBeeSource: func(ThreadContext) (string, string, error) {
			return "anthropic", "claude-sonnet-4-6", nil
		},
	})

	t.Run("unavailable provider falls back to DefaultBeeSource", func(t *testing.T) {
		t.Parallel()
		tc := ThreadContext{
			ProviderEnabled: func(p string) bool { return p != "pi" },
		}
		provider, model, effort, err := mgr.effectiveBeeRuntime("pi", "pi-model", "high", "medium", Settings{}, tc)
		if err != nil {
			t.Fatalf("effectiveBeeRuntime error = %v", err)
		}
		if provider != "anthropic" || model != "claude-sonnet-4-6" || effort != "medium" {
			t.Fatalf("got (%q, %q, %q), want (%q, %q, %q)", provider, model, effort, "anthropic", "claude-sonnet-4-6", "medium")
		}
	})

	t.Run("available provider keeps original runtime", func(t *testing.T) {
		t.Parallel()
		tc := ThreadContext{
			ProviderEnabled: func(string) bool { return true },
		}
		provider, model, effort, err := mgr.effectiveBeeRuntime("pi", "pi-model", "high", "medium", Settings{}, tc)
		if err != nil {
			t.Fatalf("effectiveBeeRuntime error = %v", err)
		}
		if provider != "pi" || model != "pi-model" || effort != "high" {
			t.Fatalf("got (%q, %q, %q), want (%q, %q, %q)", provider, model, effort, "pi", "pi-model", "high")
		}
	})

	t.Run("nil ProviderEnabled keeps original runtime", func(t *testing.T) {
		t.Parallel()
		provider, model, effort, err := mgr.effectiveBeeRuntime("pi", "pi-model", "high", "medium", Settings{}, ThreadContext{})
		if err != nil {
			t.Fatalf("effectiveBeeRuntime error = %v", err)
		}
		if provider != "pi" || model != "pi-model" || effort != "high" {
			t.Fatalf("got (%q, %q, %q), want (%q, %q, %q)", provider, model, effort, "pi", "pi-model", "high")
		}
	})
}
