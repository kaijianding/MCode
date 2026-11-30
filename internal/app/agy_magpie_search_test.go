package app

import (
	"reflect"
	"strings"
	"testing"

	"mcode/internal/config"
	"mcode/internal/harness"
)

func TestAgyExternalMCPAddsMagpieSearch(t *testing.T) {
	setMcodeAgentRuntime("", nil)
	t.Cleanup(func() { setMcodeAgentRuntime("", nil) })

	secret := strings.Repeat("x", 16)
	secrets := mcodeTestSecrets(map[string]string{config.CustomEndpointSecretAccount("edge"): secret})
	cfg := mcodeTestConfig(
		config.CustomEndpointConfig{ID: "edge", Name: "Magpie", Enabled: true, Magpie: true, BaseURL: "https://search-injection.invalid/v1"},
		config.CustomEndpointConfig{ID: "other", Enabled: true, BaseURL: "https://other.invalid/v1"},
	)

	t.Run("adds magpie_search endpoint", func(t *testing.T) {
		base := []harness.MCPEndpoint{{Name: "existing", URL: "https://existing.invalid/mcp"}}
		fn := agyExternalMCP(func(workDir, threadID string) []harness.MCPEndpoint {
			return base
		}, cfg, secrets)
		got := fn("/tmp/work", "thread-1")
		if len(got) != 2 {
			t.Fatalf("got %d endpoints, want 2: %+v", len(got), got)
		}
		if got[0] != base[0] {
			t.Fatalf("got[0] = %+v, want %+v", got[0], base[0])
		}
		if got[1].Name != "magpie_search" || !strings.HasSuffix(got[1].URL, "/mcp/magpie/web-search") || got[1].Token != secret {
			t.Fatalf("unexpected magpie_search endpoint: %+v", got[1])
		}
	})

	t.Run("skips duplicate name", func(t *testing.T) {
		existing := []harness.MCPEndpoint{{Name: "magpie_search", URL: "https://existing.invalid/mcp"}}
		fn := agyExternalMCP(func(string, string) []harness.MCPEndpoint {
			return existing
		}, cfg, secrets)
		got := fn("/tmp/work", "thread-1")
		if !reflect.DeepEqual(got, existing) {
			t.Fatalf("got %+v, want %+v", got, existing)
		}
	})

	t.Run("skips duplicate url", func(t *testing.T) {
		existing := []harness.MCPEndpoint{{Name: "custom", URL: "https://search-injection.invalid/mcp/magpie/web-search/?foo=1"}}
		fn := agyExternalMCP(func(string, string) []harness.MCPEndpoint {
			return existing
		}, cfg, secrets)
		got := fn("/tmp/work", "thread-1")
		if !reflect.DeepEqual(got, existing) {
			t.Fatalf("got %+v, want %+v", got, existing)
		}
	})

	t.Run("returns external unchanged without magpie key", func(t *testing.T) {
		existing := []harness.MCPEndpoint{{Name: "existing", URL: "https://existing.invalid/mcp"}}
		fn := agyExternalMCP(func(string, string) []harness.MCPEndpoint {
			return existing
		}, cfg, config.NewMemorySecretStore())
		got := fn("/tmp/work", "thread-1")
		if !reflect.DeepEqual(got, existing) {
			t.Fatalf("got %+v, want %+v", got, existing)
		}

		nilFn := agyExternalMCP(nil, cfg, config.NewMemorySecretStore())
		if got := nilFn("/tmp/work", "thread-1"); got != nil {
			t.Fatalf("got %+v, want nil", got)
		}
	})
}
