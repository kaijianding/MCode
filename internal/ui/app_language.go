package mcodeui

import (
	"sync"

	"github.com/egoist/mygo"
	"mcode/internal/config"
)

// setAppLocale 是切换界面语言的注入点；测试换成只记录调用的假函数，
// 真实的 SetLocale 会把语言写进系统 defaults。
var setAppLocale = func(tag string) { mygo.App.SetLocale(tag) }

// appLanguage 记住最近一次交给 setAppLocale 的语言：设置每次保存都会走 applyAppLanguage，
// 值没变就不再调用，避免重复写 defaults。不用 ChosenLocale 对照：它在非主线程会等主线程，
// 而保存路径可能正持有设置锁。
var appLanguage struct {
	mu  sync.Mutex
	set bool
	tag string
}

// applyAppLanguage 把配置里的界面语言交给 mygo。持锁调用 setAppLocale 以保持先后顺序：
// 非主线程上它只投递到主线程，不会等待。
func applyAppLanguage(cfg config.AppearanceConfig) {
	want := cfg.LanguageValue()
	appLanguage.mu.Lock()
	defer appLanguage.mu.Unlock()
	if appLanguage.set && appLanguage.tag == want {
		return
	}
	appLanguage.set, appLanguage.tag = true, want
	setAppLocale(want)
}

// ApplyAppLanguage 供启动时调用：窗口创建前按配置应用界面语言。
func ApplyAppLanguage(cfg config.AppearanceConfig) { applyAppLanguage(cfg) }

// WatchAppLocale 在界面语言变化后重建原生菜单，再调用 onChange（可为 nil，如刷新托盘）。
func WatchAppLocale(onChange func()) (off func()) {
	return mygo.App.OnLocaleChanged(func(string) {
		refreshAppMenu()
		if onChange != nil {
			onChange()
		}
	})
}
