package ui

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/colboycolinmeeks/kooperfile/internal/archive"
	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

// previewKey is what a preview depends on.
type previewKey struct {
	path       string
	mod        time.Time
	size       int64
	w, rows    int
	showHidden bool
	arc, raw   string // the archive and member name of a file in an archive
}

// preview is one preview, made on a goroutine of its own so that a slow
// disk or a large archive never holds up the screen.
type preview struct {
	key    previewKey
	lines  []string      // set before done is closed
	done   chan struct{} // closed when lines is ready
	cancel atomic.Bool
}

// quickViewCache keeps the preview of the last file, so that the file is
// not read again on every redraw.
type quickViewCache struct{ cur *preview }

// drop forgets the preview and stops the work on it.
func (c *quickViewCache) drop() {
	if c.cur != nil {
		c.cur.cancel.Store(true)
		c.cur = nil
	}
}

// previewWait is how long a new preview may hold up the screen: most are
// ready by then, without "reading..." flickering up.
const previewWait = 30 * time.Millisecond

// drawQuickView fills file window s with a preview of the item under the
// cursor on the other (hooked) side: FreeCommander's Quick view (Ctrl+Q).
func (a *App) drawQuickView(s, fx0, fx1 int) {
	t := a.th.Side[s]
	h := a.lay.h
	iw := fx1 - fx0 - 1
	path, e, ok := a.target()
	foot := " quick view "
	if !ok {
		a.centre(fx0+1, fx1-1, 3+a.listRows()/2, "nothing to show", t.Title)
		a.centre(fx0+1, fx1-1, h-5, foot, t.Title)
		return
	}
	lines := a.previewLines(path, e, iw)
	for i := 0; i < a.listRows() && i < len(lines); i++ {
		a.text(fx0+1, 3+i, iw, " "+lines[i], t.Text)
	}
	a.centre(fx0+1, fx1-1, h-5, clip(" quick view: "+e.Name+" ", iw-2), t.Title)
	a.text(fx0+2, h-4, iw-2, padLeft("", 0)+clip(fmt.Sprintf("%s  %s", human(e.Size), e.ModTime.Format("2006-01-02 15:04")), iw-2), t.Text)
}

// previewLines returns what the quick view shows for path: the preview, or
// a note while it is being made. The screen is redrawn when it is ready.
func (a *App) previewLines(path string, e fsys.Entry, w int) []string {
	k := previewKey{path: path, mod: e.ModTime, size: e.Size, w: w, rows: a.listRows(), showHidden: a.cfg.ShowHidden}
	if v := a.cur().arc; v != nil {
		n := v.node(path)
		if n == nil || n.IsDir {
			if n == nil {
				return nil
			}
			files, bytes := n.Sum()
			return []string{fmt.Sprintf("%d files, %s", files, human(bytes))}
		}
		k.arc, k.raw = v.path, n.Raw[len(n.Raw)-1]
	}
	if a.qv.cur == nil || a.qv.cur.key != k {
		a.qv.drop()
		p := &preview{key: k, done: make(chan struct{})}
		a.qv.cur = p
		go func() {
			p.lines = buildPreview(k, e, p.cancel.Load)
			close(p.done)
			if !p.cancel.Load() {
				_ = a.scr.PostEvent(tcell.NewEventInterrupt(nil))
			}
		}()
		select {
		case <-p.done:
		case <-time.After(previewWait):
		}
	}
	select {
	case <-a.qv.cur.done:
		return a.qv.cur.lines
	default:
		return []string{"reading..."}
	}
}

// buildPreview makes a preview. It runs outside the UI goroutine.
func buildPreview(k previewKey, e fsys.Entry, cancel func() bool) []string {
	path, w, rows := k.path, k.w, k.rows
	if e.IsDir {
		l, err := fsys.ReadDir(path, k.showHidden)
		if err != nil {
			return []string{err.Error()}
		}
		out := []string{fmt.Sprintf("%d folders, %d files", max(0, len(l.Dirs)-1), len(l.Files)), ""}
		for _, d := range l.Dirs {
			if d.Name != ".." && len(out) < rows {
				out = append(out, d.Name+string(filepath.Separator))
			}
		}
		for _, f := range l.Files {
			if len(out) >= rows {
				break
			}
			out = append(out, fmt.Sprintf("%-*s %8s", max(1, w-11), clip(f.Name, max(1, w-11)), human(f.Size)))
		}
		return out
	}
	if k.arc == "" && archive.Detect(path).IsArchive() {
		// A compressed tar is only read as far as the panel can show.
		items, more, err := archive.ListSome(path, rows, cancel)
		if err != nil && len(items) == 0 {
			return []string{err.Error()}
		}
		out := []string{fmt.Sprintf("Archive: %d entries", len(items)), ""}
		if more {
			out[0] = "Archive, the first entries"
		}
		for _, it := range items {
			if len(out) >= rows {
				break
			}
			out = append(out, it.Name)
		}
		return out
	}
	const most = 64 << 10
	var data []byte
	var err error
	if k.arc != "" {
		data, err = archive.ReadMember(k.arc, k.raw, most, cancel)
	} else {
		var f *os.File
		if f, err = fsys.OpenRegular(path); err == nil {
			defer f.Close()
			data, err = io.ReadAll(io.LimitReader(f, most))
		}
	}
	if err != nil {
		return []string{err.Error()}
	}
	if len(data) == 0 {
		return []string{"(empty file)"}
	}
	if isBinary(data) {
		var out []string
		for off := 0; off < len(data) && len(out) < rows; off += 16 {
			out = append(out, hexLine(data, off))
		}
		return out
	}
	lines := decodeText(data)
	if len(lines) > rows {
		lines = lines[:rows]
	}
	return lines
}

// isBinary guesses whether data is not text: a NUL byte, or many control
// characters.
func isBinary(data []byte) bool {
	n := min(len(data), 4096)
	ctl := 0
	for _, b := range data[:n] {
		if b == 0 {
			return true
		}
		if b < 32 && b != '\n' && b != '\r' && b != '\t' && b != '\f' && b != 27 {
			ctl++
		}
	}
	return ctl*10 > n
}
