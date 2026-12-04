package ui

import (
	"strings"
	"unicode"

	"github.com/gdamore/tcell/v2"
)

// editLine is a one-line text editor used by prompts and form fields.
type editLine struct {
	buf   []rune
	pos   int
	fresh bool // typing replaces a suggested value, as a selected field does
}

func newEdit(s string, fresh bool) *editLine {
	r := []rune(s)
	return &editLine{buf: r, pos: len(r), fresh: fresh && s != ""}
}

func (e *editLine) String() string { return string(e.buf) }

func (e *editLine) set(s string) {
	e.buf = []rune(s)
	e.pos = len(e.buf)
	e.fresh = false
}

func (e *editLine) insert(s string) {
	if e.fresh {
		e.buf, e.pos = nil, 0
		e.fresh = false
	}
	r := []rune(s)
	e.buf = append(e.buf[:e.pos], append(r, e.buf[e.pos:]...)...)
	e.pos += len(r)
}

// key edits the line. It reports whether ev was an editing key and
// whether the text changed.
func (e *editLine) key(ev *tcell.EventKey) (handled, changed bool) {
	old := string(e.buf)
	ctrl := ev.Modifiers()&tcell.ModCtrl != 0
	switch ev.Key() {
	case tcell.KeyLeft:
		if ctrl {
			for e.pos > 0 && e.buf[e.pos-1] == ' ' {
				e.pos--
			}
			for e.pos > 0 && e.buf[e.pos-1] != ' ' {
				e.pos--
			}
		} else if e.pos > 0 {
			e.pos--
		}
	case tcell.KeyRight:
		if ctrl {
			for e.pos < len(e.buf) && e.buf[e.pos] != ' ' {
				e.pos++
			}
			for e.pos < len(e.buf) && e.buf[e.pos] == ' ' {
				e.pos++
			}
		} else if e.pos < len(e.buf) {
			e.pos++
		}
	case tcell.KeyHome, tcell.KeyCtrlA:
		e.pos = 0
	case tcell.KeyEnd, tcell.KeyCtrlE:
		e.pos = len(e.buf)
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if e.fresh {
			e.buf, e.pos = nil, 0
		} else if e.pos > 0 {
			e.buf = append(e.buf[:e.pos-1], e.buf[e.pos:]...)
			e.pos--
		}
	case tcell.KeyDelete:
		if e.fresh {
			e.buf, e.pos = nil, 0
		} else if e.pos < len(e.buf) {
			e.buf = append(e.buf[:e.pos], e.buf[e.pos+1:]...)
		}
	case tcell.KeyCtrlU:
		e.buf, e.pos = nil, 0
	case tcell.KeyCtrlK:
		e.buf = e.buf[:e.pos]
	case tcell.KeyCtrlW:
		i := e.pos
		for i > 0 && e.buf[i-1] == ' ' {
			i--
		}
		for i > 0 && e.buf[i-1] != ' ' {
			i--
		}
		e.buf = append(e.buf[:i], e.buf[e.pos:]...)
		e.pos = i
	case tcell.KeyRune:
		if ev.Modifiers()&tcell.ModAlt != 0 {
			return false, false
		}
		e.insert(string(ev.Rune()))
		return true, true
	default:
		return false, false
	}
	e.fresh = false
	return true, string(e.buf) != old
}

// view returns the visible part of the text in w cells and the cursor
// column within it.
func (e *editLine) view(w int) (string, int) {
	if w < 1 {
		return "", 0
	}
	start := 0
	if e.pos >= w {
		start = e.pos - w + 1
	}
	end := min(len(e.buf), start+w)
	return string(e.buf[start:end]), e.pos - start
}

// ---------------------------------------------------------------- forms

type fkind int

const (
	fkText   fkind = iota
	fkCheck        // [x] option
	fkChoice       // label: < one of opts >
	fkTri          // [x] / [ ] / [?] (leave unchanged)
	fkLabel        // plain text
)

// field is one line of a form dialog. Values are written through to the
// variables as they change, so a preview can read them.
type field struct {
	kind   fkind
	label  string
	text   *string
	check  *bool
	tri    *int // -1 = leave unchanged, 0 = off, 1 = on
	choice *int
	opts   []string
	off    bool // shown, but cannot be changed
	binary bool // a tri-state field without "leave unchanged"
	ed     *editLine
}

func fText(label string, v *string) field { return field{kind: fkText, label: label, text: v} }
func fCheck(label string, v *bool) field  { return field{kind: fkCheck, label: label, check: v} }
func fTri(label string, v *int) field     { return field{kind: fkTri, label: label, tri: v} }
func fLabel(text string) field            { return field{kind: fkLabel, label: text} }
func fChoice(label string, v *int, opts ...string) field {
	return field{kind: fkChoice, label: label, choice: v, opts: opts}
}

func (f *field) focusable() bool { return f.kind != fkLabel && !f.off }

// formOpts tunes a form.
type formOpts struct {
	ok       string               // OK button caption ("Run", "Find"...); default "OK"
	width    int                  // minimum box width
	preview  func(w int) []string // lines shown under the fields
	rows     int                  // height of the preview area
	validate func() string        // non-empty = error shown, form stays open
	changed  func()               // called after every change
	focus    int                  // index of the field focused first
}

// form shows a dialog box and returns true when it is confirmed with Enter
// or the OK button, false on Esc or Cancel.
func (a *App) form(title string, fields []field, o formOpts) bool {
	if o.ok == "" {
		o.ok = "OK"
	}
	lw := 0 // label column for text and choice fields
	for i := range fields {
		f := &fields[i]
		if f.kind == fkText {
			f.ed = newEdit(*f.text, i == o.focus)
		}
		if (f.kind == fkText || f.kind == fkChoice) && f.label != "" {
			lw = max(lw, width(f.label)+1)
		}
	}
	lw = min(lw, 30)
	w := max(o.width, 56, width(title)+8)
	for _, f := range fields {
		if f.kind == fkLabel || f.kind == fkCheck || f.kind == fkTri {
			w = max(w, width(f.label)+10)
		}
	}
	w = min(w, a.lay.w-2)
	h := len(fields) + 4
	if o.preview != nil {
		h += o.rows + 1
	}
	h = min(h, a.lay.h-1)
	nb := len(fields) // index of the OK button in the focus order
	cur := o.focus
	if cur >= len(fields) || !fields[cur].focusable() {
		cur = 0
		for cur < nb && !fields[cur].focusable() {
			cur++
		}
	}
	geom := func() (x, y int) { return (a.lay.w - w) / 2, max(0, (a.lay.h-2-h)/2) }
	okX := func(x int) (int, int) { // button columns
		okw, cw := width(o.ok)+4, 10
		bx := x + (w-okw-cw-3)/2
		return bx, bx + okw + 3
	}
	pop := a.push(func() {
		x, y := geom()
		a.fill(x, y, w, h, ' ', a.th.Menu)
		a.box(x, y, w, h, a.th.MenuBor)
		a.centre(x+1, x+w-2, y, " "+title+" ", a.th.MenuTitle)
		a.scr.HideCursor()
		for i := range fields {
			f := &fields[i]
			ly := y + 1 + i
			if ly >= y+h-2 {
				break
			}
			st := a.th.Menu
			if f.off {
				st = a.th.MenuOff
			}
			focus := i == cur
			switch f.kind {
			case fkLabel:
				a.text(x+2, ly, w-4, f.label, st)
			case fkText:
				lw := lw
				if f.label == "" {
					lw = 0
				}
				a.text(x+2, ly, lw, f.label, st)
				fw := w - lw - 5
				ist := a.th.Input
				if !focus {
					ist = a.th.MenuSel
				}
				a.hline(x+2+lw, x+2+lw+fw, ly, ' ', ist)
				s, c := f.ed.view(fw)
				a.text(x+2+lw, ly, fw, s, ist)
				if focus {
					a.scr.ShowCursor(a.lay.ox+x+2+lw+c, a.lay.oy+ly)
				}
			case fkChoice:
				a.text(x+2, ly, lw, f.label, st)
				ist := st
				if focus {
					ist = a.th.MenuSel
				}
				a.text(x+2+lw, ly, w-lw-4, "< "+f.opts[*f.choice]+" >", ist)
			case fkCheck, fkTri:
				mark := " "
				if f.kind == fkCheck && *f.check || f.kind == fkTri && *f.tri == 1 {
					mark = "x"
				} else if f.kind == fkTri && *f.tri < 0 {
					mark = "?"
				}
				ist := st
				if focus {
					ist = a.th.MenuSel
				}
				a.text(x+2, ly, w-4, "["+mark+"] "+f.label, ist)
			}
		}
		if o.preview != nil {
			sy := y + 1 + len(fields)
			a.hline(x+1, x+w-2, sy, '─', a.th.MenuBor)
			a.set(x, sy, '╟', a.th.MenuBor)
			a.set(x+w-1, sy, '╢', a.th.MenuBor)
			for i, l := range o.preview(w - 4) {
				if i >= o.rows || sy+1+i >= y+h-2 {
					break
				}
				a.text(x+2, sy+1+i, w-4, l, a.th.Menu)
			}
		}
		bx1, bx2 := okX(x)
		by := y + h - 2
		ok, cancel := a.th.Menu, a.th.Menu
		if cur == nb {
			ok = a.th.MenuSel
		}
		if cur == nb+1 {
			cancel = a.th.MenuSel
		}
		a.text(bx1, by, width(o.ok)+4, "[ "+o.ok+" ]", ok)
		a.text(bx2, by, 10, "[ Cancel ]", cancel)
	})
	defer func() {
		pop()
		a.scr.HideCursor()
	}()
	move := func(d int) {
		for i := 0; i < nb+2; i++ {
			cur = (cur + d + nb + 2) % (nb + 2)
			if cur >= nb || fields[cur].focusable() {
				return
			}
		}
	}
	changed := func() {
		if o.changed != nil {
			o.changed()
		}
	}
	toggle := func(f *field, d int) {
		switch f.kind {
		case fkCheck:
			*f.check = !*f.check
		case fkTri:
			if f.binary {
				*f.tri = 1 - max(*f.tri, 0)
			} else {
				*f.tri = map[int]int{-1: 1, 1: 0, 0: -1}[*f.tri]
			}
		case fkChoice:
			*f.choice = (*f.choice + d + len(f.opts)) % len(f.opts)
		default:
			return
		}
		changed()
	}
	submit := func() bool {
		if o.validate != nil {
			if msg := o.validate(); msg != "" {
				a.errorBox(title, msg)
				return false
			}
		}
		return true
	}
	for {
		a.redraw()
		switch ev := a.next().(type) {
		case *tcell.EventKey:
			k := ev.Key()
			var f *field
			if cur < nb {
				f = &fields[cur]
			}
			if f != nil && f.kind == fkText && k != tcell.KeyUp && k != tcell.KeyDown {
				if handled, ch := f.ed.key(ev); handled {
					if ch {
						*f.text = f.ed.String()
						changed()
					}
					continue
				}
			}
			switch {
			case k == tcell.KeyEscape:
				return false
			case k == tcell.KeyEnter:
				if cur == nb+1 {
					return false
				}
				if submit() {
					return true
				}
			case k == tcell.KeyTab || k == tcell.KeyDown:
				move(1)
			case k == tcell.KeyBacktab || k == tcell.KeyUp:
				move(-1)
			case k == tcell.KeyLeft && f != nil:
				toggle(f, -1)
			case k == tcell.KeyRight && f != nil:
				toggle(f, 1)
			case k == tcell.KeyLeft || k == tcell.KeyRight:
				if cur >= nb {
					cur = nb + (cur-nb+1)%2
				}
			case k == tcell.KeyRune && ev.Rune() == ' ' && f != nil:
				toggle(f, 1)
			}
		case *tcell.EventMouse:
			b := a.mouseClick(ev)
			if b&tcell.Button2 != 0 {
				return false
			}
			if b&tcell.Button1 == 0 {
				continue
			}
			mx, my := a.mousePos(ev)
			x, y := geom()
			if my == y+h-2 {
				bx1, bx2 := okX(x)
				if mx >= bx1 && mx < bx1+width(o.ok)+4 {
					if submit() {
						return true
					}
				} else if mx >= bx2 && mx < bx2+10 {
					return false
				}
				continue
			}
			if i := my - y - 1; i >= 0 && i < nb && fields[i].focusable() {
				cur = i
				f := &fields[i]
				if f.kind == fkText {
					lw := lw
					if f.label == "" {
						lw = 0
					}
					f.ed.fresh = false
					f.ed.pos = clampInt(mx-(x+2+lw)+max(0, f.ed.pos-(w-lw-6)), 0, len(f.ed.buf))
				} else {
					toggle(f, 1)
				}
			}
		}
	}
}

// ---------------------------------------------------------------- prompts

// inputOpts adds behaviour to a bottom-line prompt.
type inputOpts struct {
	fresh     bool // typing replaces the initial text
	setCursor bool // put the cursor at cursorAt rather than the end
	cursorAt  int
	history   []string                                   // Up/Down recall, most recent last
	complete  func(s string) []string                    // Tab completion candidates
	live      func(s string)                             // called after every change
	keys      func(ev *tcell.EventKey, e *editLine) bool // extra keys; true = handled
}

// lineInput asks for a line of text on the bottom two lines of the screen.
// Enter returns the text (trimmed), Esc returns ok=false.
func (a *App) lineInput(msg, initial string) (string, bool) {
	return a.input(msg, initial, inputOpts{fresh: true})
}

func (a *App) input(msg, initial string, o inputOpts) (string, bool) {
	e := newEdit(initial, o.fresh)
	if o.setCursor {
		e.pos = clampInt(o.cursorAt, 0, len(e.buf))
	}
	hpos := len(o.history)
	var comps []string
	ci := -1
	pop := a.push(func() {
		w, h := a.lay.w, a.lay.h
		a.hline(0, w-1, h-2, ' ', a.th.StatusKey)
		a.text(1, h-2, w-2, msg, a.th.StatusKey)
		a.hline(0, w-1, h-1, ' ', a.th.Input)
		s, c := e.view(w - 2)
		a.text(1, h-1, w-2, s, a.th.Input)
		a.scr.ShowCursor(a.lay.ox+1+c, a.lay.oy+h-1)
	})
	defer func() {
		pop()
		a.scr.HideCursor()
	}()
	for {
		a.redraw()
		switch ev := a.next().(type) {
		case *tcell.EventKey:
			k := ev.Key()
			if o.keys != nil && o.keys(ev, e) {
				if o.live != nil {
					o.live(e.String())
				}
				continue
			}
			if k != tcell.KeyTab {
				comps, ci = nil, -1
			}
			switch k {
			case tcell.KeyEscape:
				return "", false
			case tcell.KeyEnter:
				return strings.TrimSpace(e.String()), true
			case tcell.KeyUp, tcell.KeyCtrlP:
				if hpos > 0 {
					hpos--
					e.set(o.history[hpos])
				}
			case tcell.KeyDown, tcell.KeyCtrlN:
				if hpos < len(o.history)-1 {
					hpos++
					e.set(o.history[hpos])
				} else if hpos < len(o.history) {
					hpos = len(o.history)
					e.set("")
				}
			case tcell.KeyTab:
				if o.complete == nil {
					break
				}
				if comps == nil {
					comps = o.complete(e.String())
					ci = -1
				}
				if len(comps) > 0 {
					ci = (ci + 1) % len(comps)
					e.set(comps[ci])
					if len(comps) == 1 {
						comps = nil
					}
				}
			default:
				e.key(ev)
			}
			if o.live != nil {
				o.live(e.String())
			}
		case *tcell.EventMouse:
			if b := a.mouseClick(ev); b&tcell.Button2 != 0 {
				return "", false
			}
		}
	}
}

// pathComplete completes the last path element of s against the file
// system, relative to dir. Only directories are offered when dirsOnly.
func pathComplete(dir string, dirsOnly bool) func(string) []string {
	return func(s string) []string {
		return completePath(dir, s, dirsOnly)
	}
}

// wordStart is the index where the last space-separated word of s starts.
func wordStart(s string) int {
	return strings.LastIndexFunc(s, unicode.IsSpace) + 1
}
