package ui

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
	"golang.org/x/text/encoding/charmap"

	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

// maxView is how much of a file the internal viewer loads.
const maxView = 32 << 20

func readForView(path string) ([]byte, bool, error) {
	f, err := fsys.OpenRegular(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxView+1))
	if err != nil {
		return nil, false, err
	}
	if len(data) > maxView {
		return data[:maxView], true, nil
	}
	return data, false, nil
}

// cp437Controls are the glyphs a PC showed for bytes 0x00-0x1F.
var cp437Controls = []rune(" ☺☻♥♦♣♠•◘○◙♂♀♪♫☼►◄↕‼¶§▬↨↑↓→←∟↔▲▼")

// decodeText turns file bytes into display lines. UTF-8 is used when the
// data is valid UTF-8; otherwise it is read as code page 437, so old DOS
// text files (like the original STS.HLP) show their box drawing correctly.
func decodeText(data []byte) []string {
	var s string
	if utf8.Valid(data) {
		s = string(data)
	} else {
		b, err := charmap.CodePage437.NewDecoder().Bytes(data)
		if err != nil {
			b = data
		}
		s = string(b)
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	raw := strings.Split(s, "\n")
	if len(raw) > 0 && raw[len(raw)-1] == "" {
		raw = raw[:len(raw)-1]
	}
	lines := make([]string, len(raw))
	for i, l := range raw {
		var b strings.Builder
		col := 0
		for _, r := range l {
			switch {
			case r == '\t':
				n := 8 - col%8
				b.WriteString(strings.Repeat(" ", n))
				col += n
				continue
			case r < 0x20:
				r = cp437Controls[r]
			case r == 0x7f:
				r = '⌂'
			}
			b.WriteRune(r)
			col++
		}
		lines[i] = b.String()
	}
	return lines
}

// hexLine formats 16 bytes at off as "00000000  48 65 ...  |He..|".
func hexLine(data []byte, off int) string {
	end := off + 16
	if end > len(data) {
		end = len(data)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%08X  ", off)
	for i := off; i < off+16; i++ {
		if i < end {
			fmt.Fprintf(&b, "%02X ", data[i])
		} else {
			b.WriteString("   ")
		}
		if i == off+7 {
			b.WriteByte(' ')
		}
	}
	b.WriteString(" ")
	for _, c := range data[off:end] {
		if c >= 0x20 && c < 0x7f {
			b.WriteByte(c)
		} else {
			b.WriteByte('.')
		}
	}
	return b.String()
}

// viewer is the internal file viewer (F6), also used for help and archive
// listings.
func (a *App) viewer(title string, data []byte, truncated bool) {
	v := &viewState{data: data, title: title, truncated: truncated, found: -1}
	v.lines = decodeText(data)
	if bytes.IndexByte(data[:min(len(data), 8192)], 0) >= 0 {
		v.hex = true // looks binary
	}
	pop := a.push(func() { a.drawViewer(v) })
	defer pop()
	for {
		a.redraw()
		rows := a.lay.h - 2
		page := rows - 1
		switch ev := a.next().(type) {
		case *tcell.EventKey:
			switch ev.Key() {
			case tcell.KeyEscape:
				return
			case tcell.KeyUp:
				v.top--
			case tcell.KeyDown:
				v.top++
			case tcell.KeyPgUp, tcell.KeyLeft:
				v.top -= page
			case tcell.KeyPgDn, tcell.KeyRight, tcell.KeyEnter:
				v.top += page
			case tcell.KeyHome:
				v.top = 0
			case tcell.KeyEnd:
				v.top = v.count(a.lay.w) - rows
			case tcell.KeyF1:
				v.toggleHex()
			case tcell.KeyF2:
				if fileExists(title) {
					a.print(title)
				} else {
					a.flash("Only files on disk can be printed")
				}
			case tcell.KeyF3:
				// DOS-COMPAT: F3 sent a form feed (ASCII 12) to PRN:. There
				// is no directly attached printer to feed through a spooler.
				a.flash("Form feed is not available: printing goes through the system spooler")
			case tcell.KeyRune:
				switch ev.Rune() {
				case ' ', '/':
					a.viewSearch(v)
				case 'w', 'W':
					v.wrap = !v.wrap
					v.top = 0
				case 'q', 'Q':
					return
				}
			}
		case *tcell.EventMouse:
			switch ev.Buttons() {
			case tcell.WheelUp:
				v.top -= 3
			case tcell.WheelDown:
				v.top += 3
			case tcell.WheelLeft:
				v.top -= page
			case tcell.WheelRight:
				v.top += page
			default:
				b := a.mouseClick(ev)
				if b&tcell.Button2 != 0 {
					return
				}
				if b&tcell.Button1 != 0 {
					v.top += page
				}
				if b&tcell.Button3 != 0 {
					a.viewSearch(v)
				}
			}
		}
		v.clamp(a.lay.w, rows)
	}
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

type viewState struct {
	data      []byte
	lines     []string
	title     string
	truncated bool
	hex       bool
	wrap      bool
	top       int
	term      string
	found     int // display line of the last match, -1 if none

	wrapW   int
	wrapped []string
}

func (v *viewState) toggleHex() {
	// Keep roughly the same place in the file.
	if v.hex {
		v.top = v.lineAtOffset(v.top * 16)
	} else {
		v.top = v.offsetOfLine(v.top) / 16
	}
	v.hex = !v.hex
	v.found = -1
}

// display returns the lines as shown for width w.
func (v *viewState) display(w int) []string {
	if !v.wrap {
		return v.lines
	}
	if v.wrapW == w && v.wrapped != nil {
		return v.wrapped
	}
	v.wrapW = w
	v.wrapped = v.wrapped[:0]
	for _, l := range v.lines {
		rs := []rune(l)
		if len(rs) == 0 {
			v.wrapped = append(v.wrapped, "")
		}
		for len(rs) > 0 {
			n := min(w, len(rs))
			v.wrapped = append(v.wrapped, string(rs[:n]))
			rs = rs[n:]
		}
	}
	return v.wrapped
}

func (v *viewState) count(w int) int {
	if v.hex {
		return (len(v.data) + 15) / 16
	}
	return len(v.display(w))
}

func (v *viewState) clamp(w, rows int) {
	if v.top > v.count(w)-rows {
		v.top = v.count(w) - rows
	}
	if v.top < 0 {
		v.top = 0
	}
}

// offsetOfLine and lineAtOffset approximate positions between the text and
// hex views (exact for unwrapped UTF-8/ASCII text).
func (v *viewState) offsetOfLine(line int) int {
	off := 0
	for i := 0; i < line && off < len(v.data); i++ {
		j := bytes.IndexByte(v.data[off:], '\n')
		if j < 0 {
			return len(v.data)
		}
		off += j + 1
	}
	return off
}

func (v *viewState) lineAtOffset(off int) int {
	if off > len(v.data) {
		off = len(v.data)
	}
	return bytes.Count(v.data[:off], []byte{'\n'})
}

// viewSearch is the viewer's string search (Space): enter or edit the
// string, then at each match <CR> continues, <Esc> stops there and
// <Space> returns to where the search began.
func (a *App) viewSearch(v *viewState) {
	t, ok := a.lineInput("Enter/edit search string:", v.term)
	if !ok || t == "" {
		return
	}
	v.term = t
	startTop := v.top
	from := v.top
	for {
		hit := a.findFrom(v, from)
		if hit < 0 {
			v.found = -1
			a.lineMsg("Search string not found ... Press any key.", "Searched for: "+v.term)
			return
		}
		v.found = hit
		rows := a.lay.h - 2
		if v.found < v.top || v.found >= v.top+rows-1 {
			v.top = v.found - rows/3
		}
		v.clamp(a.lay.w, rows)
		switch a.lineAsk("Found! <CR-continues> <Esc-Stops here> <SpBar-Returns>", "", "Searching for string....: "+v.term, " ", '\n') {
		case '\n':
			from = hit + 1
		case ' ':
			v.top, v.found = startTop, -1
			return
		default:
			return
		}
	}
}

// findFrom returns the first display line (or hex row) at or after from
// that contains the search string, or -1.
func (a *App) findFrom(v *viewState, from int) int {
	if v.hex {
		needle := bytes.ToLower([]byte(v.term))
		start := from * 16
		if start > len(v.data) {
			return -1
		}
		i := bytes.Index(bytes.ToLower(v.data[start:]), needle)
		if i < 0 {
			return -1
		}
		return (start + i) / 16
	}
	lines := v.display(a.lay.w)
	t := strings.ToLower(v.term)
	for i := from; i < len(lines); i++ {
		if strings.Contains(strings.ToLower(lines[i]), t) {
			return i
		}
	}
	return -1
}

// hexHeader labels the hex columns, as StS's "OFFSET  0  1  2 ..." line.
func hexHeader() string {
	var b strings.Builder
	b.WriteString("OFFSET    ")
	for i := 0; i < 16; i++ {
		fmt.Fprintf(&b, " %X ", i)
		if i == 7 {
			b.WriteByte(' ')
		}
	}
	b.WriteString(" 0123456789ABCDEF")
	return b.String()
}

func (a *App) print(paths ...string) {
	if err := a.printFile(paths...); err != nil {
		a.errorBox("Print", err.Error())
		return
	}
	a.flash(fmt.Sprintf("Sent %d file(s) to the printer", len(paths)))
}

func (a *App) drawViewer(v *viewState) {
	w, h := a.lay.w, a.lay.h
	rows := h - 2
	v.clamp(w, rows)
	a.fill(0, 0, w, h, ' ', a.th.ViewText)
	a.hline(0, w-1, 0, ' ', a.th.ViewBar)
	mode := "ASCII"
	if v.hex {
		mode = "HEX"
	}
	total := v.count(w)
	pct := 100
	if total > rows {
		pct = (v.top + rows) * 100 / total
		if pct > 100 {
			pct = 100
		}
	}
	right := fmt.Sprintf(" Line %d of %d  %s  %3d%% ", v.top+1, total, mode, pct)
	if v.truncated {
		right = " (first 32 MiB)" + right
	}
	a.text(1, 0, w-width(right)-2, "kf View: <F1-Hex/Asc> <F2-Print> <F3-FF> <SpBar-Search>", a.th.ViewBar)
	a.text(w-width(right), 0, width(right), right, a.th.ViewBar)

	lines := v.display(w)
	first := 0
	if v.hex {
		a.text(0, 1, w, hexHeader(), a.th.ViewBar)
		first = 1
	}
	for i := 0; i < rows-first; i++ {
		n := v.top + i
		var s string
		if v.hex {
			if n*16 >= len(v.data) {
				break
			}
			s = hexLine(v.data, n*16)
		} else {
			if n >= len(lines) {
				break
			}
			s = lines[n]
		}
		st := a.th.ViewText
		if n == v.found {
			st = a.th.ViewFound
			a.hline(0, w-1, 1+first+i, ' ', st)
		}
		a.text(0, 1+first+i, w, s, st)
	}
	a.hline(0, w-1, h-1, ' ', a.th.ViewBar)
	name := v.title
	if filepath.IsAbs(name) {
		name = clipLeft(name, w-30)
	}
	a.text(1, h-1, w-2, name+"   Press [Esc.] to exit.", a.th.ViewBar)
}

// showHelp is F1. A kf.hlp in the config directory replaces the built-in
// text, just as STS.HLP could be edited by the user.
func (a *App) showHelp() {
	data := helpText
	if b, err := os.ReadFile(filepath.Join(a.cfg.Dir(), "kf.hlp")); err == nil {
		data = b
	}
	a.viewer(AppName+" help (Esc to exit)", data, false)
}
