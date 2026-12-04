package ui

import (
	"strings"
	"time"
	"unicode"

	"github.com/gdamore/tcell/v2"
)

// list results returned by a key handler.
const (
	lbNone  = iota // key handled, keep going
	lbPass         // not handled: do the default for the key
	lbDone         // close, returning the current index
	lbClose        // close, returning -1
)

// listBox is a scrolling list in a box: search results, history,
// favorites, archive contents and so on.
type listBox struct {
	title  string
	items  []string
	header string // optional fixed line above the items
	footer string // key help on the bottom border
	cur    int
	top    int
	marks  map[int]bool // Space/Ins mark items when multi is set
	multi  bool
	full   bool // use the whole screen rather than a centred box
	width  int  // minimum width of a centred box
	keys   func(lb *listBox, ev *tcell.EventKey) int
	style  func(i int) (tcell.Style, bool) // optional per-item style

	findBuf  string
	findTime time.Time
}

// marked returns the marked indexes in order, or just cur when none are.
func (lb *listBox) marked() []int {
	var out []int
	for i := range lb.items {
		if lb.marks[i] {
			out = append(out, i)
		}
	}
	if len(out) == 0 && lb.cur >= 0 && lb.cur < len(lb.items) {
		out = []int{lb.cur}
	}
	return out
}

func (a *App) listGeom(lb *listBox) (x, y, w, h int) {
	if lb.full {
		return 0, 0, a.lay.w, a.lay.h - 2
	}
	w = max(lb.width, width(lb.title)+8, width(lb.footer)+6, width(lb.header)+4)
	for _, it := range lb.items {
		w = max(w, width(it)+4)
	}
	w = min(w, a.lay.w-2)
	h = len(lb.items) + 2
	if lb.header != "" {
		h++
	}
	h = clampInt(h, 5, a.lay.h-3)
	return (a.lay.w - w) / 2, max(0, (a.lay.h-2-h)/2), w, h
}

// run shows the list until an item is chosen with Enter (its index is
// returned) or the list is closed with Esc (-1).
func (a *App) runList(lb *listBox) int {
	if lb.marks == nil {
		lb.marks = map[int]bool{}
	}
	t := a.th.Side[a.hook]
	rows := func() int {
		_, _, _, h := a.listGeom(lb)
		n := h - 2
		if lb.header != "" {
			n--
		}
		return max(1, n)
	}
	pop := a.push(func() {
		x, y, w, h := a.listGeom(lb)
		a.fill(x, y, w, h, ' ', t.Bg)
		a.box(x, y, w, h, t.Border)
		a.centre(x+1, x+w-2, y, " "+lb.title+" ", t.Title)
		if lb.footer != "" {
			a.centre(x+1, x+w-2, y+h-1, " "+lb.footer+" ", t.Title)
		}
		ly := y + 1
		if lb.header != "" {
			a.text(x+2, ly, w-4, lb.header, t.Title)
			ly++
		}
		n := rows()
		lb.cur = clampInt(lb.cur, 0, len(lb.items)-1)
		lb.top = scroll(lb.cur, lb.top, n)
		for i := 0; i < n && lb.top+i < len(lb.items); i++ {
			idx := lb.top + i
			st := t.Text
			if lb.style != nil {
				if s, ok := lb.style(idx); ok {
					st = s
				}
			}
			if lb.marks[idx] {
				st = t.Marked
			}
			if idx == lb.cur {
				st = t.Cursor
				if lb.marks[idx] {
					st = t.MarkedCursor
				}
			}
			a.hline(x+1, x+w-2, ly+i, ' ', st)
			a.text(x+2, ly+i, w-4, lb.items[idx], st)
		}
		if len(lb.items) == 0 {
			a.centre(x+1, x+w-2, ly+n/2, "(empty)", t.Border)
		}
	})
	defer pop()
	lastClick := time.Time{}
	for {
		a.redraw()
		switch ev := a.next().(type) {
		case *tcell.EventKey:
			if lb.keys != nil {
				switch lb.keys(lb, ev) {
				case lbNone:
					continue
				case lbDone:
					return lb.cur
				case lbClose:
					return -1
				}
			}
			n := rows()
			switch ev.Key() {
			case tcell.KeyEscape:
				return -1
			case tcell.KeyEnter:
				if len(lb.items) > 0 {
					return lb.cur
				}
			case tcell.KeyUp:
				lb.cur--
			case tcell.KeyDown:
				lb.cur++
			case tcell.KeyPgUp:
				lb.cur -= n - 1
			case tcell.KeyPgDn:
				lb.cur += n - 1
			case tcell.KeyHome:
				lb.cur = 0
			case tcell.KeyEnd:
				lb.cur = len(lb.items) - 1
			case tcell.KeyInsert:
				if lb.multi {
					lb.marks[lb.cur] = !lb.marks[lb.cur]
					lb.cur++
				}
			case tcell.KeyCtrlA:
				if lb.multi {
					for i := range lb.items {
						lb.marks[i] = true
					}
				}
			case tcell.KeyRune:
				r := ev.Rune()
				switch {
				case r == ' ' && lb.multi:
					lb.marks[lb.cur] = !lb.marks[lb.cur]
					lb.cur++
				case r == '*' && lb.multi:
					for i := range lb.items {
						lb.marks[i] = !lb.marks[i]
					}
				case unicode.IsPrint(r):
					lb.find(r)
				}
			}
			lb.cur = clampInt(lb.cur, 0, len(lb.items)-1)
		case *tcell.EventMouse:
			switch ev.Buttons() {
			case tcell.WheelUp:
				lb.cur--
			case tcell.WheelDown:
				lb.cur++
			default:
				b := a.mouseClick(ev)
				if b&tcell.Button2 != 0 {
					return -1
				}
				mx, my := a.mousePos(ev)
				x, y, w, h := a.listGeom(lb)
				first := y + 1
				if lb.header != "" {
					first++
				}
				if b&tcell.Button1 != 0 {
					if mx < x || mx >= x+w || my < y || my >= y+h {
						return -1
					}
					if i := lb.top + my - first; my >= first && i < len(lb.items) {
						if i == lb.cur && time.Since(lastClick) < 400*time.Millisecond {
							return lb.cur
						}
						lb.cur = i
						lastClick = time.Now()
					}
				}
				if b&tcell.Button3 != 0 && lb.multi {
					lb.marks[lb.cur] = !lb.marks[lb.cur]
				}
			}
			lb.cur = clampInt(lb.cur, 0, len(lb.items)-1)
		}
	}
}

// find moves to the next item starting with the letters typed.
func (lb *listBox) find(r rune) {
	if time.Since(lb.findTime) > time.Second {
		lb.findBuf = ""
	}
	lb.findTime = time.Now()
	lb.findBuf += strings.ToLower(string(r))
	start := lb.cur + 1
	if len(lb.findBuf) > 1 {
		start = lb.cur
	}
	for i := 0; i < len(lb.items); i++ {
		j := (start + i) % len(lb.items)
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(lb.items[j])), lb.findBuf) {
			lb.cur = j
			return
		}
	}
}
