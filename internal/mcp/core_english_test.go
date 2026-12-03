package mcp

import (
	"strings"
	"testing"

	"mcode/internal/locale"
)

func TestCoreErrorsEnglishMCP(t *testing.T) {
	t.Cleanup(func() { locale.SetLocaleFunc(func() string { return "" }) })

	mgr := &OAuthManager{}

	locale.SetLocaleFunc(func() string { return "en" })
	if err := mgr.openBrowser("ftp://example.com"); err == nil || err.Error() != `Authorization URL scheme is not allowed; only http/https with a host is supported: "ftp"` {
		t.Errorf("en openBrowser err = %v", err)
	}
	if html := successHTML(); !strings.Contains(html, "Authorization Succeeded") || !strings.Contains(html, `lang="en"`) {
		t.Errorf("en successHTML mismatch: %s", html)
	}
	if html := failureHTML("State mismatch"); !strings.Contains(html, "Authorization Failed - MCode") || !strings.Contains(html, "Authorization Incomplete") {
		t.Errorf("en failureHTML mismatch: %s", html)
	}

	locale.SetLocaleFunc(func() string { return "zh-Hans" })
	if err := mgr.openBrowser("ftp://example.com"); err == nil || err.Error() != `授权链接协议不被允许，仅支持 http/https 且需包含主机: "ftp"` {
		t.Errorf("zh-Hans openBrowser err = %v", err)
	}
	if html := successHTML(); !strings.Contains(html, "授权成功") || !strings.Contains(html, `lang="zh-CN"`) {
		t.Errorf("zh-Hans successHTML mismatch: %s", html)
	}
	if html := failureHTML("State 不匹配"); !strings.Contains(html, "授权失败 - MCode") || !strings.Contains(html, "授权未完成") {
		t.Errorf("zh-Hans failureHTML mismatch: %s", html)
	}
}
