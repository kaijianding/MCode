package mcodeui

import (
	"os"
	"path/filepath"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mcode/internal/locale"
)

const (
	modalDragGlobalInstructionsEditor         = "modal-drag-global-instructions-editor"
	globalInstructionsEditorMaxW      float32 = 960
	globalInstructionsEditorMaxH      float32 = 720
	globalInstructionsEditorMinW      float32 = 360
	globalInstructionsEditorMinH      float32 = 240
)

func openGlobalInstructionsEditor(st *SettingsState) {
	if st == nil {
		return
	}
	st.mu.Lock()
	var loadErr error
	if !st.globalInstructions.loaded {
		loadErr = st.loadGlobalInstructions()
	}
	path := st.globalInstructions.path
	content := st.globalInstructions.value
	st.cfgMu.Lock()
	appCfg := st.cfg.Appearance
	st.cfgMu.Unlock()

	langPath := path
	if langPath == "" {
		langPath = "AGENTS.md"
	}
	buf := editor.NewBuffer(content)
	buf.SetLanguage(editor.LanguageFor(langPath))
	edState := &editor.State{
		Buffer:      buf,
		Font:        ui.Font{Family: codeFontFamily(appCfg), Size: codeFontSize()},
		LineNumbers: editor.LineNumbersOn,
		ReadOnly:    false,
		SoftWrap:    true,
		Label:       locale.T("setExtGlobalInstrEditor"),
	}
	st.globalInstructionsEditor = globalInstructionsEditorState{
		open:  true,
		state: edState,
		base:  content,
	}
	st.mu.Unlock()

	if loadErr != nil {
		st.noteError(loadErr.Error())
	}
	st.invalidate()
}

func saveGlobalInstructionsEditor(st *SettingsState) bool {
	if st == nil {
		return false
	}
	st.mu.Lock()
	ed := st.globalInstructionsEditor.state
	if !st.globalInstructionsEditor.open || ed == nil || ed.Buffer == nil {
		st.mu.Unlock()
		return false
	}
	content := ed.Buffer.String()
	if !st.globalInstructions.loaded {
		if err := st.loadGlobalInstructions(); err != nil {
			st.mu.Unlock()
			st.noteError(err.Error())
			st.invalidate()
			return false
		}
	}
	st.globalInstructions.value = content
	st.globalInstructions.dirty = true
	st.mu.Unlock()

	st.noteTextEdit()
	if !st.flushTextSave(true) {
		st.invalidate()
		return false
	}

	st.mu.Lock()
	if st.globalInstructionsEditor.open && st.globalInstructionsEditor.state == ed {
		st.globalInstructionsEditor.base = content
		ed.Buffer.MarkSaved()
	}
	st.mu.Unlock()
	st.invalidate()
	return true
}

func requestCloseGlobalInstructionsEditor(st *SettingsState) {
	if st == nil {
		return
	}
	st.mu.Lock()
	if !st.globalInstructionsEditor.open {
		st.mu.Unlock()
		return
	}
	ed := st.globalInstructionsEditor.state
	dirty := ed != nil && ed.Buffer != nil && ed.Buffer.String() != st.globalInstructionsEditor.base
	if !dirty {
		st.globalInstructionsEditor = globalInstructionsEditorState{}
		st.mu.Unlock()
		modalDragReset(modalDragGlobalInstructionsEditor)
		st.invalidate()
		return
	}
	st.globalInstructionsEditor.confirm = true
	st.mu.Unlock()
	st.invalidate()
}

func closeGlobalInstructionsEditor(st *SettingsState) {
	if st == nil {
		return
	}
	st.mu.Lock()
	st.globalInstructionsEditor = globalInstructionsEditorState{}
	st.mu.Unlock()
	modalDragReset(modalDragGlobalInstructionsEditor)
	st.invalidate()
}

func renderGlobalInstructionsEditor(c *ui.Context, st *SettingsState) {
	if st == nil {
		return
	}
	st.mu.Lock()
	open := st.globalInstructionsEditor.open
	confirmOpenBefore := st.globalInstructionsEditor.confirm
	ed := st.globalInstructionsEditor.state
	base := st.globalInstructionsEditor.base
	path := st.globalInstructions.path
	inlineDirty := st.globalInstructions.dirty
	st.mu.Unlock()

	if !open || ed == nil || ed.Buffer == nil {
		modalDragReset(modalDragGlobalInstructionsEditor)
		RenderConfirmDialog(c, ConfirmDialog{
			Key:  modalDragGlobalInstructionsEditor + "-discard",
			Open: false,
		})
		return
	}

	st.cfgMu.Lock()
	errMsg := st.errorMessage
	st.cfgMu.Unlock()

	modified := ed.Buffer.String() != base || inlineDirty
	displayPath := formatDisplayPathHome(path)
	winW, winH := c.Size()
	width, height := modalResizeSize(
		modalDragGlobalInstructionsEditor,
		globalInstructionsEditorMaxW,
		globalInstructionsEditorMaxH,
		globalInstructionsEditorMinW,
		globalInstructionsEditorMinH,
		winW,
		winH,
	)

	dialogOpen := true
	Sheet(c, SheetProps{
		Key:     modalDragGlobalInstructionsEditor,
		CardKey: "global-instructions-editor-card",
		Label:   locale.T("setExtGlobalInstrEditor"),
		Open:    &dialogOpen,
		Width:   width,
		Height:  height,
	}, func() {
		modalDragHandle(c, modalDragGlobalInstructionsEditor, ui.Row(c.Key("global-instructions-editor-head")).
			Padding(Space4, Space5).
			AlignItems(ui.Center).
			Gap(Space3).
			Shrink(0)).Children(func() {
			ui.Text(c, "AGENTS.md").
				FontSize(uiFont(TypeTitle)).
				FontWeight(600).
				TextColor(ThemePrimaryText(c)).
				SingleLine()
			if modified {
				dotStatus := StatusAttention
				Capsule(c, CapsuleProps{
					Key:        "global-instructions-editor-dirty",
					Text:       locale.T("setExtUnsaved"),
					LeadingDot: &dotStatus,
					Tone:       ToneWarning,
					Size:       ControlXS,
				})
			}
			if displayPath != "" {
				Button(c, ButtonOpts{
					Key:     "global-instructions-editor-path",
					Text:    displayPath,
					Icon:    IconFolderOpen(),
					Variant: ButtonGhost,
					Size:    ControlSM,
					Tooltip: displayPath,
					OnClick: func() { revealGlobalInstructionsPath(path) },
				})
			}
			ui.Spacer(c)
			IconButton(c, IconButtonProps{
				Key:     "global-instructions-editor-close",
				Icon:    IconX(),
				Label:   locale.T("setExtCloseEditor"),
				Size:    ControlSM,
				Variant: ButtonGhost,
				OnClick: func() { requestCloseGlobalInstructionsEditor(st) },
			}).Shrink(0).Cursor(ui.CursorPointer)
		})

		ui.Box(c.Key("global-instructions-editor-head-rule")).
			Height(Hairline).
			Background(ThemeHairline(c)).
			Shrink(0)

		if errMsg != "" {
			ui.Row(c.Key("global-instructions-editor-error")).
				FillWidth().
				Padding(Space2, Space5).
				Background(ThemeDanger(c).Alpha(0.15)).
				Shrink(0).
				Children(func() {
					ui.Text(c, errMsg).
						FontSize(uiFont(TypeFootnote)).
						TextColor(ThemeDanger(c))
				})
		}

		ui.Column(c.Key("global-instructions-editor-body")).
			Grow(1).
			FillWidth().
			MinWidth(0).
			MinHeight(0).
			Background(ThemeSurfaceCanvas(c)).
			Clip().
			Children(func() {
				editor.View(c.Key("global-instructions-editor-view"), ed).
					Grow(1).
					FillWidth().
					MinWidth(0).
					MinHeight(0)
			})

		ui.Box(c.Key("global-instructions-editor-foot-rule")).
			Height(Hairline).
			Background(ThemeHairline(c)).
			Shrink(0)

		ui.Row(c.Key("global-instructions-editor-footer")).
			FillWidth().
			Padding(Space3, Space5).
			AlignItems(ui.Center).
			Gap(Space3).
			Shrink(0).
			Children(func() {
				ui.Spacer(c)
				Button(c, ButtonOpts{
					Key:     "global-instructions-editor-cancel",
					Text:    locale.T("commonCancel"),
					Variant: ButtonSecondary,
					OnClick: func() { requestCloseGlobalInstructionsEditor(st) },
				})
				Button(c, ButtonOpts{
					Key:     "global-instructions-editor-save",
					Text:    locale.T("commonSave"),
					Variant: ButtonPrimary,
					OnClick: func() { saveGlobalInstructionsEditor(st) },
				})
			})

		modalResizeGripsMin(
			c,
			modalDragGlobalInstructionsEditor,
			width,
			height,
			globalInstructionsEditorMinW,
			globalInstructionsEditorMinH,
		)
	}).Clip()

	if !confirmOpenBefore && c.Shortcut(ui.Cmd, ui.KeyS) {
		saveGlobalInstructionsEditor(st)
	}
	if !dialogOpen && !confirmOpenBefore {
		requestCloseGlobalInstructionsEditor(st)
	}

	RenderConfirmDialog(c, ConfirmDialog{
		Key:          modalDragGlobalInstructionsEditor + "-discard",
		Open:         confirmOpenBefore,
		Tone:         ConfirmDanger,
		Title:        locale.T("setExtDiscardUnsavedTitle"),
		Body:         locale.T("setExtDiscardUnsavedBody"),
		ConfirmLabel: locale.T("setExtDiscard"),
		CancelLabel:  locale.T("setExtKeepEditing"),
		OnCancel: func() {
			st.mu.Lock()
			st.globalInstructionsEditor.confirm = false
			st.mu.Unlock()
			st.invalidate()
		},
		OnConfirm: func() {
			closeGlobalInstructionsEditor(st)
		},
	})
}

// revealGlobalInstructionsPath 在系统文件管理器中定位全局指令文件；文件不存在时定位到父目录。
func revealGlobalInstructionsPath(path string) {
	if path == "" {
		return
	}
	target := path
	if _, err := os.Stat(target); os.IsNotExist(err) {
		target = filepath.Dir(target)
	}
	openItemInFinder(target)
}
