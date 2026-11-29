package mcodeui

import (
	"errors"
	"io/fs"
	"os"
	"testing"

	"golang.org/x/sys/windows"
)

// isTransientExportReadErr 判断是否为 Windows 原子替换瞬间的共享冲突或拒绝访问错误。
func isTransientExportReadErr(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
		errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
		errors.Is(err, fs.ErrPermission)
}

func TestExportThreadAtomicNoPartialReadTransientErrors(t *testing.T) {
	if !isTransientExportReadErr(windows.ERROR_SHARING_VIOLATION) {
		t.Fatal("expected ERROR_SHARING_VIOLATION to be treated as transient")
	}
	if !isTransientExportReadErr(windows.ERROR_ACCESS_DENIED) {
		t.Fatal("expected ERROR_ACCESS_DENIED to be treated as transient")
	}
	if !isTransientExportReadErr(fs.ErrPermission) {
		t.Fatal("expected fs.ErrPermission to be treated as transient")
	}
	if isTransientExportReadErr(os.ErrNotExist) {
		t.Fatal("expected os.ErrNotExist not to be treated as transient")
	}
	if isTransientExportReadErr(errors.New("boom")) {
		t.Fatal("expected generic error not to be treated as transient")
	}
}
