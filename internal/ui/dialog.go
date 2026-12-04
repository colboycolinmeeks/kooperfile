package ui

import (
	"strings"
	"unicode"

	"github.com/gdamore/tcell/v2"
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

// lineAsk shows a question on the bottom two lines and waits for one of
// keys (lower case). Enter gives def, Esc (or the right button) gives 0.
func (a *App) lineAsk(line1, line2, keys string, def rune) rune {
	pop := a.push(func() {
		w, h := a.lay.w, a.lay.h
		a.hline(0, w-1, h-2, ' ', a.th.StatusKey)
		a.text(1, h-2, w-2, line1, a.th.StatusKey)
		a.hline(0, w-1, h-1, ' ', a.th.StatusKey)
		a.text(1, h-1, w-2, line2, a.th.StatusKey)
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
			if b&tcell.Button1 != 0 && def != 0 {
				return def
			}
		}
	}
}

// yes asks a [Y]/n question; Enter means yes.
func (a *App) yes(line1, line2 string) bool {
	return a.lineAsk(line1, line2, "yn", 'y') == 'y'
}

// lineMsg shows a message on the bottom lines until a key is pressed.
func (a *App) lineMsg(line1, line2 string) {
	a.lineAsk(line1, line2, "", ' ')
}

// errorBox reports a failure on the bottom lines until a key is pressed.
func (a *App) errorBox(title string, lines ...string) {
	msg := "ERROR: " + title
	if len(lines) > 0 {
		msg += ": " + lines[0]
	}
	rest := strings.Join(append(append([]string{}, lines[min(1, len(lines)):]...), "Press any key."), "  ")
	a.lineMsg(msg, rest)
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
