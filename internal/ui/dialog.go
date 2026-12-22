package ui

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/gdamore/tcell/v2"

	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

// mouseClick turns a mouse event into a press of a button, or 0 when it is
// only a move or a release.
func (a *App) mouseClick(ev *tcell.EventMouse) tcell.ButtonMask {
	b := ev.Buttons() & (tcell.Button1 | tcell.Button2 | tcell.Button3)
	pressed := b &^ a.lastBtn
	a.lastBtn = b
	return pressed
}

// mousePos returns the event position in page coordinates.
func (a *App) mousePos(ev *tcell.EventMouse) (int, int) {
	x, y := ev.Position()
	return x - a.lay.ox, y - a.lay.oy
}

// choiceAt returns the letter of the choice under column x of a line such
// as "[Y]es  [N]o", or 0. Two spaces end a choice.
func choiceAt(choices string, x int) rune {
	col := 0
	for _, c := range strings.SplitAfter(choices, "  ") {
		w := width(c)
		if x >= col && x < col+width(strings.TrimRight(c, " ")) {
			if r := []rune(c); len(r) > 2 && r[0] == '[' && r[2] == ']' {
				return unicode.ToLower(r[1])
			}
			return 0
		}
		col += w
	}
	return 0
}

// lineAsk shows a question on the bottom two lines, with the choices and
// then some detail under it, and waits for one of keys (lower case). A
// choice written "[Y]es" can be clicked; a click anywhere else does
// nothing. Enter gives def, Esc (or the right button) gives 0. Without
// keys any key or click will do.
func (a *App) lineAsk(question, choices, detail, keys string, def rune) rune {
	line2 := detail
	if choices != "" {
		line2 = choices + "   " + detail
	}
	pop := a.push(func() {
		w, h := a.lay.w, a.lay.h
		a.hline(0, w-1, h-2, ' ', a.th.StatusKey)
		a.text(1, h-2, w-2, clip(question, w-2), a.th.StatusKey)
		a.hline(0, w-1, h-1, ' ', a.th.StatusKey)
		a.text(1, h-1, w-2, clip(line2, w-2), a.th.StatusKey)
	})
	defer pop()
	for {
		a.redraw()
		switch ev := a.next().(type) {
		case *tcell.EventKey:
			switch ev.Key() {
			case tcell.KeyEscape:
				return 0
			case tcell.KeyEnter:
				if def != 0 {
					return def
				}
			case tcell.KeyRune:
				r := unicode.ToLower(ev.Rune())
				if keys == "" || strings.ContainsRune(keys, r) {
					return r
				}
			default:
				if keys == "" {
					return ' '
				}
			}
		case *tcell.EventMouse:
			b := a.mouseClick(ev)
			if b&tcell.Button2 != 0 {
				return 0
			}
			if b&tcell.Button1 == 0 {
				continue
			}
			if keys == "" {
				return def
			}
			if x, y := a.mousePos(ev); y == a.lay.h-1 {
				if r := choiceAt(choices, x-1); r != 0 && strings.ContainsRune(keys, r) {
					return r
				}
			}
		}
	}
}

// yes asks a harmless question; Enter means yes.
func (a *App) yes(question, detail string) bool {
	return a.lineAsk(question, "[Y]es  [N]o  (Enter = yes)", detail, "yn", 'y') == 'y'
}

// confirm asks before something is replaced or deleted; Enter means no.
func (a *App) confirm(question, detail string) bool {
	return a.lineAsk(question, "[Y]es  [N]o  (Enter = no)", detail, "yn", 'n') == 'y'
}

// replaceOK asks before any of paths is replaced. It is true when none of
// them exists or the user agrees.
func (a *App) replaceOK(paths ...string) bool {
	var found []string
	for _, p := range paths {
		if fsys.Exists(p) {
			found = append(found, p)
		}
	}
	switch len(found) {
	case 0:
		return true
	case 1:
		return a.confirm(clip(filepath.Base(found[0]), a.lay.w-24)+" exists. Replace it?", found[0])
	}
	return a.confirm(fmt.Sprintf("%d of the files to write exist. Replace them?", len(found)), found[0]+", ...")
}

// lineMsg shows a message on the bottom lines until a key is pressed.
func (a *App) lineMsg(line1, line2 string) {
	a.lineAsk(line1, "", line2, "", ' ')
}

// errorBox reports a failure: on the bottom lines until a key is pressed
// when it fits there, else in a list that can be scrolled.
func (a *App) errorBox(title string, lines ...string) {
	var errs []string
	for _, l := range lines { // joined errors have a line each
		errs = append(errs, strings.Split(strings.TrimSpace(l), "\n")...)
	}
	msg := "ERROR: " + title
	if len(errs) > 0 {
		msg += ": " + errs[0]
	}
	if len(errs) <= 1 && width(msg) <= a.lay.w-2 {
		a.lineMsg(msg, "Press any key.")
		return
	}
	w := min(100, a.lay.w-6)
	var items []string
	for _, e := range errs {
		for i, l := range wrapText(e, w-2) {
			mark := "• "
			if i > 0 {
				mark = "  "
			}
			items = append(items, mark+l)
		}
	}
	if len(errs) > 1 {
		title = fmt.Sprintf("%s (%d)", title, len(errs))
	}
	a.runList(&listBox{title: "ERROR: " + title, items: items, width: 50, footer: "↑↓ scroll   Esc close"})
}

// wrapText breaks s into lines of at most w cells, at spaces where it can;
// a long path is cut wherever the line ends, so all of it can be read.
func wrapText(s string, w int) []string {
	w = max(w, 2)
	var out []string
	line := ""
	for _, word := range strings.Fields(s) {
		if line != "" && width(line)+1+width(word) <= w {
			line += " " + word
			continue
		}
		if line != "" {
			out = append(out, line)
		}
		line = ""
		for _, r := range word {
			if width(line+string(r)) > w {
				out = append(out, line)
				line = ""
			}
			line += string(r)
		}
	}
	return append(out, line)
}

// dialogBox draws a framed box with lines of text and returns its frame.
func (a *App) dialogBox(title string, lines []string, minW int) (x, y, w, h int) {
	w = minW
	if n := width(title) + 6; n > w {
		w = n
	}
	for _, l := range lines {
		if n := width(l) + 4; n > w {
			w = n
		}
	}
	if w > a.lay.w-2 {
		w = a.lay.w - 2
	}
	h = len(lines) + 2
	x = (a.lay.w - w) / 2
	y = (a.lay.h-h)/2 - 1
	if y < 0 {
		y = 0
	}
	a.fill(x, y, w, h, ' ', a.th.Menu)
	a.box(x, y, w, h, a.th.MenuBor)
	if title != "" {
		a.centre(x+1, x+w-2, y, " "+title+" ", a.th.MenuTitle)
	}
	for i, l := range lines {
		a.text(x+2, y+1+i, w-4, l, a.th.Menu)
	}
	return
}

// info shows a box of information until a key is pressed.
func (a *App) info(title string, lines ...string) {
	pop := a.push(func() { a.dialogBox(title, append(lines, "", "Press any key."), 30) })
	defer pop()
	for {
		a.redraw()
		switch ev := a.next().(type) {
		case *tcell.EventKey:
			return
		case *tcell.EventMouse:
			if a.mouseClick(ev) != 0 {
				return
			}
		}
	}
}
