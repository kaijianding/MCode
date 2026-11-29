package mcodeui

import "testing"

func TestGlobalShortcutPlaceholder(t *testing.T) {
	cases := []struct {
		goos string
		want string
	}{
		{goos: "darwin", want: "Cmd+Shift+Space"},
		{goos: "windows", want: "Ctrl+Shift+Space"},
	}

	for _, tc := range cases {
		withShortcutGOOS(t, tc.goos)
		got := globalShortcutPlaceholder()
		if got != tc.want {
			t.Errorf("%s: globalShortcutPlaceholder() = %q，期望 %q", tc.goos, got, tc.want)
		}
		if _, _, err := parseShortcutSpec(got); err != nil {
			t.Errorf("%s: parseShortcutSpec(%q) 失败：%v", tc.goos, got, err)
		}
	}
}

func TestGlobalShortcutDraftText(t *testing.T) {
	cases := []struct {
		goos string
		spec string
		want string
	}{
		{goos: "windows", spec: "CmdOrCtrl+Shift+Space", want: "Ctrl+Shift+Space"},
		{goos: "windows", spec: "cmdorctrl+K", want: "Ctrl+K"},
		{goos: "windows", spec: "Alt+Space", want: "Alt+Space"},
		{goos: "windows", spec: "", want: ""},
		{goos: "darwin", spec: "CmdOrCtrl+Shift+Space", want: "CmdOrCtrl+Shift+Space"},
	}

	for _, tc := range cases {
		withShortcutGOOS(t, tc.goos)
		got := globalShortcutDraftText(tc.spec)
		if got != tc.want {
			t.Errorf("%s: globalShortcutDraftText(%q) = %q，期望 %q", tc.goos, tc.spec, got, tc.want)
		}
	}
}
