package mcodeui

import (
	"encoding/json"
	"fmt"
	"runtime"

	"github.com/egoist/mygo/ui"
	"mcode/internal/locale"
)

const (
	previewFindHighlightAllName     = "mcode-find-all"
	previewFindHighlightCurrentName = "mcode-find-current"
	previewFindStyleElementID       = "__mcode-find-style"
)

type previewFindResult struct {
	Total int `json:"total"`
	Index int `json:"index"`
}

func previewFindOpenMods() ui.Modifiers {
	if runtime.GOOS != "darwin" {
		return ui.Ctrl | ui.Shift
	}
	return ui.Cmd
}

func previewFindShortcutLabel() string {
	if runtime.GOOS != "darwin" {
		return shortcutDisplay("⇧⌘F")
	}
	return "⌘F"
}

func previewCanSearchLocked(st *browserTab) bool {
	return st != nil && (st.url != "" || st.html != "") && !st.webFailed
}

func previewSnapshotCanSearch(snap previewSnapshot) bool {
	return (snap.url != "" || snap.html != "") && !snap.webFailed
}

// previewFindScript 生成页内查找并高亮全部/当前匹配的注入脚本。
// 查询串用 json.Marshal 转义后再嵌入，避免引号、反斜杠或 </script> 破坏脚本语法。
func previewFindScript(query string, targetIndex int) string {
	if query == "" {
		return previewFindClearScript()
	}
	encodedQuery, err := json.Marshal(query)
	if err != nil {
		encodedQuery = []byte(`""`)
	}
	return fmt.Sprintf(`(function (query, targetIndex) {
  var ALL = %q;
  var CUR = %q;
  var STYLE_ID = %q;
  if (!query) {
    if (typeof CSS !== "undefined" && CSS.highlights) {
      CSS.highlights.delete(ALL);
      CSS.highlights.delete(CUR);
    }
    var oldStyle = document.getElementById(STYLE_ID);
    if (oldStyle && oldStyle.parentNode) oldStyle.parentNode.removeChild(oldStyle);
    return JSON.stringify({total: 0, index: 0});
  }
  var style = document.getElementById(STYLE_ID);
  if (!style) {
    style = document.createElement("style");
    style.id = STYLE_ID;
    style.textContent = "::highlight(" + ALL + "){background-color:#fde047;color:#111827;}::highlight(" + CUR + "){background-color:#fb923c;color:#111827;}";
    var parent = document.head || document.documentElement;
    if (parent) parent.appendChild(style);
  }
  if (typeof CSS !== "undefined" && CSS.highlights) {
    CSS.highlights.delete(ALL);
    CSS.highlights.delete(CUR);
  }
  var root = document.body || document.documentElement;
  if (!root || !document.createTreeWalker || !document.createRange) {
    return JSON.stringify({total: 0, index: 0});
  }
  var walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT, {
    acceptNode: function (node) {
      if (!node || !node.nodeValue) return NodeFilter.FILTER_REJECT;
      var el = node.parentElement;
      if (!el) return NodeFilter.FILTER_REJECT;
      if (el.closest && el.closest("script,style,noscript")) return NodeFilter.FILTER_REJECT;
      if (el.getClientRects && el.getClientRects().length === 0) return NodeFilter.FILTER_REJECT;
      var cs = window.getComputedStyle ? window.getComputedStyle(el) : null;
      if (cs && (cs.display === "none" || cs.visibility === "hidden" || cs.visibility === "collapse")) {
        return NodeFilter.FILTER_REJECT;
      }
      return NodeFilter.FILTER_ACCEPT;
    }
  });
  var needle = query.toLowerCase();
  var ranges = [];
  var node;
  while ((node = walker.nextNode())) {
    var text = node.nodeValue;
    var hay = text.toLowerCase();
    var pos = 0;
    while (needle.length > 0) {
      var found = hay.indexOf(needle, pos);
      if (found < 0) break;
      var end = found + needle.length;
      if (hay.length !== text.length) {
        if (found >= text.length) break;
        if (end > text.length) end = text.length;
      }
      var range = document.createRange();
      range.setStart(node, found);
      range.setEnd(node, end);
      ranges.push(range);
      pos = found + needle.length;
    }
  }
  var total = ranges.length;
  if (total === 0) {
    return JSON.stringify({total: 0, index: 0});
  }
  var n = Number(targetIndex) || 1;
  var idx = ((Math.trunc(n) - 1) %% total + total) %% total;
  if (typeof CSS !== "undefined" && CSS.highlights && typeof Highlight !== "undefined") {
    var all = new Highlight();
    for (var i = 0; i < total; i++) {
      all.add(ranges[i]);
    }
    CSS.highlights.set(ALL, all);
    CSS.highlights.set(CUR, new Highlight(ranges[idx]));
  }
  var active = ranges[idx];
  var target = active.startContainer && (active.startContainer.nodeType === 1 ? active.startContainer : active.startContainer.parentElement);
  if (target && target.scrollIntoView) {
    target.scrollIntoView({block: "center"});
  }
  if (active.getBoundingClientRect && window.innerHeight) {
    var rr = active.getBoundingClientRect();
    if (rr && (rr.bottom < 0 || rr.top > window.innerHeight)) {
      window.scrollBy(0, rr.top + rr.height / 2 - window.innerHeight / 2);
    }
  }
  return JSON.stringify({total: total, index: idx + 1});
})(%s, %d)`, previewFindHighlightAllName, previewFindHighlightCurrentName, previewFindStyleElementID, string(encodedQuery), targetIndex)
}

// previewFindClearScript 生成清除页内高亮与注入样式的脚本。
func previewFindClearScript() string {
	return fmt.Sprintf(`(function () {
  if (typeof CSS !== "undefined" && CSS.highlights) {
    CSS.highlights.delete(%q);
    CSS.highlights.delete(%q);
  }
  var style = document.getElementById(%q);
  if (style && style.parentNode) {
    style.parentNode.removeChild(style);
  }
  return JSON.stringify({total: 0, index: 0});
})()`, previewFindHighlightAllName, previewFindHighlightCurrentName, previewFindStyleElementID)
}

func previewParseFindResult(raw any) (previewFindResult, bool) {
	var res previewFindResult
	switch v := raw.(type) {
	case string:
		if v == "" || v == "null" {
			return res, false
		}
		if json.Unmarshal([]byte(v), &res) != nil {
			return res, false
		}
	case nil:
		return res, false
	default:
		blob, err := json.Marshal(v)
		if err != nil || json.Unmarshal(blob, &res) != nil {
			return res, false
		}
	}
	if res.Total < 0 {
		res.Total = 0
	}
	if res.Index < 0 {
		res.Index = 0
	}
	return res, true
}

func previewFindCounterText(query string, index, total int) string {
	if query == "" {
		return ""
	}
	if total <= 0 {
		return "0/0"
	}
	if index < 1 {
		index = 1
	} else if index > total {
		index = total
	}
	return fmt.Sprintf("%d/%d", index, total)
}

func previewRunFind(s *chatState, token previewPageToken, page previewPage, query string, targetIndex int) {
	if token.state == nil || page == nil {
		return
	}
	token.state.findOps.Lock()
	defer token.state.findOps.Unlock()
	previewMu.Lock()
	current := previewStateForTokenLocked(s, token)
	valid := current != nil && current.page != nil && current.findOpen && current.findRevision == token.findRevision
	previewMu.Unlock()
	if !valid {
		return
	}
	raw, err := page.Eval(previewFindScript(query, targetIndex))
	if err != nil {
		return
	}
	res, ok := previewParseFindResult(raw)
	if !ok {
		return
	}
	previewMu.Lock()
	st := previewStateForTokenLocked(s, token)
	if st != nil && st.page != nil && st.findOpen && st.findRevision == token.findRevision {
		st.findTotal = res.Total
		if res.Total <= 0 {
			st.findIndex = 0
		} else if res.Index < 1 {
			st.findIndex = 1
		} else if res.Index > res.Total {
			st.findIndex = res.Total
		} else {
			st.findIndex = res.Index
		}
	}
	previewMu.Unlock()
	if s != nil {
		s.invalidate()
	}
}

func previewRunFindClear(s *chatState, token previewPageToken, page previewPage) {
	if token.state == nil || page == nil {
		return
	}
	token.state.findOps.Lock()
	defer token.state.findOps.Unlock()
	previewMu.Lock()
	current := previewStateForTokenLocked(s, token)
	valid := current != nil && current.page != nil && current.findRevision == token.findRevision
	previewMu.Unlock()
	if valid {
		_, _ = page.Eval(previewFindClearScript())
	}
}

func openPreviewFind(s *chatState, st *browserTab) bool {
	if st == nil {
		return false
	}
	previewMu.Lock()
	if !previewCanSearchLocked(st) {
		previewMu.Unlock()
		return false
	}
	alreadyOpen := st.findOpen
	st.findOpen = true
	st.findFocusPending = true
	var (
		page   previewPage
		token  previewPageToken
		query  string
		target int
	)
	if !alreadyOpen && st.findQuery != "" && st.page != nil {
		st.findRevision++
		target = st.findIndex
		if target < 1 {
			target = 1
		}
		page, token, query = st.page, previewPageTokenLocked(st), st.findQuery
	}
	previewMu.Unlock()
	if page != nil {
		go previewRunFind(s, token, page, query, target)
	}
	if s != nil {
		s.invalidate()
	}
	return true
}

func closePreviewFind(s *chatState, st *browserTab) {
	if st == nil {
		return
	}
	previewMu.Lock()
	st.findOpen = false
	st.findTotal = 0
	st.findIndex = 0
	st.findFocusPending = false
	st.findRevision++
	page, token := st.page, previewPageTokenLocked(st)
	previewMu.Unlock()
	if page != nil {
		go previewRunFindClear(s, token, page)
	}
	if s != nil {
		s.invalidate()
	}
}

func togglePreviewFind(s *chatState, st *browserTab) {
	if st == nil {
		return
	}
	previewMu.Lock()
	open := st.findOpen
	previewMu.Unlock()
	if open {
		closePreviewFind(s, st)
	} else {
		openPreviewFind(s, st)
	}
}

func setPreviewFindQuery(s *chatState, st *browserTab, query string) {
	if st == nil {
		return
	}
	previewMu.Lock()
	st.findQuery = query
	st.findRevision++
	if query == "" {
		st.findTotal = 0
		st.findIndex = 0
		page, token := st.page, previewPageTokenLocked(st)
		previewMu.Unlock()
		if page != nil {
			go previewRunFindClear(s, token, page)
		}
		if s != nil {
			s.invalidate()
		}
		return
	}
	st.findIndex = 1
	page, token := st.page, previewPageTokenLocked(st)
	previewMu.Unlock()
	if page != nil {
		go previewRunFind(s, token, page, query, 1)
	}
	if s != nil {
		s.invalidate()
	}
}

func stepPreviewFind(s *chatState, st *browserTab, backward bool) {
	if st == nil {
		return
	}
	previewMu.Lock()
	if !st.findOpen || st.findQuery == "" {
		previewMu.Unlock()
		return
	}
	nextIndex := 1
	if st.findTotal > 0 {
		if backward {
			if st.findIndex <= 1 {
				nextIndex = st.findTotal
			} else {
				nextIndex = st.findIndex - 1
			}
		} else {
			if st.findIndex >= st.findTotal || st.findIndex < 1 {
				nextIndex = 1
			} else {
				nextIndex = st.findIndex + 1
			}
		}
	}
	st.findIndex = nextIndex
	st.findRevision++
	page, token, query := st.page, previewPageTokenLocked(st), st.findQuery
	previewMu.Unlock()
	if page != nil {
		go previewRunFind(s, token, page, query, nextIndex)
	}
	if s != nil {
		s.invalidate()
	}
}

func openPreviewFindIfFocused(s *chatState) bool {
	if s == nil || !previewPaneOpen(s) {
		return false
	}
	st := getPreviewState(s)
	if st == nil {
		return false
	}
	previewMu.Lock()
	focused := st.owner != nil && st.owner.focused
	previewMu.Unlock()
	if !focused {
		return false
	}
	return openPreviewFind(s, st)
}

// handlePreviewFindKey 在预览面板或 WebView 聚焦时处理查找快捷键（打开与 Esc 关闭）。
func handlePreviewFindKey(s *chatState, mods ui.Modifiers, key ui.Key) bool {
	if s == nil {
		return false
	}
	openKey := mods == previewFindOpenMods() && key == ui.KeyF
	escKey := mods == 0 && key == ui.KeyEscape
	if !openKey && !escKey {
		return false
	}
	st := getPreviewState(s)
	if st == nil {
		return false
	}
	if openKey {
		return openPreviewFind(s, st)
	}
	previewMu.Lock()
	open := st.findOpen
	previewMu.Unlock()
	if !open {
		return false
	}
	closePreviewFind(s, st)
	return true
}

func renderPreviewFindBar(c *ui.Context, s *chatState, st *browserTab, snap previewSnapshot) {
	if !snap.findOpen || !previewSnapshotCanSearch(snap) {
		return
	}
	query := snap.findQuery
	ui.Row(c.Key("preview-find-bar")).
		FillWidth().
		Height(previewToolbarHeight).
		Padding(0, Space2).
		Gap(Space1).
		Shrink(0).
		AlignItems(ui.Center).
		Background(ThemeSurfaceMain(c)).
		BorderWidth(0, 0, Hairline, 0).
		BorderColor(ThemeHairline(c)).
		Transition(motionCollapse(c)).
		Children(func() {
			ui.Icon(c, IconSearch()).
				Size(12, 12).
				TextColor(ThemeSecondaryText(c)).
				Shrink(0)
			in := ui.TextInput(c.Key(fmt.Sprintf("preview-find-input-%p-%d", st.owner, st.tabID)), &query).
				Label(locale.T("sidePreviewFindInPage")).
				Placeholder(locale.T("sidePreviewFindInPage")).
				FontSize(uiFont(TypeFootnote)).
				TextColor(ThemePrimaryText(c)).
				PlaceholderColor(ThemeTertiaryText(c)).
				BorderWidth(0).
				Background(ui.Transparent).
				Padding(0).
				Grow(1).
				MinWidth(0).
				AutoFocus()
			if snap.findFocusPending {
				in.Focus()
				previewMu.Lock()
				if current := previewStateForTokenLocked(s, snap.token); current != nil {
					current.findFocusPending = false
				}
				previewMu.Unlock()
			}
			if in.Changed() && query != snap.findQuery {
				setPreviewFindQuery(s, st, query)
			}
			composing := in.Composing()
			in.OnTextKey(func(k ui.TextKey) bool {
				if composing {
					return false
				}
				switch k.Key {
				case ui.KeyEnter:
					stepPreviewFind(s, st, k.Mods&ui.Shift != 0)
					return true
				case ui.KeyEscape:
					closePreviewFind(s, st)
					return true
				}
				return false
			})
			if !composing && in.Shortcut(0, ui.KeyEscape) {
				closePreviewFind(s, st)
			}
			if counter := previewFindCounterText(snap.findQuery, snap.findIndex, snap.findTotal); counter != "" {
				ui.Text(c, counter).
					FontSize(uiFont(TypeFootnote)).
					TextColor(ThemeSecondaryText(c)).
					SingleLine().
					Shrink(0)
			}
			IconButton(c, IconButtonProps{
				Key:     "preview-find-prev-btn",
				Icon:    IconArrowUp(),
				Label:   locale.T("sidePreviewFindPrev"),
				Tooltip: locale.T("sidePreviewFindPrevTip", "keys", shortcutDisplay("⇧↩")),
				Size:    ControlSM,
				Variant: ButtonGhost,
				OnClick: func() {
					stepPreviewFind(s, st, true)
				},
			}).Shrink(0)
			IconButton(c, IconButtonProps{
				Key:     "preview-find-next-btn",
				Icon:    IconChevronDown(),
				Label:   locale.T("sidePreviewFindNext"),
				Tooltip: locale.T("sidePreviewFindNextTip", "keys", shortcutDisplay("↩")),
				Size:    ControlSM,
				Variant: ButtonGhost,
				OnClick: func() {
					stepPreviewFind(s, st, false)
				},
			}).Shrink(0)
			IconButton(c, IconButtonProps{
				Key:     "preview-find-close-btn",
				Icon:    IconX(),
				Label:   locale.T("sidePreviewFindClose"),
				Tooltip: locale.T("sidePreviewFindCloseTip"),
				Size:    ControlSM,
				Variant: ButtonGhost,
				OnClick: func() {
					closePreviewFind(s, st)
				},
			}).Shrink(0)
		})
}
