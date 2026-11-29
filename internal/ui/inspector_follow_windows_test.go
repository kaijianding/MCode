package mcodeui

import "testing"

func TestInspectorFollowPathWindows(t *testing.T) {
	const root = `D:\dev\wintest-j`
	cases := []struct {
		path string
		want string
	}{
		{path: `D:\dev\wintest-j\README.md`, want: "README.md"},
		{path: `D:\dev\wintest-j\sub\notes.txt`, want: "sub/notes.txt"},
		{path: "D:/dev/wintest-j/README.md", want: "README.md"},
		{path: "/tmp/magpie-claude-work-65532/README.md", want: ""},
		{path: `\\other\share\a.txt`, want: ""},
		{path: `sub\notes.txt`, want: "sub/notes.txt"},
		{path: `D:\other\a.txt`, want: ""},
	}
	for _, tc := range cases {
		if got := inspectorFollowPath(root, tc.path); got != tc.want {
			t.Fatalf("inspectorFollowPath(%q, %q) = %q, want %q", root, tc.path, got, tc.want)
		}
	}
}
