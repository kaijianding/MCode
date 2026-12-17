package mcodeui

import (
	"testing"

	"mcode/internal/config"
)

func TestMainWindowCloseHidesToTray(t *testing.T) {
	tray := func(show bool) config.Config {
		var cfg config.Config
		cfg.Startup.QuitAction = config.QuitActionMinimizeToTray
		cfg.Startup.ShowTrayIcon = show
		return cfg
	}
	tests := []struct {
		name     string
		threadID string
		cfg      config.Config
		quitting bool
		want     bool
	}{
		{"托盘模式非退出隐藏", "", tray(true), false, true},
		{"托盘模式退出不隐藏", "", tray(true), true, false},
		{"线程窗口不隐藏", "t1", tray(true), false, false},
		{"未开启托盘图标不隐藏", "", tray(false), false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hideMainWindowOnClose(tt.threadID, tt.cfg, tt.quitting); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}
