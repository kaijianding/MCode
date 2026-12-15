package mcodeui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func assertReactiveClean(tb testing.TB, tt *ui.Tester, files ...string) {
	tb.Helper()
	checks := []struct {
		kind  string
		items []string
	}{
		{"untracked read", tt.Untracked()},
		{"owned write", tt.OwnedWrites()},
		{"store write", tt.StoreWrites()},
		{"static effect", tt.StaticEffects()},
	}
	for _, c := range checks {
		for _, loc := range c.items {
			if len(files) > 0 && !matchesAnyReactiveFile(loc, files) {
				continue
			}
			tb.Errorf("%s: %s", c.kind, loc)
		}
	}
	for _, r := range tt.Remakes() {
		if r.Cause != ui.RemakeSameKey {
			continue
		}
		if len(files) > 0 && !matchesAnyReactiveFile(r.At, files) {
			continue
		}
		tb.Errorf("same-key remake: %s (frame=%d runs=%d made=%d)", r.At, r.Frame, r.Runs, r.Made)
	}
}

func matchesAnyReactiveFile(loc string, files []string) bool {
	for _, f := range files {
		if strings.Contains(loc, f) {
			return true
		}
	}
	return false
}

type reactiveAssertRecorder struct {
	testing.TB
	helpers int
	errors  []string
}

func (r *reactiveAssertRecorder) Helper() {
	r.helpers++
}

func (r *reactiveAssertRecorder) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

func TestAssertReactiveClean(t *testing.T) {
	sig := ui.NewSignal("untracked")
	dirtyTT := ui.NewTester(func() {
		_ = sig.Get()
		ui.Text("static")
	}, 200, 100)
	dirtyTT.Frame()

	matched := &reactiveAssertRecorder{TB: t}
	assertReactiveClean(matched, dirtyTT, "reactive_assert_test.go")
	if matched.helpers == 0 {
		t.Fatal("assertReactiveClean 应调用 tb.Helper()")
	}
	if len(matched.errors) == 0 {
		t.Fatal("匹配本文件名的过滤应报出至少一条 untracked read")
	}
	for _, msg := range matched.errors {
		if !strings.Contains(msg, "untracked read:") || !strings.Contains(msg, "reactive_assert_test.go") {
			t.Fatalf("报错格式或来源不符：%q", msg)
		}
	}

	unmatched := &reactiveAssertRecorder{TB: t}
	assertReactiveClean(unmatched, dirtyTT, "no_such_file")
	if len(unmatched.errors) != 0 {
		t.Fatalf("不相关过滤不应报错，实际：%v", unmatched.errors)
	}

	cleanSig := ui.NewSignal("clean")
	cleanTT := ui.NewTester(func() {
		ui.Text(cleanSig.Get)
	}, 200, 100)
	cleanTT.Frame()

	cleanRec := &reactiveAssertRecorder{TB: t}
	assertReactiveClean(cleanRec, cleanTT, "reactive_assert_test.go")
	if len(cleanRec.errors) != 0 {
		t.Fatalf("干净视图不应报错，实际：%v", cleanRec.errors)
	}

	type sameKeyModel struct{ Value string }
	ver := ui.NewSignal(0)
	sameTT := ui.NewTester(func() {
		lay := ui.NewMemoFunc(func() *sameKeyModel {
			_ = ver.Get()
			return &sameKeyModel{Value: "same"}
		}, func(a, b *sameKeyModel) bool { return a == b })
		ui.DynamicOn(lay.Get, func(m *sameKeyModel) {
			ui.Text(m.Value)
		})
	}, 200, 100)
	sameTT.Frame()
	for i := 1; i <= 5; i++ {
		ver.Set(i)
		sameTT.Frame()
	}
	sameRec := &reactiveAssertRecorder{TB: t}
	assertReactiveClean(sameRec, sameTT, "reactive_assert_test.go")
	if len(sameRec.errors) == 0 {
		t.Fatal("连续返回同内容新指针的 DynamicOn 应报出 same-key remake")
	}
	for _, msg := range sameRec.errors {
		if !strings.Contains(msg, "same-key remake:") || !strings.Contains(msg, "reactive_assert_test.go") {
			t.Fatalf("same-key remake 报错格式或来源不符：%q", msg)
		}
	}
}
