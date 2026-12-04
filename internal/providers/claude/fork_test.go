package claude

import (
	"slices"
	"testing"

	"mcode/internal/harness"
)

func TestClaudeForkWhenActive(t *testing.T) {
	withModelsForTest(t, nil)
	cases := []struct {
		name         string
		forkIfActive bool
		active       bool
		sessionID    string
		wantFork     bool
	}{
		{"首轮且会话被占用", true, true, "s1", true},
		{"首轮但会话空闲", true, false, "s1", false},
		{"非首轮即使被占用", false, true, "s1", false},
		{"没有会话 ID", true, true, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			old := sessionActive
			sessionActive = func(string) bool { return tc.active }
			t.Cleanup(func() { sessionActive = old })

			args := buildArgs(harness.Turn{Mode: harness.ModeAgent, SessionID: tc.sessionID, ForkIfActive: tc.forkIfActive})
			if got := slices.Contains(args, "--fork-session"); got != tc.wantFork {
				t.Fatalf("--fork-session = %v, want %v: %v", got, tc.wantFork, args)
			}
			if tc.wantFork {
				i := slices.Index(args, "--resume")
				if i < 0 || args[i+1] != "s1" || args[i+2] != "--fork-session" {
					t.Fatalf("--fork-session must follow --resume s1: %v", args)
				}
				// 常驻进程的复用指纹不受它影响：首轮之后的轮次不带它也能复用同一进程。
				if !slices.Equal(stripResume(args), stripResume(buildArgs(harness.Turn{Mode: harness.ModeAgent}))) {
					t.Fatalf("stripResume should drop --resume and --fork-session: %v", stripResume(args))
				}
			}
		})
	}
}
