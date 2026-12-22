package ui

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

// searchOpts are the settings of the Search dialog, kept between searches.
type searchOpts struct {
	name      string
	in        string
	text      string
	matchCase bool
	sub       bool
	folders   bool // list matching folders too
	dupes     bool // find files with the same content
	newer     string
	minSize   string
	maxSize   string
}

func defaultSearch() searchOpts { return searchOpts{name: "*", sub: true} }

// hit is one search result.
type hit struct {
	path string
	size int64
	mod  time.Time
	dir  bool
	line string // the matching line of a text search
	grp  int    // duplicate group
}

const maxHits = 5000

// search is Ctrl+F / Alt+F7: FreeCommander's search, by name, text,
// date and size, or for duplicate files.
func (a *App) search() {
	o := a.srch
	o.in = a.cur().realDir()
	var namePat fsys.Pattern
	var since time.Time
	var minB, maxB int64 = -1, -1
	if !a.form("Search", []field{
		fText("Name (*.go;*.md or words):", &o.name).recall(a.inputHist["search"]),
		fText("Search in:", &o.in).recall(a.inputHist["searchin"]),
		fCheck("Include subfolders", &o.sub),
		fText("Containing text:", &o.text).recall(a.inputHist["searchtext"]),
		fCheck("Match case", &o.matchCase),
		fText("Changed in the last ... days:", &o.newer),
		fText("Size at least (e.g. 10K):", &o.minSize),
		fText("Size at most (e.g. 2M):", &o.maxSize),
		fCheck("List folders too", &o.folders),
		fCheck("Find duplicate files (same size and content)", &o.dupes),
		fLabel("Ctrl+P / Ctrl+N: earlier / later names, folders and texts"),
	}, formOpts{ok: "Find", width: 72, validate: func() string {
		var err error
		if namePat, err = fsys.ParsePattern(o.name, true); err != nil {
			return err.Error()
		}
		since = time.Time{}
		if s := strings.TrimSpace(o.newer); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || n < 0 {
				return "days must be a whole number"
			}
			since = time.Now().AddDate(0, 0, -n)
		}
		minB, maxB = -1, -1
		if s := strings.TrimSpace(o.minSize); s != "" {
			if minB, err = fsys.ParseSize(s); err != nil {
				return err.Error()
			}
		}
		if s := strings.TrimSpace(o.maxSize); s != "" {
			if maxB, err = fsys.ParseSize(s); err != nil {
				return err.Error()
			}
		}
		if fi, err := os.Stat(a.absFrom(o.in)); err != nil || !fi.IsDir() {
			return o.in + " is not a folder"
		}
		return ""
	}}) {
		return
	}
	a.srch = o
	if o.name != "*" {
		a.remember("search", o.name)
	}
	a.remember("searchin", a.absFrom(o.in))
	a.remember("searchtext", o.text)
	root := a.absFrom(o.in)
	var hits []hit
	needle := []byte(o.text)
	if !o.matchCase {
		needle = bytes.ToLower(needle)
	}
	err := a.runTask("Searching", func(t *task) error {
		n := 0
		return filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if t.Canceled() {
				return fsys.ErrCanceled
			}
			if p == root {
				return nil
			}
			if d.IsDir() {
				if !a.cfg.ShowHidden && strings.HasPrefix(d.Name(), ".") {
					return filepath.SkipDir
				}
				n++
				if n%50 == 0 {
					t.Status(p)
				}
				if o.folders && !o.dupes && o.text == "" && namePat.Match(d.Name()) {
					if info, err := d.Info(); err == nil {
						hits = append(hits, hit{path: p, mod: info.ModTime(), dir: true})
					}
				}
				if !o.sub {
					return filepath.SkipDir
				}
				return nil
			}
			if !a.cfg.ShowHidden && strings.HasPrefix(d.Name(), ".") {
				return nil
			}
			if !namePat.Match(d.Name()) || !d.Type().IsRegular() {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			if !since.IsZero() && info.ModTime().Before(since) ||
				minB >= 0 && info.Size() < minB || maxB >= 0 && info.Size() > maxB {
				return nil
			}
			h := hit{path: p, size: info.Size(), mod: info.ModTime()}
			if len(needle) > 0 {
				line, ok := grep(p, needle, !o.matchCase, t.Canceled)
				if !ok {
					return nil
				}
				h.line = line
			}
			hits = append(hits, h)
			if len(hits) >= maxHits && !o.dupes {
				return filepath.SkipAll
			}
			return nil
		})
	})
	if err == fsys.ErrCanceled && len(hits) == 0 {
		a.flash("Search canceled")
		return
	}
	if o.dupes {
		hits = a.duplicates(hits)
	}
	a.showHits(root, hits, o.dupes)
}

// grep reports whether a file contains needle, and the first line with it.
func grep(path string, needle []byte, fold bool, cancel func() bool) (string, bool) {
	f, err := fsys.OpenRegular(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 64<<10)
	for n := 0; ; n++ {
		line, err := r.ReadSlice('\n')
		if err == bufio.ErrBufferFull {
			// A very long line: test this piece and carry on.
			err = nil
		}
		hay := line
		if fold {
			hay = bytes.ToLower(line)
		}
		if bytes.Contains(hay, needle) {
			s := strings.TrimSpace(string(bytes.ToValidUTF8(line, []byte("?"))))
			return clip(s, 200), true
		}
		if err != nil {
			return "", false
		}
		if n%1000 == 0 && cancel() {
			return "", false
		}
	}
}

// duplicates keeps the files that share their content with another one,
// grouped together.
func (a *App) duplicates(hits []hit) []hit {
	bySize := map[int64][]hit{}
	for _, h := range hits {
		if !h.dir && h.size > 0 {
			bySize[h.size] = append(bySize[h.size], h)
		}
	}
	var out []hit
	grp := 0
	a.runTask("Comparing files", func(t *task) error {
		sizes := make([]int64, 0, len(bySize))
		for s, hs := range bySize {
			if len(hs) > 1 {
				sizes = append(sizes, s)
			}
		}
		sort.Slice(sizes, func(i, j int) bool { return sizes[i] > sizes[j] })
		for i, s := range sizes {
			if t.Canceled() {
				return fsys.ErrCanceled
			}
			t.Progress(int64(i), int64(len(sizes)))
			bySum := map[string][]hit{}
			var order []string
			for _, h := range bySize[s] {
				t.Status(h.path)
				sum, err := fsys.HashFile(h.path, "SHA256", t.Canceled)
				if err != nil {
					continue
				}
				if _, ok := bySum[sum]; !ok {
					order = append(order, sum)
				}
				bySum[sum] = append(bySum[sum], h)
			}
			for _, sum := range order {
				if g := bySum[sum]; len(g) > 1 {
					grp++
					for _, h := range g {
						h.grp = grp
						out = append(out, h)
					}
				}
			}
		}
		return nil
	})
	return out
}

// showHits lists search results: Enter goes to the file, F3 views, F4
// edits, Del deletes (to the trash), Space marks; Ctrl+S puts the marked
// (or all) results in the active panel as a plain list.
func (a *App) showHits(root string, hits []hit, dupes bool) {
	if len(hits) == 0 {
		a.flash("Nothing found")
		return
	}
	lb := &listBox{full: true, multi: true,
		footer: "Enter go to  F3 view  F4 edit  Del delete  Space mark  Esc close"}
	fill := func() {
		lb.items = lb.items[:0]
		w := a.lay.w - 34
		for i, h := range hits {
			rel, _ := filepath.Rel(root, h.path)
			size := commas(uint64(h.size))
			if h.dir {
				size = "<DIR>"
			}
			s := fmt.Sprintf("%-*s %12s  %s", w, clipLeft(rel, w), size, h.mod.Format("2006-01-02 15:04"))
			if h.line != "" {
				s = fmt.Sprintf("%-*s  %s", w/2, clipLeft(rel, w/2), h.line)
			}
			if dupes && (i == 0 || hits[i-1].grp != h.grp) && i > 0 {
				s = "─ " + s
			}
			lb.items = append(lb.items, s)
		}
		lb.title = fmt.Sprintf("Search results in %s: %d", clipLeft(root, 40), len(hits))
		if len(hits) >= maxHits {
			lb.title += " (stopped at the limit)"
		}
		if dupes {
			lb.title = fmt.Sprintf("Duplicate files in %s: %d in %d groups", clipLeft(root, 40), len(hits), hits[len(hits)-1].grp)
		}
	}
	fill()
	if dupes {
		lb.style = func(i int) (tcell.Style, bool) {
			if hits[i].grp%2 == 0 {
				return a.th.Side[a.hook].Title, true
			}
			return tcell.StyleDefault, false
		}
	}
	for {
		var act tcell.Key
		lb.keys = func(lb *listBox, ev *tcell.EventKey) int {
			switch ev.Key() {
			case tcell.KeyF3, tcell.KeyF4, tcell.KeyDelete:
				act = ev.Key()
				return lbDone
			}
			return lbPass
		}
		i := a.runList(lb)
		if i < 0 || i >= len(hits) {
			return
		}
		h := hits[i]
		switch act {
		case tcell.KeyF3:
			if !h.dir {
				a.viewFile(h.path)
			}
			continue
		case tcell.KeyF4:
			if !h.dir {
				a.edit(h.path)
			}
			continue
		case tcell.KeyDelete:
			var del []string
			var idx []int
			for _, j := range lb.marked() {
				del = append(del, hits[j].path)
				idx = append(idx, j)
			}
			if !a.confirm(fmt.Sprintf("Move %d items to the trash?", len(del)), "") {
				continue
			}
			op := opTrash
			if !a.cfg.UseTrash {
				op = opPermanent
			}
			a.deletePaths(del, op, 1)
			sort.Sort(sort.Reverse(sort.IntSlice(idx)))
			for _, j := range idx {
				if !fsys.Exists(hits[j].path) {
					hits = append(hits[:j], hits[j+1:]...)
				}
			}
			lb.marks = map[int]bool{}
			if len(hits) == 0 {
				return
			}
			fill()
			continue
		}
		a.goPath(h.path)
		return
	}
}
