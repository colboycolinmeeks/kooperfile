package ui

import (
	"strings"
	"unicode"

	"github.com/gdamore/tcell/v2"
)

// mItem is one line of a pull-down or context menu. The letter after '&'
// in text is its hot key.
type mItem struct {
	text  string
	keys  string // shortcut shown on the right
	do    func()
	sub   func() []mItem
	check func() bool
	off   func() bool
	sep   bool
}

func sep() mItem { return mItem{sep: true} }

func (it mItem) disabled() bool { return it.sep || (it.off != nil && it.off()) }

// hot returns the hot letter of a menu text and the text without '&'.
func hot(s string) (rune, string) {
	i := strings.IndexByte(s, '&')
	if i < 0 || i == len(s)-1 {
		r := []rune(s)
		if len(r) == 0 {
			return 0, s
		}
		return unicode.ToLower(r[0]), s
	}
	r := []rune(s[i+1:])
	return unicode.ToLower(r[0]), s[:i] + s[i+1:]
}

// menu results.
const (
	mRan   = iota // an item ran
	mClose        // closed with Esc / click outside
	mLeft         // Left pressed on a top-level pull-down
	mRight        // Right pressed on a top-level pull-down
)

// popup shows a menu with its top-left corner at (x, y), moved so it fits
// on the page; when up is set y is the row just below the menu's bottom
// edge (pull-downs open upwards from the status line).
func (a *App) popup(x, y int, items []mItem, up bool) int {
	w := 0
	kw := 0
	for _, it := range items {
		_, t := hot(it.text)
		w = max(w, width(t))
		kw = max(kw, width(it.keys))
	}
	w += 6 // border, check column, padding
	if kw > 0 {
		w += kw + 2
	}
	if hasSub(items) {
		w += 2
	}
	h := len(items) + 2
	w = min(w, a.lay.w)
	h = min(h, a.lay.h-2) // the menu bar and function keys stay visible
	if up {
		y -= h
	}
	x = clampInt(x, 0, a.lay.w-w)
	y = clampInt(y, 0, a.lay.h-h-2)
	rows := h - 2
	top := 0 // first item shown, when the menu is taller than the screen
	sel := -1
	move := func(d int) {
		for i := 0; i < len(items); i++ {
			sel = (sel + d + len(items)) % len(items)
			if !items[sel].disabled() {
				return
			}
		}
	}
	move(1)
	pop := a.push(func() {
		top = scroll(max(sel, 0), top, rows)
		a.drawPopup(x, y, w, h, kw, items, sel, top)
	})
	defer pop()
	run := func(i int) int {
		it := items[i]
		if it.disabled() {
			return -1
		}
		if it.sub != nil {
			r := a.popup(x+w-2, y+1+i-top, it.sub(), false)
			if r == mRan {
				return mRan
			}
			return -1
		}
		pop()
		if it.do != nil {
			it.do()
		}
		return mRan
	}
	for {
		a.redraw()
		switch ev := a.next().(type) {
		case *tcell.EventKey:
			switch ev.Key() {
			case tcell.KeyEscape:
				return mClose
			case tcell.KeyUp:
				move(-1)
			case tcell.KeyDown, tcell.KeyTab:
				move(1)
			case tcell.KeyHome:
				sel = -1
				move(1)
			case tcell.KeyEnd:
				sel = 0
				move(-1)
			case tcell.KeyLeft:
				return mLeft
			case tcell.KeyRight:
				if sel >= 0 && items[sel].sub != nil && !items[sel].disabled() {
					if r := run(sel); r == mRan {
						return mRan
					}
					continue
				}
				return mRight
			case tcell.KeyEnter:
				if sel >= 0 {
					if r := run(sel); r == mRan {
						return mRan
					}
				}
			case tcell.KeyRune:
				r := unicode.ToLower(ev.Rune())
				for i, it := range items {
					if h, _ := hot(it.text); h == r && !it.disabled() {
						sel = i
						if res := run(i); res == mRan {
							return mRan
						}
						break
					}
				}
			}
		case *tcell.EventMouse:
			switch ev.Buttons() {
			case tcell.WheelUp:
				move(-1)
				continue
			case tcell.WheelDown:
				move(1)
				continue
			}
			mx, my := a.mousePos(ev)
			inside := mx >= x && mx < x+w && my > y && my < y+h-1
			if ev.Buttons() == tcell.ButtonNone && inside {
				if i := top + my - y - 1; i < len(items) && !items[i].disabled() {
					sel = i
				}
			}
			b := a.mouseClick(ev)
			if b&tcell.Button2 != 0 {
				return mClose
			}
			if b&tcell.Button1 != 0 {
				if !inside {
					return mClose
				}
				if top+my-y-1 >= len(items) {
					continue
				}
				sel = top + my - y - 1
				if r := run(sel); r == mRan {
					return mRan
				}
			}
		}
	}
}

func hasSub(items []mItem) bool {
	for _, it := range items {
		if it.sub != nil {
			return true
		}
	}
	return false
}

func (a *App) drawPopup(x, y, w, h, kw int, items []mItem, sel, top int) {
	a.fill(x, y, w, h, ' ', a.th.Menu)
	a.box(x, y, w, h, a.th.MenuBor)
	if top > 0 {
		a.set(x+w-2, y, '▲', a.th.MenuBor)
	}
	if top+h-2 < len(items) {
		a.set(x+w-2, y+h-1, '▼', a.th.MenuBor)
	}
	for i, it := range items {
		if i < top {
			continue
		}
		ly := y + 1 + i - top
		if ly >= y+h-1 {
			break
		}
		if it.sep {
			a.hline(x+1, x+w-2, ly, '─', a.th.MenuBor)
			a.set(x, ly, '╟', a.th.MenuBor)
			a.set(x+w-1, ly, '╢', a.th.MenuBor)
			continue
		}
		st, hs := a.th.Menu, a.th.MenuHot
		switch {
		case it.disabled():
			st, hs = a.th.MenuOff, a.th.MenuOff
		case i == sel:
			st, hs = a.th.MenuSel, a.th.MenuSelHt
		}
		a.hline(x+1, x+w-2, ly, ' ', st)
		if it.check != nil && it.check() {
			a.set(x+1, ly, '√', st)
		}
		h, t := hot(it.text)
		a.text(x+3, ly, w-5-kw, t, st)
		// Highlight the hot letter.
		if h != 0 {
			col := 0
			for _, r := range t {
				if unicode.ToLower(r) == h {
					a.set(x+3+col, ly, r, hs)
					break
				}
				col += width(string(r))
			}
		}
		if it.keys != "" {
			a.text(x+w-2-kw-boolInt(hasSub(items))*2, ly, kw, padLeft(it.keys, kw), st)
		}
		if it.sub != nil {
			a.set(x+w-3, ly, '►', st)
		}
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ---------------------------------------------------------------- menu bar

// barMenu is one title of the menu bar on the status line.
type barMenu struct {
	title string
	items func() []mItem
}

// menuTitles lays out the menu bar: each title's column range.
func (a *App) menuTitles() []struct{ x0, x1 int } {
	var out []struct{ x0, x1 int }
	x := 1
	for _, m := range a.bar {
		_, t := hot(m.title)
		out = append(out, struct{ x0, x1 int }{x, x + width(t) + 1})
		x += width(t) + 2
	}
	return out
}

// drawMenuBar paints the titles on the status line; i is the open one.
func (a *App) drawMenuBar(open int) {
	y := a.lay.h - 2
	cols := a.menuTitles()
	for i, m := range a.bar {
		h, t := hot(m.title)
		st, hs := a.th.StatusKey, a.th.StatusApp
		if i == open {
			st, hs = a.th.MenuSel, a.th.MenuSelHt
		}
		a.text(cols[i].x0, y, cols[i].x1-cols[i].x0+1, " "+t+" ", st)
		col := 0
		for _, r := range t {
			if unicode.ToLower(r) == h {
				a.set(cols[i].x0+1+col, y, r, hs)
				break
			}
			col += width(string(r))
		}
	}
}

// menuBar opens pull-down i of the menu bar (Esc, or a click on a title).
// Left and Right move between the menus.
func (a *App) menuBar(i int) {
	if len(a.bar) == 0 {
		return
	}
	for {
		i = (i + len(a.bar)) % len(a.bar)
		open := i
		pop := a.push(func() { a.drawMenuBar(open) })
		cols := a.menuTitles()
		r := a.popup(cols[i].x0, a.lay.h-2, a.bar[i].items(), true)
		pop()
		switch r {
		case mLeft:
			i--
		case mRight:
			i++
		default:
			return
		}
	}
}

// menuAt returns the menu bar title under column x, or -1.
func (a *App) menuAt(x int) int {
	for i, c := range a.menuTitles() {
		if x >= c.x0 && x <= c.x1 {
			return i
		}
	}
	return -1
}
