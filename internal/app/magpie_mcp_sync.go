package app

import (
	"fmt"
	"net/url"
	"strings"

	"mcode/internal/agentconf"
	"mcode/internal/apisource"
	"mcode/internal/config"
	"mcode/internal/magpieinject"
)

const (
	magpieMCPServerName       = "magpie"
	magpieSearchMCPServerName = "magpie_search"
	magpieMCPHubPath          = "/mcp/magpie/hub"
	magpieMCPSearchPath       = "/mcp/magpie/web-search"
)

// syncMagpieMCP 将首个可用 Magpie 端点的 hub 与 web-search 服务同步到全局 MCP 配置。
// shortcut: 用户手动删除这两条后，下次同步会重新写入；要永久不用请在扩展页关闭开关
func syncMagpieMCP(dataDir string, cfg config.Config, secrets config.SecretStore) error {
	if strings.TrimSpace(dataDir) == "" {
		return nil
	}

	opts := agentconf.Options{DataDir: dataDir}
	credOpts := opts
	credOpts.WithCredentials = true
	servers, err := agentconf.ScanMCP(credOpts)
	if err != nil {
		return err
	}

	existingByName := make(map[string]agentconf.MCPServer, 2)
	for _, srv := range servers {
		if srv.Agent == "custom" && strings.EqualFold(srv.Scope, "global") &&
			(srv.Name == magpieMCPServerName || srv.Name == magpieSearchMCPServerName) {
			existingByName[srv.Name] = srv
		}
	}

	var (
		target magpieinject.Target
		found  bool
	)
	for _, candidate := range apisource.MagpieTargets(cfg, secrets) {
		if candidate.APIKey != "" {
			target = candidate
			found = true
			break
		}
	}

	if !found {
		for _, entry := range []struct {
			name   string
			suffix string
		}{
			{name: magpieMCPServerName, suffix: magpieMCPHubPath},
			{name: magpieSearchMCPServerName, suffix: magpieMCPSearchPath},
		} {
			existing, exists := existingByName[entry.name]
			if !exists || !isAutoSyncedMagpieMCPServer(existing, entry.suffix) {
				continue
			}
			if err := agentconf.DeleteMCPServerInScope(opts, "global", entry.name); err != nil {
				return err
			}
		}
		return nil
	}

	base, err := customEndpointBaseURL(target.BaseURL)
	if err != nil {
		return err
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("invalid magpie base url %q", target.BaseURL)
	}
	origin := u.Scheme + "://" + u.Host
	wantAuth := "Bearer " + target.APIKey

	for _, entry := range []struct {
		name string
		url  string
	}{
		{name: magpieMCPServerName, url: origin + magpieMCPHubPath},
		{name: magpieSearchMCPServerName, url: origin + magpieMCPSearchPath},
	} {
		existing, exists := existingByName[entry.name]
		if exists && strings.EqualFold(existing.Transport, "http") &&
			existing.URL == entry.url &&
			existing.Headers["Authorization"] == wantAuth {
			continue
		}
		srv := agentconf.MCPServer{
			Agent:     "custom",
			Scope:     "global",
			Name:      entry.name,
			Transport: "http",
			URL:       entry.url,
			Headers:   map[string]string{"Authorization": wantAuth},
			Disabled:  exists && existing.Disabled,
		}
		if err := agentconf.SaveMCPServer(opts, srv); err != nil {
			return err
		}
	}
	return nil
}

func isAutoSyncedMagpieMCPServer(srv agentconf.MCPServer, suffix string) bool {
	if !strings.EqualFold(srv.Transport, "http") {
		return false
	}
	trimmed := strings.TrimRight(strings.TrimSpace(srv.URL), "/")
	return strings.HasSuffix(trimmed, suffix)
}
