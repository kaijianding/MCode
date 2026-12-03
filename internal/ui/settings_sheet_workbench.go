package mcodeui

import (
	"github.com/egoist/mygo/ui"
	"mcode/internal/locale"
)

func worktreeCleanupCount(_ *SettingsState) string {
	globalArchiveWorktreeState.mu.Lock()
	defer globalArchiveWorktreeState.mu.Unlock()
	if !globalArchiveWorktreeState.loaded {
		return ""
	}
	return locale.T("setCoreWorktreeCount", "count", len(globalArchiveWorktreeState.items))
}

var sheetWorktree = settingsSheet{
	ID:       "worktree",
	Title:    "Worktree 清理",
	TitleKey: "setCoreSheetWorktree",
	Body: func(c *ui.Context, st *SettingsState) {
		renderArchiveWorktreeSectionWithTitle(c, st, "")
	},
}

func init() { settingsTreeSheetDefs = append(settingsTreeSheetDefs, sheetWorktree) }
