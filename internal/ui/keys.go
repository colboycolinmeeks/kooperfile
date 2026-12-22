package ui

import (
	"time"
	"unicode"

	"github.com/gdamore/tcell/v2"
)

// handleMain dispatches an event on the main screen.
func (a *App) handleMain(ev tcell.Event) {
	switch ev := ev.(type) {
	case *tcell.EventKey:
		a.handleKey(ev)
	case *tcell.EventMouse:
		a.handleMouse(ev)
	}
}

// key is a key press reduced to what the keymap looks at.
type key struct {
	k     tcell.Key
	r     rune // lower case, for KeyRune
	shift bool
	ctrl  bool
	alt   bool
}

func keyOf(ev *tcell.EventKey) key {
	m := ev.Modifiers()
	k := key{k: ev.Key(), shift: m&tcell.ModShift != 0, ctrl: m&tcell.ModCtrl != 0, alt: m&tcell.ModAlt != 0}
	// Many terminals send Shift+F1..F12 as F13..F24.
	if k.k >= tcell.KeyF13 && k.k <= tcell.KeyF24 {
		k.k -= 12
		k.shift = true
	}
	if k.k == tcell.KeyRune {
		k.r = unicode.ToLower(ev.Rune())
		k.shift = k.shift || unicode.IsUpper(ev.Rune())
	}
	return k
}

// searching reports whether the quick search is open.
func (a *App) searching() bool {
	if a.finding && time.Since(a.findTime) > 4*time.Second {
		a.finding = false
	}
	return a.finding
}

// handleKey is the main keymap: FreeCommander's default shortcuts, within
// what a terminal can send.
// TERM-COMPAT: a terminal cannot send Ctrl+H, Ctrl+I, Ctrl+M (they are
// Backspace, Tab and Enter), Ctrl+digits or Shift+Ctrl+letters, so those
// FreeCommander shortcuts are reached through the menus (Esc) instead.
// TERM-COMPAT: macOS keeps Ctrl+F2..F8 for itself (moving the keyboard
// focus) unless that is turned off in System Settings, so Ctrl+F3..F6 may
// never arrive; Ctrl+O opens the same sort orders as a menu.
func (a *App) handleKey(ev *tcell.EventKey) {
	k := keyOf(ev)
	if a.searching() && a.searchKey(ev, k) {
		return
	}
	switch {
	// Function keys.
	case k.k == tcell.KeyF1 && k.shift:
		a.do("viewpopup")
	case k.k == tcell.KeyF1 && k.alt:
		a.do("leftdrive")
	case k.k == tcell.KeyF1:
		a.do("help")
	case k.k == tcell.KeyF2 && k.alt:
		a.do("rightdrive")
	case k.k == tcell.KeyF2:
		a.do("rename")
	case k.k == tcell.KeyF3 && k.ctrl:
		a.do("sortname")
	case k.k == tcell.KeyF3:
		a.do("view")
	case k.k == tcell.KeyF4 && k.alt:
		a.do("exit")
	case k.k == tcell.KeyF4 && k.ctrl:
		a.do("sortext")
	case k.k == tcell.KeyF4 && k.shift:
		a.do("newfile")
	case k.k == tcell.KeyF4:
		a.do("edit")
	case k.k == tcell.KeyF5 && k.alt:
		a.do("pack")
	case k.k == tcell.KeyF5 && k.ctrl:
		a.do("sortdate")
	case k.k == tcell.KeyF5 && k.shift:
		a.do("copy")
	case k.k == tcell.KeyF5:
		a.do("copydlg")
	case k.k == tcell.KeyF6 && k.alt:
		a.do("unpack")
	case k.k == tcell.KeyF6 && k.ctrl:
		a.do("sortsize")
	case k.k == tcell.KeyF6 && k.shift:
		a.do("move")
	case k.k == tcell.KeyF6:
		a.do("movedlg")
	case k.k == tcell.KeyF7 && k.alt:
		a.do("search")
	case k.k == tcell.KeyF7 && k.shift:
		a.do("tree")
	case k.k == tcell.KeyF7:
		a.do("newfolder")
	case k.k == tcell.KeyF8 && k.shift:
		a.do("delperm")
	case k.k == tcell.KeyF8:
		a.do("delete")
	case k.k == tcell.KeyF9 && k.alt:
		a.do("dirsizes")
	case k.k == tcell.KeyF9 && k.ctrl:
		a.do("dirsize")
	case k.k == tcell.KeyF9:
		a.do("toggleview")
	case k.k == tcell.KeyF10 && k.shift:
		a.do("context")
	case k.k == tcell.KeyF10:
		a.do("dual")
	case k.k == tcell.KeyF11:
		a.do("full")
	case k.k == tcell.KeyF12:
		a.do("settings")

	// Alt + letters, digits and arrows.
	case k.alt && k.k == tcell.KeyRune:
		a.altRune(k)
	case k.alt && k.k == tcell.KeyUp:
		a.do("favpopup")
	case k.alt && k.k == tcell.KeyDown:
		a.do("history")
	case k.alt && k.k == tcell.KeyLeft:
		a.do("back")
	case k.alt && k.k == tcell.KeyRight:
		a.do("forward")
	case k.alt && k.k == tcell.KeyEnter:
		a.do("properties")
	case k.alt && k.k == tcell.KeyInsert && k.ctrl:
		a.do("clipdir")
	case k.alt && k.k == tcell.KeyInsert && k.shift:
		a.do("clipname")
	case k.alt && k.k == tcell.KeyInsert:
		a.do("clippath")

	// Delete.
	case k.k == tcell.KeyDelete && k.shift && k.ctrl:
		a.do("wipe")
	case k.k == tcell.KeyDelete && k.shift:
		a.do("delperm")
	case k.k == tcell.KeyDelete:
		a.do("delete")

	// Control keys.
	case k.k == tcell.KeyCtrlA:
		a.do("selectall")
	case k.k == tcell.KeyCtrlB:
		a.do("plain")
	case k.k == tcell.KeyCtrlC:
		a.do("copyclip")
	case k.k == tcell.KeyCtrlD:
		a.do("shell")
	case k.k == tcell.KeyCtrlE:
		a.do("same")
	case k.k == tcell.KeyCtrlF:
		a.do("search")
	case k.k == tcell.KeyCtrlK:
		a.do("checksums")
	case k.k == tcell.KeyCtrlL:
		a.scr.Sync()
	case k.k == tcell.KeyCtrlO:
		a.do("sortmenu")
	case k.k == tcell.KeyCtrlQ:
		a.do("quickview")
	case k.k == tcell.KeyCtrlR:
		a.do("refresh")
	case k.k == tcell.KeyCtrlS:
		a.do("onlysel")
	case k.k == tcell.KeyCtrlU:
		a.do("swap")
	case k.k == tcell.KeyCtrlV:
		a.do("paste")
	case k.k == tcell.KeyCtrlX:
		a.do("cut")
	case k.k == tcell.KeyCtrlY:
		a.do("quickfilter")
	case k.k == tcell.KeyCtrlZ:
		a.do("undo")
	case k.k == tcell.KeyCtrlSpace:
		a.do("run")
	case k.k == tcell.KeyCtrlBackslash, k.k == tcell.KeyHome && k.ctrl:
		a.do("root")
	case k.k == tcell.KeyPgUp && k.ctrl:
		a.do("up")
	case k.k == tcell.KeyPgDn && k.ctrl:
		a.do("openarchive")

	// Moving and selecting.
	case k.k == tcell.KeyEscape:
		a.menuBar(0)
	case k.k == tcell.KeyTab, k.k == tcell.KeyBacktab:
		a.hookSide(1 - a.hook)
	case k.k == tcell.KeyLeft:
		a.cursorLeft()
	case k.k == tcell.KeyRight:
		a.cursorRight()
	case k.k == tcell.KeyUp && k.shift:
		a.markMove(-1)
	case k.k == tcell.KeyDown && k.shift:
		a.markMove(1)
	case k.k == tcell.KeyUp:
		a.moveCursor(-1)
	case k.k == tcell.KeyDown:
		a.moveCursor(1)
	case k.k == tcell.KeyPgUp:
		a.moveCursor(-(a.listRows() - 1))
	case k.k == tcell.KeyPgDn:
		a.moveCursor(a.listRows() - 1)
	case k.k == tcell.KeyHome:
		a.moveCursor(-1 << 30)
	case k.k == tcell.KeyEnd:
		a.moveCursor(1 << 30)
	case k.k == tcell.KeyEnter && k.shift:
		a.do("attributes")
	case k.k == tcell.KeyEnter:
		a.do("open")
	case k.k == tcell.KeyBackspace, k.k == tcell.KeyBackspace2:
		a.do("up")
	case k.k == tcell.KeyInsert:
		a.toggleMark(false)
	case k.k == tcell.KeyRune:
		a.plainRune(ev.Rune())
	}
}

// altRune handles Alt+letter and Alt+digit.
func (a *App) altRune(k key) {
	switch k.r {
	case 'a':
		a.do("attributes")
	case 'c':
		a.do("comment")
	case 'f':
		a.do("favpopup")
	case 'g':
		a.do("goto")
	case 'm':
		a.do("multirename")
	case 'p':
		a.do("permissions")
	case 'q', 'x':
		a.do("exit")
	case 's':
		a.do("sync")
	case 't':
		a.do("tree")
	case 'v':
		if k.ctrl {
			a.do("comparefiles")
		} else {
			a.do("compare")
		}
	case 'y':
		a.do("setfilter")
	case '+', '=':
		a.do("selext")
	case '-':
		a.do("unselext")
	default:
		// Alt+1..Alt+0: favorite tools.
		// TERM-COMPAT: FreeCommander uses Ctrl+1..0 for favorite folders
		// and Alt+1..0 for favorite tools; terminals cannot send Ctrl+digit,
		// so favorite folders are under Alt+Up / Alt+F.
		if k.r >= '0' && k.r <= '9' {
			i := int(k.r-'1') % 10
			if k.r == '0' {
				i = 9
			}
			if i < len(a.cfg.UserFuncs) {
				a.runTool(a.cfg.UserFuncs[i])
			} else {
				a.flash("No favorite tool on Alt+" + string(k.r) + " (Tools > Define favorite tools)")
			}
		}
	}
}

// plainRune handles printable keys: selection shortcuts, then quick search.
func (a *App) plainRune(r rune) {
	switch r {
	case ' ':
		a.toggleMark(true)
	case '+':
		a.do("selgroup")
	case '-':
		a.do("unselgroup")
	case '*':
		a.do("invert")
	default:
		if unicode.IsPrint(r) {
			a.quickFind(r)
		}
	}
}

// searchKey handles a key while the quick search is open. It returns
// false when the key ends the search and should be handled as usual.
func (a *App) searchKey(ev *tcell.EventKey, k key) bool {
	switch {
	case k.k == tcell.KeyEscape:
		a.finding = false
		return true
	case k.k == tcell.KeyBackspace, k.k == tcell.KeyBackspace2:
		r := []rune(a.findBuf)
		if len(r) <= 1 {
			a.finding = false
		} else {
			a.findBuf = string(r[:len(r)-1])
			a.findTime = time.Now()
		}
		return true
	case k.k == tcell.KeyUp && !k.shift:
		a.findTime = time.Now()
		a.findMatch(-1)
		return true
	case k.k == tcell.KeyDown && !k.shift:
		a.findTime = time.Now()
		a.findMatch(1)
		return true
	case k.k == tcell.KeyRune && k.r == ' ':
		// Space always selects: type a few letters, then mark the file
		// found. It ends the search rather than extending it.
		a.finding = false
		return false
	case k.k == tcell.KeyRune && !k.alt && unicode.IsPrint(ev.Rune()):
		a.quickFind(ev.Rune())
		return true
	}
	a.finding = false
	return false
}

// hookSide makes side s the active one, with the cursor in its file window.
func (a *App) hookSide(s int) {
	a.hook = s
	a.foc = focusFiles
}

// cursorLeft and cursorRight walk the three windows: left files, the
// centre folder window, right files. Crossing the centre re-hooks it.
// In one panel mode they only move between the files and the folders.
func (a *App) cursorLeft() {
	switch {
	case a.single && a.hook == 1 && a.foc == focusFiles:
		a.foc = focusDirs
	case a.single && a.hook == 0 && a.foc == focusDirs:
		a.foc = focusFiles
	case a.single:
	case a.hook == 1 && a.foc == focusFiles:
		a.foc = focusDirs
	case a.hook == 1 && a.foc == focusDirs:
		a.hookSide(0)
	case a.hook == 0 && a.foc == focusDirs:
		a.foc = focusFiles
	}
}

func (a *App) cursorRight() {
	switch {
	case a.single && a.hook == 0 && a.foc == focusFiles:
		a.foc = focusDirs
	case a.single && a.hook == 1 && a.foc == focusDirs:
		a.foc = focusFiles
	case a.single:
	case a.hook == 0 && a.foc == focusFiles:
		a.foc = focusDirs
	case a.hook == 0 && a.foc == focusDirs:
		a.hookSide(1)
	case a.hook == 1 && a.foc == focusDirs:
		a.foc = focusFiles
	}
}

func (a *App) moveCursor(d int) {
	p := a.cur()
	if a.foc == focusDirs {
		p.dcur = clampInt(p.dcur+d, 0, len(p.Dirs)-1)
	} else {
		p.fcur = clampInt(p.fcur+d, 0, len(p.Files)-1)
	}
}

// markMove is Shift+Up / Shift+Down: mark the item and move on.
func (a *App) markMove(d int) {
	p := a.cur()
	if a.foc == focusDirs {
		if e, ok := p.curDir(); ok {
			p.mark(e.Name, !p.Marked[e.Name])
		}
	} else if e, ok := p.curFile(); ok {
		p.mark(e.Name, !p.Marked[e.Name])
	}
	a.moveCursor(d)
}

// ---------------------------------------------------------------- mouse

// handleMouse: left click moves the cursor (double click opens), the
// middle button marks, the right button opens the context menu and the
// wheel scrolls. A click on the status line opens that menu, and on the
// function key bar presses the key.
func (a *App) handleMouse(ev *tcell.EventMouse) {
	x, y := a.mousePos(ev)
	switch ev.Buttons() {
	case tcell.WheelUp:
		a.moveCursor(-1)
		return
	case tcell.WheelDown:
		a.moveCursor(1)
		return
	}
	b := a.mouseClick(ev)
	switch {
	case b&tcell.Button1 != 0:
		a.leftClick(x, y)
	case b&tcell.Button2 != 0:
		if a.pointAt(x, y) {
			a.contextMenuAt(x, y+1)
		}
	case b&tcell.Button3 != 0:
		if a.pointAt(x, y) {
			a.toggleMark(false)
		}
	}
}

// pointAt moves the cursor to the item at (x, y), hooking its side. It
// reports whether there is an item there.
func (a *App) pointAt(x, y int) bool {
	rows := a.listRows()
	if y < 3 || y >= 3+rows {
		return false
	}
	row := y - 3
	if cx0, cx1 := a.centreInner(); x >= cx0 && x <= cx1 {
		p := a.cur()
		a.foc = focusDirs
		i := p.dtop + row
		if i >= len(p.Dirs) {
			return false
		}
		p.dcur = i
		return true
	}
	for s := 0; s < 2; s++ {
		fx0, fx1 := a.sideFrame(s)
		if fx0 < 0 || x <= fx0 || x >= fx1 {
			continue
		}
		if a.quickView && s != a.hook {
			return false
		}
		p := a.panels[s]
		a.hookSide(s)
		i := p.ftop + row
		if i >= len(p.Files) {
			return false
		}
		p.fcur = i
		return true
	}
	return false
}

func (a *App) leftClick(x, y int) {
	now := time.Now()
	double := now.Sub(a.lastClk) < 400*time.Millisecond && x == a.clkX && y == a.clkY
	a.lastClk, a.clkX, a.clkY = now, x, y
	h := a.lay.h
	switch {
	case y == h-1: // function key bar
		for k := 1; k <= 10; k++ {
			if x0, x1 := a.fkeySlot(k); x >= x0 && x <= x1 {
				a.handleKey(tcell.NewEventKey(tcell.KeyF1+tcell.Key(k-1), 0, 0))
				return
			}
		}
	case y == h-2: // menu bar
		if i := a.menuAt(x); i >= 0 {
			a.menuBar(i)
		}
	case y >= 3 && y < 3+a.listRows():
		p := a.cur()
		wasDirs, oldD, oldF, oldHook := a.foc == focusDirs, p.dcur, p.fcur, a.hook
		if !a.pointAt(x, y) {
			return
		}
		p = a.cur()
		again := a.hook == oldHook && (a.foc == focusDirs) == wasDirs &&
			(a.foc == focusDirs && p.dcur == oldD || a.foc == focusFiles && p.fcur == oldF)
		if double && again {
			a.do("open")
		}
	default:
		// A click anywhere else on a side hooks it.
		for s := 0; s < 2; s++ {
			if fx0, fx1 := a.sideFrame(s); fx0 >= 0 && x >= fx0 && x <= fx1 && y < h-2 {
				a.hookSide(s)
			}
		}
	}
}
