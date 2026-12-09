package git

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testHash(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func TestRevertHunkTouchesOnlySelectedBlock(t *testing.T) {
	t.Parallel()
	d := t.TempDir()
	p := filepath.Join(d, "a.txt")
	old := "one\ntwo\nthree\nfour\nfive\n"
	next := "one\nTWO\nthree\nFOUR\nfive\n"
	if err := os.WriteFile(p, []byte(next), 0644); err != nil {
		t.Fatal(err)
	}
	h, _ := RevertHunkHash(next, 2, 1)
	got, err := RevertHunk(d, "a.txt", old, next, 2, 1, h, testHash([]byte(next)))
	if err != nil {
		t.Fatal(err)
	}
	want := "one\ntwo\nthree\nFOUR\nfive\n"
	b, _ := os.ReadFile(p)
	if string(b) != want || got != testHash(b) {
		t.Fatalf("got %q %s", b, got)
	}
}
func TestRevertHunkCRLFAndNoFinalNewline(t *testing.T) {
	t.Parallel()
	d := t.TempDir()
	old, next := "a\r\nb\r\nc", "a\r\nB\r\nc"
	os.WriteFile(filepath.Join(d, "a"), []byte(next), 0644)
	h, _ := RevertHunkHash(next, 2, 1)
	if _, err := RevertHunk(d, "a", old, next, 2, 1, h, testHash([]byte(next))); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(d, "a"))
	if string(b) != "a\r\nb\r\nc" {
		t.Fatalf("%q", b)
	}
	if strings.HasSuffix(string(b), "\n") {
		t.Fatal("added final newline")
	}
}
