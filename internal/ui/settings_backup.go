package mcodeui

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"mcode/internal/backup"
	"mcode/internal/locale"
)

var (
	backupCreate     = backup.Create
	backupStage      = backup.Stage
	backupConfirm    = backup.ConfirmPending
	backupDiscard    = backup.DiscardPending
	backupTakeResult = backup.TakeResult
	backupSaveDialog = func(path string) (string, error) {
		return mygo.Dialog.Save(mygo.SaveDialogOptions{Title: locale.T("setExtBackupBtn"), DefaultPath: path, ButtonLabel: locale.T("setExtBackupBtn"), Filters: []mygo.FileFilter{{Name: locale.T("setExtBackupFilterName"), Extensions: []string{"mcodebackup"}}}, CreateDirectories: true})
	}
	backupOpenDialog = func() ([]string, error) {
		return mygo.Dialog.Open(mygo.OpenDialogOptions{Title: locale.T("setExtRestoreBtn"), Filters: []mygo.FileFilter{{Name: locale.T("setExtBackupFilterName"), Extensions: []string{"mcodebackup"}}}})
	}
	appRelaunch = func() {
		relaunching.Store(true)
		mygo.App.Relaunch()
	}
)

var relaunching atomic.Bool

// Relaunching 表示用户发起的重启不应被「最小化到托盘」拦截。
func Relaunching() bool { return relaunching.Load() }

var backupResultOnce sync.Once
var backupResultUI struct {
	mu        sync.Mutex
	failures  []backup.SecretFailure
	errorText string
}

func renderBackupStartupResult(c *ui.Context, s *chatState) {
	backupResultOnce.Do(func() {
		dir := resolveDataDirFallback()
		if st := getChatSettings(s); st != nil && archiveSettingsDataDir(st) != "" {
			dir = archiveSettingsDataDir(st)
		}
		go func() {
			result, err := backupTakeResult(dir)
			if err != nil || (result.Error == "" && len(result.SecretFailures) == 0) {
				return
			}
			backupResultUI.mu.Lock()
			backupResultUI.failures = result.SecretFailures
			backupResultUI.errorText = result.Error
			backupResultUI.mu.Unlock()
			s.invalidate()
		}()
	})
	backupResultUI.mu.Lock()
	failures := append([]backup.SecretFailure(nil), backupResultUI.failures...)
	errorText := backupResultUI.errorText
	backupResultUI.mu.Unlock()
	if errorText == "" && len(failures) == 0 {
		return
	}
	title, detail := locale.T("setExtBackupPartialSecretsTitle"), backupFailureDetails(failures)
	if errorText != "" {
		title, detail = locale.T("setExtBackupRestoreRevertedTitle"), []string{errorText}
	}
	RenderConfirmDialog(c, ConfirmDialog{Key: "backup-result", Open: true, Tone: ConfirmNotice, Title: title, Detail: detail, ConfirmLabel: locale.T("setExtOK"), OnConfirm: func() {
		backupResultUI.mu.Lock()
		backupResultUI.failures = nil
		backupResultUI.errorText = ""
		backupResultUI.mu.Unlock()
		s.invalidate()
	}})
}

func backupFailureDetails(failures []backup.SecretFailure) []string {
	detail := make([]string, 0, len(failures))
	for _, failure := range failures {
		detail = append(detail, failure.Service+" · "+failure.Account+" · "+failure.Reason)
	}
	return detail
}

var backupUI struct {
	mu             sync.Mutex
	working        bool
	operation      string
	cancel         context.CancelFunc
	message        string
	messageErr     bool
	restoreMessage string
	confirm        bool
	relaunching    bool
	mode           string
	source         string
}

// backupPasswordDraft 保存备份密码弹窗的输入草稿与选项，只在 UI 线程读写，后台不碰。
var backupPasswordDraft struct {
	password string
	repeat   string
	history  bool
}

func backupError(err error) string {
	switch {
	case errors.Is(err, backup.ErrWrongPassword):
		return locale.T("setExtBackupErrWrongPassword")
	case errors.Is(err, backup.ErrInvalidArchive):
		return locale.T("setExtBackupErrInvalidArchive")
	case errors.Is(err, backup.ErrUnsupportedVersion):
		return locale.T("setExtBackupErrUnsupportedVersion")
	default:
		return err.Error()
	}
}

func clearBackupPassword(password []byte) { clear(password) }

func backupPasswordValid(mode, password, repeat string) bool {
	return password != "" && (mode != "backup" || password == repeat)
}

func startBackup(st *SettingsState, password []byte, history bool) {
	backupUI.mu.Lock()
	if backupUI.working {
		backupUI.mu.Unlock()
		clearBackupPassword(password)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	backupUI.working, backupUI.operation, backupUI.cancel, backupUI.message, backupUI.messageErr = true, "backup", cancel, "", false
	backupUI.mu.Unlock()
	st.invalidate()
	go func() {
		defer cancel()
		path, err := backupSaveDialog(filepath.Join(downloadsDir(), "mcode-"+time.Now().Format("20060102")+".mcodebackup"))
		if err == nil && path != "" {
			if filepath.Ext(path) == "" {
				path += ".mcodebackup"
			}
			err = backupCreate(ctx, backup.CreateOptions{DataDir: archiveSettingsDataDir(st), Destination: path, Password: password, IncludeHistory: history})
		}
		clearBackupPassword(password)
		backupUI.mu.Lock()
		backupUI.working, backupUI.operation, backupUI.cancel = false, "", nil
		if err != nil {
			backupUI.message, backupUI.messageErr = err.Error(), true
		} else if path != "" {
			backupUI.message, backupUI.messageErr = locale.T("setExtBackupSaved"), false
		}
		backupUI.mu.Unlock()
		st.invalidate()
	}()
}

func chooseBackupRestore(st *SettingsState) {
	backupUI.mu.Lock()
	if backupUI.working {
		backupUI.mu.Unlock()
		return
	}
	backupUI.working, backupUI.operation, backupUI.restoreMessage = true, "open", ""
	backupUI.mu.Unlock()
	st.invalidate()
	go func() {
		paths, err := backupOpenDialog()
		backupUI.mu.Lock()
		backupUI.working, backupUI.operation = false, ""
		if err != nil {
			backupUI.restoreMessage = err.Error()
		} else if len(paths) > 0 && paths[0] != "" {
			backupUI.source, backupUI.mode = paths[0], "restore"
		}
		backupUI.mu.Unlock()
		st.invalidate()
	}()
}

func startBackupRestore(st *SettingsState, source string, password []byte) {
	backupUI.mu.Lock()
	if backupUI.working {
		backupUI.mu.Unlock()
		clearBackupPassword(password)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	backupUI.working, backupUI.operation, backupUI.cancel, backupUI.restoreMessage = true, "restore", cancel, ""
	backupUI.mu.Unlock()
	st.invalidate()
	go func() {
		defer cancel()
		_, err := backupStage(ctx, backup.StageOptions{DataDir: archiveSettingsDataDir(st), Source: source, Password: password})
		clearBackupPassword(password)
		backupUI.mu.Lock()
		backupUI.working, backupUI.operation, backupUI.cancel = false, "", nil
		if err != nil {
			backupUI.restoreMessage = backupError(err)
		} else {
			backupUI.confirm = true
		}
		backupUI.mu.Unlock()
		st.invalidate()
	}()
}

func finishBackupRestore(st *SettingsState, confirm bool) {
	backupUI.mu.Lock()
	if !backupUI.confirm || backupUI.relaunching {
		backupUI.mu.Unlock()
		return
	}
	backupUI.confirm = false
	backupUI.relaunching = confirm
	backupUI.mu.Unlock()
	var err error
	if confirm {
		err = backupConfirm(archiveSettingsDataDir(st))
	} else {
		err = backupDiscard(archiveSettingsDataDir(st))
	}
	if err != nil {
		backupUI.mu.Lock()
		backupUI.restoreMessage, backupUI.relaunching = err.Error(), false
		backupUI.mu.Unlock()
	} else if confirm {
		appRelaunch()
	}
	st.invalidate()
}

func backupResultColor(c *ui.Context, isErr bool) ui.Color {
	if isErr {
		return ThemeDanger(c)
	}
	return ThemeSecondaryText(c)
}

func renderBackupControl(c *ui.Context, st *SettingsState) {
	backupUI.mu.Lock()
	working, operation, message, messageErr := backupUI.working, backupUI.operation, backupUI.message, backupUI.messageErr
	backupUI.mu.Unlock()
	ui.Row(c.Key("backup-controls")).AlignItems(ui.Center).Gap(Space3).Children(func() {
		if message != "" {
			isErr := messageErr || message != locale.T("setExtBackupSaved")
			ui.Text(c, message).FontSize(uiFont(TypeFootnote)).TextColor(backupResultColor(c, isErr)).SingleLine().Shrink(1).MinWidth(0).Tooltip(message)
		}
		label := locale.T("setExtBackupEllipsis")
		if operation == "backup" {
			label = locale.T("setExtBackingUp")
		}
		Button(c.Key("backup-open"), ButtonOpts{Text: label, Variant: ButtonSecondary, Disabled: working, Loading: operation == "backup", OnClick: func() {
			backupUI.mu.Lock()
			backupUI.mode = "backup"
			backupUI.mu.Unlock()
			backupPasswordDraft.password, backupPasswordDraft.repeat = "", ""
			st.invalidate()
		}})
	})
	renderBackupPasswordDialog(c, st)
}

func renderRestoreControl(c *ui.Context, st *SettingsState) {
	backupUI.mu.Lock()
	working, operation, message, confirm := backupUI.working, backupUI.operation, backupUI.restoreMessage, backupUI.confirm
	backupUI.mu.Unlock()
	ui.Row(c.Key("restore-controls")).AlignItems(ui.Center).Gap(Space3).Children(func() {
		if message != "" {
			ui.Text(c, message).FontSize(uiFont(TypeFootnote)).TextColor(ThemeDanger(c))
		}
		label := locale.T("setExtRestoreEllipsis")
		if operation == "restore" {
			label = locale.T("setExtVerifying")
		}
		Button(c.Key("restore-open"), ButtonOpts{Text: label, Variant: ButtonSecondary, Disabled: working, Loading: operation == "open" || operation == "restore", OnClick: func() { chooseBackupRestore(st) }})
	})
	RenderConfirmDialog(c, ConfirmDialog{Key: "backup-restore-confirm", Open: confirm, Tone: ConfirmDanger, Title: locale.T("setExtRestoreConfirmTitle"), Body: locale.T("setExtRestoreConfirmBody"), ConfirmLabel: locale.T("setExtRestoreConfirmBtn"), CancelAutoFocus: true, OnConfirm: func() { finishBackupRestore(st, true) }, OnCancel: func() { finishBackupRestore(st, false) }})
}

func renderBackupPasswordDialog(c *ui.Context, st *SettingsState) {
	backupUI.mu.Lock()
	mode := backupUI.mode
	backupUI.mu.Unlock()
	if mode == "" {
		return
	}
	open := true
	submit := func() {
		if !backupPasswordValid(mode, backupPasswordDraft.password, backupPasswordDraft.repeat) {
			return
		}
		password := []byte(backupPasswordDraft.password)
		history := backupPasswordDraft.history
		backupPasswordDraft.password, backupPasswordDraft.repeat = "", ""
		backupUI.mu.Lock()
		source := backupUI.source
		backupUI.mode = ""
		backupUI.mu.Unlock()
		if mode == "backup" {
			startBackup(st, password, history)
		} else {
			startBackupRestore(st, source, password)
		}
	}
	modalDragModal(c, "backup-password", &open, func() {
		ui.Column(c.Key("backup-password-card")).Width(400).Background(ThemeSurface(c)).BorderColor(ThemeBorder(c)).BorderWidth(1).Radius(RadiusLG).Padding(Space5).Gap(Space4).Children(func() {
			title := locale.T("setExtBackupSetPasswordTitle")
			if mode == "restore" {
				title = locale.T("setExtBackupEnterPasswordTitle")
			}
			modalDragHandle(c, "backup-password", ui.Row(c.Key("backup-password-title")).FillWidth().Children(func() { ui.Text(c, title).FontSize(uiFont(TypeTitle)).FontWeight(600).TextColor(ThemePrimaryText(c)) }))
			TextField(c, TextFieldProps{Key: "backup-password-input", Value: &backupPasswordDraft.password, Placeholder: locale.T("setExtPasswordPlaceholder"), Password: true, FillWidth: true, AutoFocus: true, OnSubmit: func(string) { submit() }})
			if mode == "backup" {
				TextField(c, TextFieldProps{Key: "backup-password-repeat", Value: &backupPasswordDraft.repeat, Placeholder: locale.T("setExtConfirmPasswordPlaceholder"), Password: true, FillWidth: true, OnSubmit: func(string) { submit() }})
				if backupPasswordDraft.repeat != "" && backupPasswordDraft.password != backupPasswordDraft.repeat {
					ui.Text(c, locale.T("setExtPasswordsDoNotMatch")).FontSize(uiFont(TypeFootnote)).TextColor(ThemeDanger(c))
				}
				includeHistoryLabel := locale.T("setExtBackupIncludeHistory")
				ui.Row(c.Key("backup-history-row")).FillWidth().AlignItems(ui.Center).Children(func() {
					ui.Text(c, includeHistoryLabel).Grow(1).TextColor(ThemePrimaryText(c)).Tooltip(settingHint("backup-include-history"))
					Switch(c, "backup-history", &backupPasswordDraft.history, includeHistoryLabel, nil)
				})
			}
			valid := backupPasswordValid(mode, backupPasswordDraft.password, backupPasswordDraft.repeat)
			ui.Row(c.Key("backup-password-actions")).FillWidth().Justify(ui.End).Gap(Space3).Children(func() {
				Button(c.Key("backup-password-cancel"), ButtonOpts{Text: locale.T("commonCancel"), Variant: ButtonSecondary, OnClick: func() { open = false }})
				Button(c.Key("backup-password-confirm"), ButtonOpts{Text: locale.T("commonConfirm"), Variant: ButtonPrimary, Disabled: !valid, OnClick: submit})
			})
		})
	})
	if !open {
		backupPasswordDraft.password, backupPasswordDraft.repeat = "", ""
		backupUI.mu.Lock()
		backupUI.mode = ""
		backupUI.mu.Unlock()
		st.invalidate()
	}
}
