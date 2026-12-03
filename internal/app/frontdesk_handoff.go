package app

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"mcode/internal/config"
	"mcode/internal/fsutil"
	_ "modernc.org/sqlite"
)

// frontdeskHandoffSection 为普通会话提供移交提示。
func frontdeskHandoffSection(dataDir, threadID string) string {
	if strings.TrimSpace(threadID) == "" {
		return ""
	}
	cfg, err := config.Load(dataDir)
	if err != nil || !cfg.Orchestration.Steward.Enabled {
		return ""
	}
	dbPath, err := filepath.Abs(filepath.Join(dataDir, "mcode.db"))
	if err != nil {
		return ""
	}
	dbURL := fsutil.FileURL(dbPath)
	dbURL.RawQuery = "mode=ro"
	if db, err := sql.Open("sqlite", dbURL.String()); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		var id string
		readErr := db.QueryRowContext(ctx, "SELECT value FROM app_settings WHERE key = ?", "steward.feed_thread_id").Scan(&id)
		cancel()
		_ = db.Close()
		if readErr == nil && id == threadID {
			return ""
		}
	}
	return fmt.Sprintf(`## Handing Off to the Steward
For work that needs long-term follow-up across sessions, a scheduled automation, or multiple bees in parallel, suggest the user press %s or choose "Open %s" in the command palette to hand it off in the main session to "%s".
Include known symptoms, relevant files, and acceptance requirements when handing off.`, frontdeskHandoffShortcut(runtime.GOOS), cfg.Orchestration.Steward.Label(), cfg.Orchestration.Steward.Label())
}

func frontdeskHandoffShortcut(goos string) string {
	if goos == "windows" {
		return "Ctrl+Shift+T"
	}
	return "⇧⌘T"
}
