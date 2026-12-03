package credits

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"mcode/internal/locale"
	"mcode/internal/native/keyring"
)

const (
	// vibeBudgetURL 是 Mistral Vibe 读取月度预算的公共账单端点。
	vibeBudgetURL      = "https://api.mistral.ai/v1/billing/budget"
	vibeKeyringService = "ai.mistral.vibe"
	vibeKeyringAccount = "MISTRAL_API_KEY"
)

var (
	vibeKeyringCacheMu sync.Mutex
	vibeKeyringCached  string
	// vibeKeyringGet 可在测试中替换，避免触碰真实系统钥匙串。
	vibeKeyringGet = defaultVibeKeyringGet
)

func defaultVibeKeyringGet() (string, error) {
	if runtime.GOOS != "darwin" {
		return "", keyring.ErrUnsupported
	}
	return keyring.NewDefaultBackend().Get(vibeKeyringService, vibeKeyringAccount)
}

func clearVibeKeyringCache() {
	vibeKeyringCacheMu.Lock()
	vibeKeyringCached = ""
	vibeKeyringCacheMu.Unlock()
}

// vibeKeyringKey 从进程内缓存或系统钥匙串读取 MISTRAL_API_KEY，
// 避免菜单栏定时刷新反复调 security 触发授权弹窗。
func vibeKeyringKey() string {
	vibeKeyringCacheMu.Lock()
	defer vibeKeyringCacheMu.Unlock()
	if vibeKeyringCached != "" {
		return vibeKeyringCached
	}
	raw, err := vibeKeyringGet()
	if err != nil {
		return ""
	}
	key := strings.TrimSpace(raw)
	if key != "" {
		vibeKeyringCached = key
	}
	return key
}

// vibeAPIKey 按 Options.APIKey → 环境变量 MISTRAL_API_KEY → ~/.vibe/.env → macOS 钥匙串顺序解析密钥。
func vibeAPIKey(opts Options) (key string, fromKeyring bool, err error) {
	if k := strings.TrimSpace(opts.APIKey); k != "" {
		return k, false, nil
	}
	if k := strings.TrimSpace(opts.envValue("MISTRAL_API_KEY")); k != "" {
		return k, false, nil
	}
	if k := vibeEnvFileKey(opts); k != "" {
		return k, false, nil
	}
	if k := vibeKeyringKey(); k != "" {
		return k, true, nil
	}
	return "", false, fmt.Errorf("%w: %s", ErrMissingKey, locale.T("provCreditsVibeMissingKey"))
}

// vibeEnvFileKey 从 $HomeDir/.vibe/.env 读取 MISTRAL_API_KEY= 行。
func vibeEnvFileKey(opts Options) string {
	home := opts.home()
	if home == "" {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(home, ".vibe", ".env"))
	if err != nil {
		return ""
	}
	found := ""
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if rest, ok := strings.CutPrefix(line, "export"); ok && len(rest) > 0 && (rest[0] == ' ' || rest[0] == '\t') {
			line = strings.TrimSpace(rest)
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) != "MISTRAL_API_KEY" {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		v = strings.TrimSpace(v)
		if v != "" {
			found = v
		}
	}
	return found
}

// vibePlanWindows 读取并解析 Mistral Vibe 的月度预算窗口。
func vibePlanWindows(ctx context.Context, opts Options) ([]Window, error) {
	key, fromKeyring, err := vibeAPIKey(opts)
	if err != nil {
		return nil, err
	}
	url := opts.baseURL(vibeBudgetURL)
	status, body, err := getJSON(ctx, opts.client(), url, key)
	if err != nil {
		return nil, err
	}
	if status == 401 && fromKeyring {
		clearVibeKeyringCache()
	}
	switch {
	case status == 401 || status == 403:
		return nil, errors.New(locale.T("provCreditsVibeKeyRejected", "status", status))
	case status < 200 || status >= 300:
		return nil, errors.New(locale.T("provCreditsVibeHTTPStatus", "status", status))
	}
	return parseVibeWindows(body)
}

// parseVibeWindows 解析 GET /v1/billing/budget 响应：
// {"vibe_budget": {"usage_percentage": N, "initial_budget": N, "reset_at": "<ISO8601>"}}。
// usage_percentage 在 Vibe 侧已是 0–100 百分比刻度（超出 100 时按 PAYG 计费），这里夹到 0–100。
// vibe_budget 缺失或 initial_budget <= 0 时返回空列表。
func parseVibeWindows(raw []byte) ([]Window, error) {
	if len(raw) == 0 {
		return nil, errors.New(locale.T("provCreditsVibeEmptyResponse"))
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("%s: %w", locale.T("provCreditsVibeParseFailed"), err)
	}
	budget := jsonRawObject(root["vibe_budget"])
	if budget == nil {
		return nil, nil
	}
	initial := jsonFloat(budget, "initial_budget")
	if initial == nil || *initial <= 0 {
		return nil, nil
	}
	used := jsonFloat(budget, "usage_percentage")
	if used == nil {
		return nil, errors.New(locale.T("provCreditsVibeMissingUsage"))
	}
	percent := *used
	if percent < 0 {
		percent = 0
	}
	if percent > 100 {
		percent = 100
	}
	return []Window{{
		ID:          "monthly",
		Label:       locale.T("provCreditsVibeMonthly"),
		Period:      windowPeriod(43_200),
		UsedPercent: percent,
		ResetsAt:    parseISOTime(jsonText(budget, "reset_at")),
	}}, nil
}
