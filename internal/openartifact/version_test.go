package openartifact

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestEffectiveCLIVersion(t *testing.T) {
	b, ok := parseVersion(CLIVersion)
	if !ok {
		t.Fatalf("内置版本不是合法 x.y.z: %q", CLIVersion)
	}
	patchUp := fmt.Sprintf("%d.%d.%d", b[0], b[1], b[2]+1)
	majorUp := fmt.Sprintf("%d.0.0", b[0]+1)
	cases := []struct {
		name, configured, want string
	}{
		{"空", "", CLIVersion},
		{"空白", "  ", CLIVersion},
		{"非法文本", "latest", CLIVersion},
		{"缺少段", "1.2", CLIVersion},
		{"带前缀", "v" + majorUp, CLIVersion},
		{"预发布后缀", majorUp + "-beta.1", CLIVersion},
		{"低于内置", "0.0.1", CLIVersion},
		{"等于内置", CLIVersion, CLIVersion},
		{"补丁号更高", patchUp, patchUp},
		{"主版本更高", majorUp, majorUp},
		{"前后空白被去掉", " " + patchUp + "\n", patchUp},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := EffectiveCLIVersion(tc.configured); got != tc.want {
				t.Fatalf("EffectiveCLIVersion(%q) = %q, 期望 %q", tc.configured, got, tc.want)
			}
		})
	}
}

func TestIsNewerVersion(t *testing.T) {
	cases := []struct {
		candidate, base string
		want            bool
	}{
		{"0.17.0", "0.16.2", true},
		{"0.16.10", "0.16.2", true}, // 按数字而不是字典序比较
		{"0.16.2", "0.16.2", false},
		{"0.16.1", "0.16.2", false},
		{"bad", "0.16.2", false},
		{"0.17.0", "bad", false},
	}
	for _, tc := range cases {
		if got := IsNewerVersion(tc.candidate, tc.base); got != tc.want {
			t.Fatalf("IsNewerVersion(%q, %q) = %v, 期望 %v", tc.candidate, tc.base, got, tc.want)
		}
	}
}

func stubNPMView(t *testing.T, fn func(ctx context.Context, bin string, env []string) ([]byte, []byte, error)) {
	t.Helper()
	old := npmViewRunner
	npmViewRunner = fn
	t.Cleanup(func() { npmViewRunner = old })
}

func TestLatestCLIVersion(t *testing.T) {
	t.Run("正常输出去掉空白", func(t *testing.T) {
		stubNPMView(t, func(ctx context.Context, bin string, env []string) ([]byte, []byte, error) {
			return []byte(" 0.17.3\n"), nil, nil
		})
		got, err := LatestCLIVersion(context.Background(), "", nil)
		if err != nil || got != "0.17.3" {
			t.Fatalf("得到 (%q, %v), 期望 (0.17.3, nil)", got, err)
		}
	})

	t.Run("nodeBinDir 放在 PATH 最前并用于解析 npm", func(t *testing.T) {
		var gotEnv []string
		stubNPMView(t, func(ctx context.Context, bin string, env []string) ([]byte, []byte, error) {
			gotEnv = env
			return []byte("1.0.0"), nil, nil
		})
		if _, err := LatestCLIVersion(context.Background(), "/opt/node/bin", []string{"PATH=/usr/bin"}); err != nil {
			t.Fatalf("LatestCLIVersion 失败: %v", err)
		}
		found := false
		for _, e := range gotEnv {
			if strings.HasPrefix(e, "PATH=/opt/node/bin") {
				found = true
			}
		}
		if !found {
			t.Fatalf("PATH 未包含 nodeBinDir: %v", gotEnv)
		}
	})

	for _, bad := range []string{"", "not-a-version", "1.2", "1.2.3-beta", "1.2.3\n4.5.6"} {
		t.Run(fmt.Sprintf("非法输出%q", bad), func(t *testing.T) {
			stubNPMView(t, func(ctx context.Context, bin string, env []string) ([]byte, []byte, error) {
				return []byte(bad), nil, nil
			})
			if got, err := LatestCLIVersion(context.Background(), "", nil); err == nil {
				t.Fatalf("非法输出应返回错误, 得到 %q", got)
			}
		})
	}

	t.Run("命令失败带 stderr 摘要", func(t *testing.T) {
		stubNPMView(t, func(ctx context.Context, bin string, env []string) ([]byte, []byte, error) {
			return nil, []byte("npm ERR! network offline\n"), errors.New("exit status 1")
		})
		_, err := LatestCLIVersion(context.Background(), "", nil)
		if err == nil || !strings.Contains(err.Error(), "network offline") {
			t.Fatalf("错误应包含 stderr 摘要, 得到 %v", err)
		}
	})

	t.Run("ctx 取消", func(t *testing.T) {
		stubNPMView(t, func(ctx context.Context, bin string, env []string) ([]byte, []byte, error) {
			return nil, nil, ctx.Err()
		})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := LatestCLIVersion(ctx, "", nil); !errors.Is(err, context.Canceled) {
			t.Fatalf("应返回 context.Canceled, 得到 %v", err)
		}
	})
}
