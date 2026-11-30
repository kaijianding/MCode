package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mcode/internal/agentconf"
	"mcode/internal/config"
	"mcode/internal/remote"
	mcodeui "mcode/internal/ui"
)

func setupMagpieMCPSyncTest(t *testing.T) (string, config.SecretStore) {
	t.Helper()
	dataDir := t.TempDir()
	mcpSecrets := config.NewMemorySecretStore()
	agentconf.SetSecretStore(mcpSecrets)
	t.Cleanup(func() {
		agentconf.SetSecretStore(config.NewMemorySecretStore())
	})
	return dataDir, mcpSecrets
}

func findCustomGlobalMCP(t *testing.T, dataDir, name string) (agentconf.MCPServer, bool) {
	t.Helper()
	servers, err := agentconf.ScanMCP(agentconf.Options{
		DataDir:         dataDir,
		WithCredentials: true,
	})
	if err != nil {
		t.Fatalf("ScanMCP failed: %v", err)
	}
	for _, srv := range servers {
		if srv.Agent == "custom" && strings.EqualFold(srv.Scope, "global") && srv.Name == name {
			return srv, true
		}
	}
	return agentconf.MCPServer{}, false
}

func TestMagpieMCPSyncWritesHubAndSearch(t *testing.T) {
	dataDir, _ := setupMagpieMCPSyncTest(t)
	secrets := mcodeTestSecrets(map[string]string{
		config.CustomEndpointSecretAccount("edge"): "sk-magpie-123",
	})
	cfg := mcodeTestConfig(config.CustomEndpointConfig{
		ID:      "edge",
		Name:    "Magpie",
		Enabled: true,
		Magpie:  true,
		BaseURL: "http://example.test:3425/v1",
	})

	if err := syncMagpieMCP(dataDir, cfg, secrets); err != nil {
		t.Fatalf("syncMagpieMCP failed: %v", err)
	}

	hub, ok := findCustomGlobalMCP(t, dataDir, "magpie")
	if !ok {
		t.Fatal("expected magpie mcp server to be written")
	}
	if hub.Transport != "http" || hub.URL != "http://example.test:3425/mcp/magpie/hub" {
		t.Fatalf("unexpected magpie server: %+v", hub)
	}
	if hub.Headers["Authorization"] != "Bearer sk-magpie-123" {
		t.Fatalf("unexpected magpie Authorization header: %q", hub.Headers["Authorization"])
	}

	search, ok := findCustomGlobalMCP(t, dataDir, "magpie_search")
	if !ok {
		t.Fatal("expected magpie_search mcp server to be written")
	}
	if search.Transport != "http" || search.URL != "http://example.test:3425/mcp/magpie/web-search" {
		t.Fatalf("unexpected magpie_search server: %+v", search)
	}
	if search.Headers["Authorization"] != "Bearer sk-magpie-123" {
		t.Fatalf("unexpected magpie_search Authorization header: %q", search.Headers["Authorization"])
	}

	raw, err := os.ReadFile(filepath.Join(dataDir, "mcp.json"))
	if err != nil {
		t.Fatalf("read mcp.json failed: %v", err)
	}
	if strings.Contains(string(raw), "sk-magpie-123") {
		t.Fatal("mcp.json must not store plaintext api key")
	}

	// URL 与 key 都没变时不写文件。
	mcpPath := filepath.Join(dataDir, "mcp.json")
	past := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	if err := os.Chtimes(mcpPath, past, past); err != nil {
		t.Fatalf("chtimes failed: %v", err)
	}
	if err := syncMagpieMCP(dataDir, cfg, secrets); err != nil {
		t.Fatalf("second syncMagpieMCP failed: %v", err)
	}
	info, err := os.Stat(mcpPath)
	if err != nil {
		t.Fatalf("stat mcp.json failed: %v", err)
	}
	if !info.ModTime().Equal(past) {
		t.Fatalf("expected mcp.json not to be rewritten when unchanged, mtime=%v want=%v", info.ModTime(), past)
	}
}

func TestMagpieMCPSyncPreservesDisabledOnKeyUpdate(t *testing.T) {
	dataDir, _ := setupMagpieMCPSyncTest(t)
	secrets := mcodeTestSecrets(map[string]string{
		config.CustomEndpointSecretAccount("edge"): "sk-old",
	})
	cfg := mcodeTestConfig(config.CustomEndpointConfig{
		ID:      "edge",
		Name:    "Magpie",
		Enabled: true,
		Magpie:  true,
		BaseURL: "http://example.test:3425/v1",
	})

	if err := syncMagpieMCP(dataDir, cfg, secrets); err != nil {
		t.Fatalf("initial sync failed: %v", err)
	}
	if err := agentconf.SetMCPServerEnabled(agentconf.Options{DataDir: dataDir}, "magpie", false); err != nil {
		t.Fatalf("SetMCPServerEnabled failed: %v", err)
	}

	if err := secrets.Set(config.CustomEndpointSecretAccount("edge"), "sk-new"); err != nil {
		t.Fatalf("secrets.Set failed: %v", err)
	}
	if err := syncMagpieMCP(dataDir, cfg, secrets); err != nil {
		t.Fatalf("sync after key rotation failed: %v", err)
	}

	hub, ok := findCustomGlobalMCP(t, dataDir, "magpie")
	if !ok {
		t.Fatal("expected magpie server to exist")
	}
	if !hub.Disabled {
		t.Fatal("expected magpie server to remain disabled")
	}
	if hub.Headers["Authorization"] != "Bearer sk-new" {
		t.Fatalf("expected updated Authorization header, got %q", hub.Headers["Authorization"])
	}
}

func TestMagpieMCPSyncRemovesSyncedEntriesAndKeepsCustomSameName(t *testing.T) {
	dataDir, mcpSecrets := setupMagpieMCPSyncTest(t)
	secrets := mcodeTestSecrets(map[string]string{
		config.CustomEndpointSecretAccount("edge"): "sk-remove-me",
	})
	cfg := mcodeTestConfig(config.CustomEndpointConfig{
		ID:      "edge",
		Name:    "Magpie",
		Enabled: true,
		Magpie:  true,
		BaseURL: "http://example.test:3425/v1",
	})

	if err := syncMagpieMCP(dataDir, cfg, secrets); err != nil {
		t.Fatalf("initial sync failed: %v", err)
	}

	// key 清空后两条自动写入的条目应被删除，对应凭据也应一并清理。
	if err := syncMagpieMCP(dataDir, cfg, config.NewMemorySecretStore()); err != nil {
		t.Fatalf("sync without key failed: %v", err)
	}
	if _, ok := findCustomGlobalMCP(t, dataDir, "magpie"); ok {
		t.Fatal("expected magpie to be removed when key is empty")
	}
	if _, ok := findCustomGlobalMCP(t, dataDir, "magpie_search"); ok {
		t.Fatal("expected magpie_search to be removed when key is empty")
	}
	if val, err := mcpSecrets.Get("mcp.magpie.header.Authorization"); err == nil && val != "" {
		t.Fatalf("expected magpie secret to be deleted, got %q", val)
	}
	if val, err := mcpSecrets.Get("mcp.magpie_search.header.Authorization"); err == nil && val != "" {
		t.Fatalf("expected magpie_search secret to be deleted, got %q", val)
	}

	// 同名但 URL 不同的用户自建服务不应被删除。
	customHub := agentconf.MCPServer{
		Agent:     "custom",
		Scope:     "global",
		Name:      "magpie",
		Transport: "http",
		URL:       "http://user-custom.invalid/mcp",
		Headers:   map[string]string{"Authorization": "Bearer user-token"},
	}
	customSearch := agentconf.MCPServer{
		Agent:     "custom",
		Scope:     "global",
		Name:      "magpie_search",
		Transport: "http",
		URL:       "http://user-custom.invalid/search",
		Headers:   map[string]string{"Authorization": "Bearer user-search-token"},
	}
	for _, srv := range []agentconf.MCPServer{customHub, customSearch} {
		if err := agentconf.SaveMCPServer(agentconf.Options{DataDir: dataDir}, srv); err != nil {
			t.Fatalf("SaveMCPServer %s failed: %v", srv.Name, err)
		}
	}

	// 端点全部删除后同步，用户自建服务保留。
	if err := syncMagpieMCP(dataDir, mcodeTestConfig(), secrets); err != nil {
		t.Fatalf("sync without endpoints failed: %v", err)
	}
	if got, ok := findCustomGlobalMCP(t, dataDir, "magpie"); !ok || got.URL != customHub.URL {
		t.Fatalf("expected user-created magpie to remain, got ok=%v srv=%+v", ok, got)
	}
	if got, ok := findCustomGlobalMCP(t, dataDir, "magpie_search"); !ok || got.URL != customSearch.URL {
		t.Fatalf("expected user-created magpie_search to remain, got ok=%v srv=%+v", ok, got)
	}
}

func TestMagpieMCPSyncOnCustomEndpointSaveAndDelete(t *testing.T) {
	dataDir, _ := setupMagpieMCPSyncTest(t)
	secrets := config.NewMemorySecretStore()

	hub := remote.NewStreamHub(remote.StreamHubOptions{})
	defer hub.Close()
	backend := remote.NewMemoryBackend(hub)
	defer backend.Close()

	client := NewClient(backend)
	client.SetProviderStore(dataDir, secrets)

	saved, err := client.SaveCustomEndpoint(context.Background(), mcodeui.CustomEndpoint{
		ID:      "gw",
		Name:    "Magpie",
		BaseURL: "http://example.test:3425/v1",
		Enabled: true,
		Magpie:  true,
	}, "sk-endpoint", "")
	if err != nil {
		t.Fatalf("SaveCustomEndpoint failed: %v", err)
	}

	if got, ok := findCustomGlobalMCP(t, dataDir, "magpie"); !ok || got.URL != "http://example.test:3425/mcp/magpie/hub" {
		t.Fatalf("expected magpie synced after save, got ok=%v srv=%+v", ok, got)
	}
	if got, ok := findCustomGlobalMCP(t, dataDir, "magpie_search"); !ok || got.URL != "http://example.test:3425/mcp/magpie/web-search" {
		t.Fatalf("expected magpie_search synced after save, got ok=%v srv=%+v", ok, got)
	}

	if err := client.DeleteCustomEndpoint(context.Background(), saved.ID); err != nil {
		t.Fatalf("DeleteCustomEndpoint failed: %v", err)
	}

	if _, ok := findCustomGlobalMCP(t, dataDir, "magpie"); ok {
		t.Fatal("expected magpie removed after DeleteCustomEndpoint")
	}
	if _, ok := findCustomGlobalMCP(t, dataDir, "magpie_search"); ok {
		t.Fatal("expected magpie_search removed after DeleteCustomEndpoint")
	}
}
