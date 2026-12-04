package ui

import (
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/uniseg"
)

// Double-line box characters, as Stereo Shell used throughout.
const (
	bH  = '═'
	bV  = '║'
	bTL = '╔'
	bTR = '╗'
	bBL = '╚'
	bBR = '╝'
	bTT = '╦' // tee pointing down
	bBT = '╩' // tee pointing up
	bLT = '╠'
	bRT = '╣'
	bX  = '╬'
)

// set writes one cell at page coordinates (offset into the terminal).
func (a *App) set(x, y int, r rune, st tcell.Style) {
	if x < 0 || y < 0 || x >= a.lay.w || y >= a.lay.h {
		return
	}
	a.scr.SetContent(a.lay.ox+x, a.lay.oy+y, r, nil, st)
}

// text writes s from (x,y), clipped to max cells, and returns the cells used.
func (a *App) text(x, y, max int, s string, st tcell.Style) int {
	used := 0
	g := uniseg.NewGraphemes(s)
	for g.Next() && used < max {
		rs := g.Runes()
		w := g.Width()
		if w < 1 {
			continue
		}
		if used+w > max {
			break
		}
		if x+used >= 0 && x+used < a.lay.w && y >= 0 && y < a.lay.h {
			a.scr.SetContent(a.lay.ox+x+used, a.lay.oy+y, rs[0], rs[1:], st)
			for i := 1; i < w; i++ {
				a.scr.SetContent(a.lay.ox+x+used+i, a.lay.oy+y, 0, nil, st)
			}
		}
		used += w
	}
	return used
}

// fill paints a rectangle with r.
func (a *App) fill(x, y, w, h int, r rune, st tcell.Style) {
	for j := y; j < y+h; j++ {
		for i := x; i < x+w; i++ {
			a.set(i, j, r, st)
		}
	}
}

// hline draws a horizontal run of r.
func (a *App) hline(x1, x2, y int, r rune, st tcell.Style) {
	for x := x1; x <= x2; x++ {
		a.set(x, y, r, st)
	}
}

// box draws a double-line frame.
func (a *App) box(x, y, w, h int, st tcell.Style) {
	a.hline(x+1, x+w-2, y, bH, st)
	a.hline(x+1, x+w-2, y+h-1, bH, st)
	for j := y + 1; j < y+h-1; j++ {
		a.set(x, j, bV, st)
		a.set(x+w-1, j, bV, st)
	}
	a.set(x, y, bTL, st)
	a.set(x+w-1, y, bTR, st)
	a.set(x, y+h-1, bBL, st)
	a.set(x+w-1, y+h-1, bBR, st)
}

// centre writes s centred between x1 and x2 inclusive.
func (a *App) centre(x1, x2, y int, s string, st tcell.Style) {
	w := x2 - x1 + 1
	sw := width(s)
	if sw > w {
		s = clip(s, w)
		sw = width(s)
	}
	a.text(x1+(w-sw)/2, y, w, s, st)
}

// width is the number of terminal cells s occupies.
func width(s string) int { return uniseg.StringWidth(s) }

// clip shortens s to at most w cells, marking the cut with "~" as DOS did.
func clip(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if width(s) <= w {
		return s
	}
	var b strings.Builder
	used := 0
	g := uniseg.NewGraphemes(s)
	for g.Next() {
		gw := g.Width()
		if used+gw > w-1 {
			break
		}
		b.WriteString(g.Str())
		used += gw
	}
	b.WriteByte('~')
	return b.String()
}

// clipLeft shortens a path from the left: "…/deeply/nested/dir".
func clipLeft(s string, w int) string {
	if width(s) <= w {
		return s
	}
	rs := []rune(s)
	for len(rs) > 0 && width(string(rs))+1 > w {
		rs = rs[1:]
	}
	return "…" + string(rs)
}

// pad left-aligns s in a field of w cells, clipping when too long.
func pad(s string, w int) string {
	s = clip(s, w)
	if n := w - width(s); n > 0 {
		s += strings.Repeat(" ", n)
	}
	return s
}

// padLeft right-aligns s in a field of w cells.
func padLeft(s string, w int) string {
	s = clip(s, w)
	if n := w - width(s); n > 0 {
		s = strings.Repeat(" ", n) + s
	}
	return s
}
