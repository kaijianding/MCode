//go:build !windows

package mcodeui

func isTransientExportReadErr(error) bool {
	return false
}
