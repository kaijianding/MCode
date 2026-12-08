package config

import "testing"

func TestNormalizeCommandShell(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"", ""}, {"git-bash", "git-bash"}, {" pwsh\t", "pwsh"},
		{" powershell ", "powershell"}, {"unknown", ""}, {"bash", ""},
	} {
		cfg := Defaults()
		cfg.Workbench.CommandShell = tc.input
		if got := Normalize(cfg).Workbench.CommandShell; got != tc.want {
			t.Errorf("输入 %q：得到 %q，期望 %q", tc.input, got, tc.want)
		}
	}
	if got := Defaults().Workbench.CommandShell; got != "" {
		t.Errorf("默认偏好应为自动：%q", got)
	}
}
