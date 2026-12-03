package magpie

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mcode/internal/locale"
)

func TestProvErrorsEnglish(t *testing.T) {
	t.Cleanup(func() {
		locale.SetLocaleFunc(func() string { return "" })
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/plugins":
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		case "/v1/magpie/quotas":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("denied"))
		case "/v1/magpie/trace":
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("bad gateway"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx := context.Background()

	cases := []struct {
		name   string
		call   func() error
		wantEn string
		wantZh string
	}{
		{
			name:   "missing_endpoint",
			call:   func() error { _, err := FetchModels(ctx, "", ""); return err },
			wantEn: "magpie: endpoint URL is not configured",
			wantZh: "magpie: 未配置端点地址",
		},
		{
			name:   "personas_empty",
			call:   func() error { _, err := ParsePersonasJSON(""); return err },
			wantEn: "Persona list is empty",
			wantZh: "人设列表为空",
		},
		{
			name:   "personas_invalid_array",
			call:   func() error { _, err := ParsePersonasJSON("[bad"); return err },
			wantEn: "Persona list is not a valid JSON array",
			wantZh: "人设列表不是合法的 JSON 数组",
		},
		{
			name:   "web_missing_key",
			call:   func() error { _, err := fetchWebPersonas(ctx, srv.URL, func() string { return "" }); return err },
			wantEn: "Magpie web admin key is not configured",
			wantZh: "未配置 magpie web 管理密钥",
		},
		{
			name:   "web_auth_failed",
			call:   func() error { _, err := fetchWebPersonas(ctx, srv.URL, func() string { return "wrong" }); return err },
			wantEn: "Authentication failed (invalid key or URL is not a magpie web admin port)",
			wantZh: "鉴权失败（key 不对或地址不是 magpie web 管理端口）",
		},
		{
			name:   "quotas_forbidden",
			call:   func() error { _, err := ReadQuotas(ctx, srv.URL, "k"); return err },
			wantEn: "magpie: key lacks permission to read quotas (Quotas): 403 denied",
			wantZh: "magpie: 该 key 没有读取额度的权限（Quotas）: 403 denied",
		},
		{
			name:   "trace_bad_gateway",
			call:   func() error { _, err := ReadTrace(ctx, srv.URL, "k", 0, false); return err },
			wantEn: "magpie: trace returned 502: bad gateway",
			wantZh: "magpie: trace 返回 502: bad gateway",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			locale.SetLocaleFunc(func() string { return "en" })
			errEn := tc.call()
			if errEn == nil || !strings.Contains(errEn.Error(), tc.wantEn) {
				t.Fatalf("en error = %v, want substring %q", errEn, tc.wantEn)
			}

			locale.SetLocaleFunc(func() string { return "zh-Hans" })
			errZh := tc.call()
			if errZh == nil || !strings.Contains(errZh.Error(), tc.wantZh) {
				t.Fatalf("zh-Hans error = %v, want substring %q", errZh, tc.wantZh)
			}
		})
	}
}
