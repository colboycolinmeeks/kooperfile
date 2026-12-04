package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/colboycolinmeeks/kooperfile/internal/config"
	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

// fkeyLabels are the function key bar captions: Stereo Shell's bar, with
// FreeCommander's function key assignments.
var fkeyLabels = [10]string{" HELP", "RENAME", " VIEW", " EDIT", " COPY", " MOVE", "NEWDIR", "DELETE", "DETAIL", "PANELS"}

func (a *App) drawMain() {
	for s := 0; s < 2; s++ {
		if x0, _ := a.sideFrame(s); x0 >= 0 {
			a.drawSide(s)
		}
	}
	a.drawCentre()
	a.drawStatus()
	a.drawFKeys()
}

// drawSide draws one file window with its frame.
func (a *App) drawSide(s int) {
	p := a.panels[s]
	t := a.th.Side[s]
	h := a.lay.h
	fx0, fx1 := a.sideFrame(s)
	x0, x1 := fx0, fx1
	hooked := s == a.hook
	if hooked {
		if s == 0 {
			x1 = fx1 + a.lay.centre
		} else {
			x0 = fx0 - a.lay.centre
		}
	}
	bottom := h - 3
	a.fill(x0, 0, x1-x0+1, bottom+1, ' ', t.Bg)
	a.box(x0, 0, x1-x0+1, bottom+1, t.Border)
	for _, y := range []int{2, h - 5} {
		a.hline(x0+1, x1-1, y, bH, t.Border)
		a.set(x0, y, bLT, t.Border)
		a.set(x1, y, bRT, t.Border)
	}
	if hooked {
		div := fx1
		if s == 1 {
			div = fx0
		}
		for y := 1; y < bottom; y++ {
			a.set(div, y, bV, t.Border)
		}
		a.set(div, 0, bTT, t.Border)
		a.set(div, 2, bX, t.Border)
		a.set(div, h-5, bX, t.Border)
		a.set(div, bottom, bBT, t.Border)
	}

	// Title: the volume, centred over the file window.
	title := fmt.Sprintf(" Volume of %s = %s ", p.Vol.Mount, p.Vol.Label)
	a.centre(fx0+1, fx1-1, 0, title, t.Title)

	iw := fx1 - fx0 - 1 // inner width
	a.text(fx0+2, 1, iw-2, clipLeft(p.Dir, iw-2), t.Text)

	if a.quickView && !hooked {
		a.drawQuickView(s, fx0, fx1)
		return
	}

	// File list.
	rows := a.listRows()
	p.ftop = scroll(p.fcur, p.ftop, rows)
	showCur := hooked && a.foc == focusFiles
	for i := 0; i < rows; i++ {
		idx := p.ftop + i
		if idx >= len(p.Files) {
			break
		}
		f := p.Files[idx]
		st := t.Text
		marked := p.Marked[f.Name]
		if marked {
			st = t.Marked
		}
		if showCur && idx == p.fcur {
			st = t.Cursor
			if marked {
				st = t.MarkedCursor
			}
		}
		a.text(fx0+1, 3+i, iw, a.fileLine(p, f, iw, marked), st)
	}
	if len(p.Files) == 0 && p.Err == nil {
		msg := "no files"
		if p.Total > 0 {
			msg = "no files match the filter"
		}
		a.centre(fx0+1, fx1-1, 3+rows/2, msg, t.Border)
	}

	// Footer: quick search, filter or sort order.
	foot := " sorted by: " + p.Sort.Label() + revMark(p.Reverse) + " "
	switch {
	case hooked && a.foc == focusFiles && a.searching():
		foot = " search: " + a.findBuf + "_ "
	case p.Quick != "":
		foot = " quick filter: " + p.Quick + " "
	case p.Filter != nil:
		foot = " filter: " + p.Filter.String() + " "
	case p.OnlySel:
		foot = " only selected files "
	case p.Plain:
		foot = " plain view, " + p.Sort.Label() + " "
	}
	a.centre(fx0+1, fx1-1, h-5, clip(foot, iw-2), t.Title)
	a.text(fx0+2, h-4, iw-2, a.countLine(p, iw-2), t.Text)
	if hooked {
		a.centre(fx0+1, fx1-1, bottom, a.infoLine(p), t.Title)
	}
}

func revMark(r bool) string {
	if r {
		return " (rev)"
	}
	return ""
}

// fileLine lays out one entry of a file window:
//
//	CHANGES .TXT    20457· 06-24-93
func (a *App) fileLine(p *Panel, f fsys.Entry, iw int, marked bool) string {
	dw := dateWidth(a.cfg.DateFormat)
	nw := iw - 12 - dw
	if nw < 8 {
		nw = 8
	}
	mark := "·"
	if marked {
		mark = "√"
	}
	name := fmtName(f, nw)
	switch a.view {
	case viewComment:
		c := a.notes.Get(p.path(f.Name))
		return " " + name + " " + pad(c, iw-nw-2)
	case viewTime:
		return " " + name + " " + sizeField(f.Size, 8, a.cfg.SizeFormat == config.SizeBytes) + mark + " " + pad(fmtTime(f.ModTime, a.cfg.Clock24), dw)
	default:
		return " " + name + " " + sizeField(f.Size, 8, a.cfg.SizeFormat == config.SizeBytes) + mark + " " + fmtDate(f.ModTime, a.cfg.DateFormat)
	}
}

// countLine is "14 files 1.3 TB free": the free space follows the size
// format setting, as the file sizes do ("262,111,744 bytes free" with
// exact sizes, falling back to the short form when that does not fit).
// With a selection it is FreeCommander's "2/14 sel. 22 KB" instead, and
// with a filter "06/14 files".
func (a *App) countLine(p *Panel, w int) string {
	if p.Err != nil {
		return p.Err.Error()
	}
	n := fmt.Sprintf("%02d files", len(p.Files))
	if len(p.Files) == 1 {
		n = "01 file"
	}
	if len(p.Files) != p.Total {
		n = fmt.Sprintf("%02d/%02d files", len(p.Files), p.Total)
	}
	if f, d, b := p.markedCounts(); f+d > 0 {
		n = fmt.Sprintf("%d/%d sel. %s", f+d, len(p.Files)+len(p.Dirs)-boolInt(len(p.Dirs) > 0 && p.Dirs[0].Name == ".."), human(b))
	}
	var tries []string
	if a.cfg.SizeFormat == config.SizeBytes {
		tries = append(tries, fmt.Sprintf("%s %s bytes free", n, commas(p.Vol.Free)))
	}
	tries = append(tries, fmt.Sprintf("%s %s free", n, human(int64(p.Vol.Free))))
	for _, s := range tries {
		if width(s) <= w {
			return s
		}
	}
	return n
}

// infoLine describes the entry under the cursor on the bottom border:
// " 1217  04:10 Ashr ".
func (a *App) infoLine(p *Panel) string {
	var e fsys.Entry
	var ok bool
	if a.foc == focusDirs {
		e, ok = p.curDir()
		if ok && e.Name == ".." {
			ok = false
		}
	} else {
		e, ok = p.curFile()
	}
	if !ok {
		return ""
	}
	tm := e.ModTime.Format("15:04")
	// The window shows the short size; the border gives the exact one
	// (and the other way round when the window shows bytes).
	size := commas(uint64(max(e.Size, 0)))
	if a.cfg.SizeFormat == config.SizeBytes {
		size = human(e.Size)
	}
	if e.IsDir {
		size = "<DIR>"
		if n, ok := p.sizes[e.Name]; ok {
			size = human(n)
		}
	}
	return fmt.Sprintf(" %s  %s %s ", size, tm, fsys.AttrString(e))
}

// drawCentre draws the directory window hooked to the active side.
func (a *App) drawCentre() {
	p := a.cur()
	t := a.th.Side[a.hook]
	h := a.lay.h
	x0, x1 := a.centreInner()
	w := x1 - x0 + 1
	a.centre(x0, x1, 1, "Chg. Dir.", t.Text)
	if a.foc == focusDirs && a.searching() {
		a.centre(x0, x1, h-5, clip(" "+a.findBuf+"_ ", w), t.Title)
	}
	rows := a.listRows()
	p.dtop = scroll(p.dcur, p.dtop, rows)
	for i := 0; i < rows; i++ {
		idx := p.dtop + i
		if idx >= len(p.Dirs) {
			break
		}
		d := p.Dirs[idx]
		st := t.Text
		marked := p.Marked[d.Name]
		if marked {
			st = t.Marked
		}
		if a.foc == focusDirs && idx == p.dcur {
			st = t.Cursor
			if marked {
				st = t.MarkedCursor
			}
		}
		name := d.Name
		if d.IsLink {
			name += "@"
		}
		a.text(x0, 3+i, w, " "+pad(name, w-1), st)
	}
	a.text(x0, h-4, w, padLeft(fmt.Sprintf("%02d ", len(p.Marked)), w), t.Text)
	a.centre(x0, x1, h-3, " selected ", t.Title)
}

// drawStatus draws the cyan status line: FreeCommander's menu bar on the
// left (Esc or a click opens it), the date and clock on the right. A
// message replaces it for a few seconds.
func (a *App) drawStatus() {
	y := a.lay.h - 2
	w := a.lay.w
	a.hline(0, w-1, y, ' ', a.th.StatusKey)
	if a.message != "" && time.Now().Before(a.msgUntil) {
		a.text(1, y, w-2, a.message, a.th.StatusKey)
		return
	}
	a.message = ""
	a.drawMenuBar(-1)
	now := time.Now()
	clock := now.Format("03:04:05 pm")
	if a.cfg.Clock24 {
		clock = now.Format("15:04:05")
	}
	date := strings.ReplaceAll(fmtDate(now, a.cfg.DateFormat), "-", "/")
	right := date + "  " + clock
	cols := a.menuTitles()
	if end := cols[len(cols)-1].x1 + 2; w-width(right)-1 > end {
		a.text(w-width(right)-1, y, width(right), right, a.th.StatusClk)
	}
}

// fkeySlot returns the column range of function key k (1-10).
func (a *App) fkeySlot(k int) (x0, x1 int) {
	sw := a.lay.w / 10
	x0 = (k - 1) * sw
	x1 = x0 + sw - 1
	if k == 10 {
		x1 = a.lay.w - 1
	}
	return
}

func (a *App) drawFKeys() {
	y := a.lay.h - 1
	for k := 1; k <= 10; k++ {
		x0, x1 := a.fkeySlot(k)
		a.set(x0, y, rune('0'+k%10), a.th.FKeyNum)
		a.text(x0+1, y, x1-x0, pad(fkeyLabels[k-1], x1-x0), a.th.FKeyLabel)
	}
}
