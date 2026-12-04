package ui

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/colboycolinmeeks/kooperfile/internal/archive"
	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

// quickViewCache keeps the preview of the last file, so that the file is
// not read again on every redraw.
type quickViewCache struct {
	path  string
	mod   time.Time
	size  int64
	lines []string
}

// drawQuickView fills file window s with a preview of the item under the
// cursor on the other (hooked) side: FreeCommander's Quick view (Ctrl+Q).
func (a *App) drawQuickView(s, fx0, fx1 int) {
	t := a.th.Side[s]
	h := a.lay.h
	iw := fx1 - fx0 - 1
	path, e, ok := a.target()
	foot := " quick view "
	if !ok {
		a.centre(fx0+1, fx1-1, 3+a.listRows()/2, "nothing to show", t.Border)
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

// previewLines returns what the quick view shows for path.
func (a *App) previewLines(path string, e fsys.Entry, w int) []string {
	c := &a.qv
	if c.path == path && c.mod.Equal(e.ModTime) && c.size == e.Size && c.lines != nil {
		return c.lines
	}
	c.path, c.mod, c.size = path, e.ModTime, e.Size
	c.lines = a.buildPreview(path, e, w)
	return c.lines
}

func (a *App) buildPreview(path string, e fsys.Entry, w int) []string {
	rows := a.listRows()
	if e.IsDir {
		l, err := fsys.ReadDir(path, a.cfg.ShowHidden)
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
	if archive.Detect(path).IsArchive() {
		items, err := archive.List(path)
		if err != nil {
			return []string{err.Error()}
		}
		out := []string{fmt.Sprintf("Archive: %d entries", len(items)), ""}
		for _, it := range items {
			if len(out) >= rows {
				break
			}
			out = append(out, it.Name)
		}
		return out
	}
	f, err := os.Open(path)
	if err != nil {
		return []string{err.Error()}
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 64<<10))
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
