package ui

import (
	"os"
	"path/filepath"
	"time"

	"github.com/colboycolinmeeks/kooperfile/internal/archive"
	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

// Panel is one side of the "stereo" display: a file window plus the
// sub-directory list that appears in the centre window while it is hooked.
type Panel struct {
	Dir     string
	Files   []fsys.Entry
	Dirs    []fsys.Entry
	Sort    fsys.SortMode
	Reverse bool
	Marked  map[string]bool // selected files and folders, by name
	Vol     fsys.Volume
	Err     error
	Total   int // files in the directory before filtering

	Quick   string       // quick filter (Ctrl+Y)
	quickP  fsys.Pattern //
	Filter  *panelFilter // Folder > Filter > Set filter (Alt+Y)
	OnlySel bool         // View > Only selected files (Ctrl+S)
	Plain   bool         // View > Plain view - files (Ctrl+B)

	fcur, ftop int // file window cursor and scroll
	dcur, dtop int // directory window cursor and scroll

	hist  []string // folder history (Alt+Down, Alt+Left/Right)
	hpos  int
	sizes map[string]int64 // folder sizes worked out by Space / Ctrl+F9
	saved []string         // Edit > Save selection

	arc     *arcView                       // the archive Dir is in, or nil
	openArc func(string) (*arcView, error) // reads an archive

	dirMod time.Time // directory mtime when last read, for auto-refresh
}

// panelFilter is the "Set filter" dialog's filter.
type panelFilter struct {
	Show, Hide   fsys.Pattern
	Newer, Older time.Duration // 0 = not used
	Folders      bool          // filter folder names too
}

func (f *panelFilter) match(e fsys.Entry, now time.Time) bool {
	if !f.Show.Empty() && !f.Show.Match(e.Name) {
		return false
	}
	if !f.Hide.Empty() && f.Hide.Match(e.Name) {
		return false
	}
	if f.Newer > 0 && now.Sub(e.ModTime) > f.Newer {
		return false
	}
	if f.Older > 0 && now.Sub(e.ModTime) < f.Older {
		return false
	}
	return true
}

func (f *panelFilter) String() string {
	s := f.Show.String()
	if h := f.Hide.String(); h != "" {
		if s != "" {
			s += " "
		}
		s += "~" + h
	}
	if s == "" {
		s = "date"
	}
	return s
}

func newPanel(dir string, sort fsys.SortMode) *Panel {
	return &Panel{Dir: dir, Sort: sort, Marked: map[string]bool{}, sizes: map[string]int64{}}
}

// filtered reports whether any filter hides entries.
func (p *Panel) filtered() bool { return p.Quick != "" || p.Filter != nil || p.OnlySel }

// load reads the directory, keeping the cursors on the same names when it
// can. It returns an error and leaves the panel alone if dir is unreadable.
func (p *Panel) load(dir string, showHidden bool) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	var l *fsys.Listing
	var arc *arcView
	var arcSizes map[string]int64
	if path, _, ok := archive.ArchivePath(abs); ok && p.openArc != nil {
		if arc, err = p.openArc(path); err != nil {
			return err
		}
		if l, arcSizes, err = arc.listing(abs, p.Plain, showHidden); err != nil {
			return err
		}
	} else if p.Plain {
		l = &fsys.Listing{Dir: abs}
		if fi, err := os.Stat(abs); err != nil {
			return err
		} else if !fi.IsDir() {
			return &os.PathError{Op: "open", Path: abs, Err: os.ErrInvalid}
		}
		files, err := fsys.WalkFiles(abs, showHidden, 50000)
		if err != nil {
			return err
		}
		l.Files = files
		if full, err := fsys.ReadDir(abs, showHidden); err == nil {
			l.Dirs = full.Dirs
		}
	} else if l, err = fsys.ReadDir(abs, showHidden); err != nil {
		return err
	}
	same := abs == p.Dir
	curFile, curDir := "", ""
	if same {
		if f, ok := p.curFile(); ok {
			curFile = f.Name
		}
		if d, ok := p.curDir(); ok {
			curDir = d.Name
		}
	} else {
		// Coming up out of a sub-directory: land on it in the dir list.
		if filepath.Dir(p.Dir) == abs {
			curDir = filepath.Base(p.Dir)
		}
		p.Marked = map[string]bool{}
		p.sizes = map[string]int64{}
		p.OnlySel = false
		p.fcur, p.ftop, p.dcur, p.dtop = 0, 0, 0, 0
	}
	p.Dir, p.arc = abs, arc
	if arc != nil {
		p.sizes = arcSizes
	}
	p.Total = len(l.Files)
	p.Files = p.applyFilters(l.Files, false)
	p.Dirs = p.applyFilters(l.Dirs, true)
	p.Err = nil
	fsys.Sort(p.Files, p.Sort, p.Reverse)
	p.Vol = fsys.VolumeInfo(abs)
	if fi, err := os.Stat(abs); err == nil {
		p.dirMod = fi.ModTime()
	}
	// Drop marks for entries that went away.
	present := make(map[string]bool, len(p.Files)+len(p.Dirs))
	for _, f := range p.Files {
		present[f.Name] = true
	}
	for _, d := range p.Dirs {
		present[d.Name] = true
	}
	for n := range p.Marked {
		if !present[n] {
			delete(p.Marked, n)
		}
	}
	if curFile != "" {
		p.fcur = indexOf(p.Files, curFile, p.fcur)
	}
	if curDir != "" {
		p.dcur = indexOf(p.Dirs, curDir, p.dcur)
	}
	p.clamp()
	return nil
}

// applyFilters keeps the entries that pass the quick filter, the set
// filter and "only selected". ".." always stays so the user can leave.
func (p *Panel) applyFilters(es []fsys.Entry, dirs bool) []fsys.Entry {
	if !p.filtered() {
		return es
	}
	now := time.Now()
	out := es[:0:0]
	for _, e := range es {
		keep := e.Name == ".."
		if !keep {
			keep = true
			if p.Quick != "" && !dirs && !p.quickP.Match(e.Name) {
				keep = false
			}
			if keep && p.Filter != nil && (!dirs || p.Filter.Folders) && !p.Filter.match(e, now) {
				keep = false
			}
			if keep && p.OnlySel && !dirs && !p.Marked[e.Name] {
				keep = false
			}
		}
		if keep {
			out = append(out, e)
		}
	}
	return out
}

// changed reports whether the directory was modified since it was read.
func (p *Panel) changed() bool {
	if p.Plain || p.arc != nil {
		return false // a whole tree or archive is too costly to watch
	}
	fi, err := os.Stat(p.Dir)
	return err == nil && !fi.ModTime().Equal(p.dirMod)
}

// visit records dir in the panel's history, dropping any forward entries.
func (p *Panel) visit(dir string) {
	if len(p.hist) > 0 && p.hist[p.hpos] == dir {
		return
	}
	if len(p.hist) > 0 {
		p.hist = p.hist[:p.hpos+1]
	}
	p.hist = append(p.hist, dir)
	if len(p.hist) > maxFolders {
		p.hist = p.hist[len(p.hist)-maxFolders:]
	}
	p.hpos = len(p.hist) - 1
}

func indexOf(es []fsys.Entry, name string, def int) int {
	for i, e := range es {
		if e.Name == name {
			return i
		}
	}
	return def
}

func (p *Panel) resort() {
	name := ""
	if f, ok := p.curFile(); ok {
		name = f.Name
	}
	fsys.Sort(p.Files, p.Sort, p.Reverse)
	p.fcur = indexOf(p.Files, name, 0)
	p.clamp()
}

func (p *Panel) clamp() {
	p.fcur = clampInt(p.fcur, 0, len(p.Files)-1)
	p.dcur = clampInt(p.dcur, 0, len(p.Dirs)-1)
}

func clampInt(v, lo, hi int) int {
	if v > hi {
		v = hi
	}
	if v < lo {
		v = lo
	}
	return v
}

func (p *Panel) curFile() (fsys.Entry, bool) {
	if p.fcur < 0 || p.fcur >= len(p.Files) {
		return fsys.Entry{}, false
	}
	return p.Files[p.fcur], true
}

func (p *Panel) curDir() (fsys.Entry, bool) {
	if p.dcur < 0 || p.dcur >= len(p.Dirs) {
		return fsys.Entry{}, false
	}
	return p.Dirs[p.dcur], true
}

func (p *Panel) path(name string) string {
	if name == ".." {
		return filepath.Dir(p.Dir)
	}
	return filepath.Join(p.Dir, name)
}

// markedPaths lists the selected folders, then the selected files, in
// display order.
func (p *Panel) markedPaths() []string {
	var out []string
	for _, d := range p.Dirs {
		if d.Name != ".." && p.Marked[d.Name] {
			out = append(out, p.path(d.Name))
		}
	}
	for _, f := range p.Files {
		if p.Marked[f.Name] {
			out = append(out, p.path(f.Name))
		}
	}
	return out
}

// markedCounts returns the number of selected files and folders and the
// bytes in the selected files (plus known folder sizes).
func (p *Panel) markedCounts() (files, dirs int, bytes int64) {
	for _, f := range p.Files {
		if p.Marked[f.Name] {
			files++
			bytes += f.Size
		}
	}
	for _, d := range p.Dirs {
		if d.Name != ".." && p.Marked[d.Name] {
			dirs++
			bytes += p.sizes[d.Name]
		}
	}
	return
}

// entry finds a listed file or folder by name.
func (p *Panel) entry(name string) (fsys.Entry, bool) {
	for _, l := range [][]fsys.Entry{p.Files, p.Dirs} {
		for _, e := range l {
			if e.Name == name {
				return e, true
			}
		}
	}
	return fsys.Entry{}, false
}

// scroll keeps cur visible in a window of rows lines.
func scroll(cur, top, rows int) int {
	if rows < 1 {
		return 0
	}
	if cur < top {
		top = cur
	}
	if cur >= top+rows {
		top = cur - rows + 1
	}
	if top < 0 {
		top = 0
	}
	return top
}
