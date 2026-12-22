package ui

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/colboycolinmeeks/kooperfile/internal/archive"
	"github.com/colboycolinmeeks/kooperfile/internal/config"
	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

// ---------------------------------------------------------------- drives and folders

// driveMenu is Alt+F1 / Alt+F2: the drives of the left or right panel.
// WIN-COMPAT: Windows drive letters become the places of fsys.Places
// (home, root, mounted volumes) on other systems.
func (a *App) driveMenu(s int) {
	var items []mItem
	for i, pl := range fsys.Places() {
		pl := pl
		text := pl.Label
		if i < 10 {
			text = fmt.Sprintf("&%d %s", (i+1)%10, pl.Label)
		}
		items = append(items, mItem{text: text, keys: clipLeft(pl.Path, 36),
			off: func() bool { return pl.Path == "" },
			do: func() {
				if a.single && s != a.hook {
					a.hook = s
				}
				a.chdir(s, pl.Path)
			}})
	}
	x := 2
	if s == 1 {
		x0, _ := a.sideFrame(1)
		x = max(x0, 0) + 2
	}
	a.popup(x, 2, items, false)
}

// newFolder is F7. "a|b" makes several folders and "a/b/c" a nested one,
// as in FreeCommander.
func (a *App) newFolder() {
	name, ok := a.input("New folder (a|b makes two folders, a/b/c nested ones):", "", inputOpts{title: "New folder"})
	if !ok || name == "" {
		return
	}
	var first string
	var errs []string
	for _, n := range strings.Split(name, "|") {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		path := a.absFrom(n)
		if err := os.MkdirAll(path, 0o755); err != nil {
			errs = append(errs, err.Error())
			continue
		}
		if first == "" {
			first = path
		}
	}
	a.reload()
	if len(errs) > 0 {
		a.errorBox("New folder", errs...)
	}
	if first != "" {
		if rel, err := filepath.Rel(a.cur().Dir, first); err == nil && !strings.HasPrefix(rel, "..") {
			a.focusOn(strings.SplitN(rel, string(filepath.Separator), 2)[0])
		}
	}
}

// gotoFolder is Alt+G. Tab completes folder names. A file name goes to
// its folder and puts the cursor on it.
func (a *App) gotoFolder() {
	p := a.cur()
	dir, ok := a.input("Go to folder (Tab completes):", p.Dir, inputOpts{title: "Go to folder", fresh: true,
		history: a.inputHist["goto"], complete: pathComplete(p.Dir, true)})
	if !ok || dir == "" {
		return
	}
	a.remember("goto", dir)
	if p.arc != nil && !filepath.IsAbs(dir) && !strings.HasPrefix(dir, "~") {
		dir = filepath.Join(p.Dir, dir) // within the archive
	}
	a.goPath(a.absFrom(dir))
}

// goPath shows path in the active panel: a folder is opened, a file's
// folder is opened with the cursor on it.
func (a *App) goPath(path string) {
	if _, inner, ok := archive.ArchivePath(path); ok && inner != "" {
		a.chdir(a.hook, path)
		return
	}
	fi, err := os.Stat(path)
	if err != nil {
		a.errorBox("Go to", err.Error())
		return
	}
	if fi.IsDir() {
		a.chdir(a.hook, path)
		return
	}
	if a.chdir(a.hook, filepath.Dir(path)) {
		a.focusOn(filepath.Base(path))
	}
}

// openInOther opens the folder under the cursor (or the active folder) in
// the other panel.
func (a *App) openInOther() {
	dir := a.cur().Dir
	if path, e, ok := a.target(); ok && e.IsDir {
		dir = path
	}
	if a.single {
		a.single = false
	}
	a.chdir(1-a.hook, dir)
}

func (a *App) goUp() {
	p := a.cur()
	parent := filepath.Dir(p.Dir)
	if parent == p.Dir {
		return
	}
	arc := p.arc
	if a.chdir(a.hook, parent) && arc != nil && p.arc == nil {
		a.focusOn(filepath.Base(arc.path))
	}
}

func (a *App) goRoot() {
	p := a.cur()
	root := filepath.VolumeName(p.Dir) + string(filepath.Separator)
	a.chdir(a.hook, root)
}

// completePath lists completions of the last path element of s.
func completePath(base, s string, dirsOnly bool) []string {
	typed := s
	p := s
	if p == "~" || strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(h, p[1:])
			if strings.HasSuffix(s, "/") {
				p += "/"
			}
		}
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(base, p)
		if strings.HasSuffix(s, "/") || s == "" {
			p += string(filepath.Separator)
		}
	}
	dir, prefix := filepath.Split(p)
	des, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	head := typed[:len(typed)-len(filepath.Base(typed))]
	if strings.HasSuffix(typed, "/") || typed == "" {
		head = typed
	}
	var out []string
	for _, de := range des {
		n := de.Name()
		if !strings.HasPrefix(strings.ToLower(n), strings.ToLower(prefix)) {
			continue
		}
		isDir := de.IsDir()
		if de.Type()&os.ModeSymlink != 0 {
			if fi, err := os.Stat(filepath.Join(dir, n)); err == nil {
				isDir = fi.IsDir()
			}
		}
		if dirsOnly && !isDir {
			continue
		}
		if strings.HasPrefix(n, ".") && !strings.HasPrefix(prefix, ".") {
			continue
		}
		c := head + n
		if isDir {
			c += string(filepath.Separator)
		}
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// ---------------------------------------------------------------- history

// historyMenu is Alt+Down: the folders visited in the active panel.
func (a *App) historyMenu() {
	p := a.cur()
	var items []mItem
	for i := len(p.hist) - 1; i >= 0; i-- {
		i := i
		items = append(items, mItem{text: clipLeft(p.hist[i], 60), check: func() bool { return i == p.hpos },
			do: func() { a.histGo(i) }})
	}
	if len(items) == 0 {
		return
	}
	a.popupAt(-1, -1, items)
}

// histMove is Alt+Left / Alt+Right.
func (a *App) histMove(d int) {
	p := a.cur()
	i := p.hpos + d
	if i < 0 || i >= len(p.hist) {
		return
	}
	a.histGo(i)
}

func (a *App) histGo(i int) {
	p := a.cur()
	if err := p.load(p.hist[i], a.cfg.ShowHidden); err != nil {
		a.arcError("History", err)
		p.hist = append(p.hist[:i], p.hist[i+1:]...)
		p.hpos = clampInt(p.hpos, 0, len(p.hist)-1)
		return
	}
	p.hpos = i
}

// ---------------------------------------------------------------- filters

// setFilter is Alt+Y: FreeCommander's "Set filter" dialog.
func (a *App) setFilter() {
	p := a.cur()
	show, hide, newer, older := "", "", "", ""
	folders := false
	if f := p.Filter; f != nil {
		show, hide, folders = f.Show.String(), f.Hide.String(), f.Folders
		if f.Newer > 0 {
			newer = fmt.Sprint(int(f.Newer.Hours() / 24))
		}
		if f.Older > 0 {
			older = fmt.Sprint(int(f.Older.Hours() / 24))
		}
	}
	var nf panelFilter
	days := func(s string) (time.Duration, error) {
		if strings.TrimSpace(s) == "" {
			return 0, nil
		}
		n, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil || n < 0 {
			return 0, fmt.Errorf("days must be a whole number")
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	if !a.form("Set filter", []field{
		fText("Show (e.g. *.go;*.md):", &show),
		fText("Hide (e.g. *.bak;*.tmp):", &hide),
		fText("Changed in the last ... days:", &newer),
		fText("Not changed for ... days:", &older),
		fCheck("Filter folders too", &folders),
	}, formOpts{width: 64, validate: func() string {
		var err error
		nf = panelFilter{Folders: folders}
		if nf.Show, err = fsys.ParsePattern(show, false); err != nil {
			return err.Error()
		}
		if nf.Hide, err = fsys.ParsePattern(hide, false); err != nil {
			return err.Error()
		}
		if nf.Newer, err = days(newer); err != nil {
			return err.Error()
		}
		if nf.Older, err = days(older); err != nil {
			return err.Error()
		}
		return ""
	}}) {
		return
	}
	if nf.Show.Empty() && nf.Hide.Empty() && nf.Newer == 0 && nf.Older == 0 {
		p.Filter = nil
	} else {
		p.Filter = &nf
	}
	a.refilter(p)
}

// quickFilter is Ctrl+Y: the list narrows as you type. Words match
// anywhere in the name; * and ? work as usual. Enter keeps the filter,
// Esc takes it away again.
func (a *App) quickFilter() {
	p := a.cur()
	old := p.Quick
	_, ok := a.input("Quick filter (Enter keeps it, Esc removes it):", p.Quick, inputOpts{
		bottom: true,
		live:   func(s string) { a.setQuick(s) },
	})
	if !ok {
		a.setQuick(old)
	}
}

// setQuick sets the active panel's quick filter.
func (a *App) setQuick(s string) {
	p := a.cur()
	pat, err := fsys.ParsePattern(s, true)
	if err != nil {
		return
	}
	p.Quick, p.quickP = strings.TrimSpace(s), pat
	if pat.Empty() {
		p.Quick = ""
	}
	a.refilter(p)
}

// refilter reloads a panel after its filters changed.
func (a *App) refilter(p *Panel) {
	if err := p.load(p.Dir, a.cfg.ShowHidden); err != nil {
		a.errorBox("Filter", err.Error())
	}
}

func (a *App) filterOff() {
	p := a.cur()
	p.Quick, p.quickP, p.Filter, p.OnlySel = "", fsys.Pattern{}, nil, false
	a.refilter(p)
}

// toggleOnlySelected is Ctrl+S.
func (a *App) toggleOnlySelected() {
	p := a.cur()
	if !p.OnlySel && len(p.Marked) == 0 {
		a.flash("Select some files first")
		return
	}
	p.OnlySel = !p.OnlySel
	a.refilter(p)
}

// ---------------------------------------------------------------- folder sizes

// folderSizes is Alt+F9: the size of every folder in the active panel.
func (a *App) folderSizes() {
	p := a.cur()
	var paths []string
	for _, d := range p.Dirs {
		if d.Name != ".." {
			paths = append(paths, p.path(d.Name))
		}
	}
	a.sizeOf(paths)
}

// selectedFolderSizes is Ctrl+F9.
func (a *App) selectedFolderSizes() {
	var dirs []string
	for _, s := range a.selection() {
		if fi, err := os.Stat(s); err == nil && fi.IsDir() {
			dirs = append(dirs, s)
		}
	}
	a.sizeOf(dirs)
}

// sizeOf works out folder sizes in the background; the file and centre
// windows show them in place of <DIR>.
func (a *App) sizeOf(dirs []string) {
	if len(dirs) == 0 {
		return
	}
	if p := a.cur(); p.arc != nil { // known from the start
		if len(dirs) == 1 {
			a.flash(filepath.Base(dirs[0]) + ": " + human(p.sizes[filepath.Base(dirs[0])]))
		}
		return
	}
	sizes := map[string]int64{}
	var total int64
	var files int
	err := a.runTask("Size of folders", func(t *task) error {
		for i, d := range dirs {
			if t.Canceled() {
				return fsys.ErrCanceled
			}
			t.Status(d)
			t.Progress(int64(i), int64(len(dirs)))
			n, b := fsys.TreeSize(d, t.Canceled)
			if t.Canceled() {
				return fsys.ErrCanceled // a part of the size is no use
			}
			sizes[d] = b
			files += n
			total += b
		}
		return nil
	})
	for d, b := range sizes {
		for _, p := range a.panels {
			if filepath.Dir(d) == p.Dir {
				p.sizes[filepath.Base(d)] = b
			}
		}
	}
	if errors.Is(err, fsys.ErrCanceled) {
		a.flash("Canceled")
	} else if len(dirs) == 1 {
		a.flash(fmt.Sprintf("%s: %s in %d files", filepath.Base(dirs[0]), human(total), files))
	} else {
		a.flash(fmt.Sprintf("%d folders: %s in %d files", len(sizes), human(total), files))
	}
}

// ---------------------------------------------------------------- file list

// makeFileList is Folder > Make folder/file list: a text file listing the
// active folder.
func (a *App) makeFileList() {
	p := a.cur()
	target := filepath.Join(a.other().realDir(), "filelist.txt")
	sub, full, details := false, false, true
	if !a.form("Make folder/file list", []field{
		fText("Write the list to:", &target),
		fCheck("Include subfolders", &sub),
		fCheck("Full paths", &full),
		fCheck("Size and date", &details),
	}, formOpts{width: 64}) {
		return
	}
	dst := a.absFrom(target)
	if !a.replaceOK(dst) {
		return
	}
	f, err := os.Create(dst)
	if err != nil {
		a.errorBox("File list", err.Error())
		return
	}
	w := bufio.NewWriter(f)
	n := 0
	line := func(rel string, fi os.FileInfo) {
		name := rel
		if full {
			name = filepath.Join(p.Dir, rel)
		}
		if fi.IsDir() {
			name += string(filepath.Separator)
		}
		if details {
			size := fmt.Sprint(fi.Size())
			if fi.IsDir() {
				size = "<DIR>"
			}
			fmt.Fprintf(w, "%-60s %12s  %s\n", name, size, fi.ModTime().Format("2006-01-02 15:04"))
		} else {
			fmt.Fprintln(w, name)
		}
		n++
	}
	if sub {
		_ = filepath.Walk(p.Dir, func(path string, fi os.FileInfo, err error) error {
			if err != nil || path == p.Dir || path == dst {
				return nil
			}
			if !a.cfg.ShowHidden && strings.HasPrefix(fi.Name(), ".") {
				if fi.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			rel, _ := filepath.Rel(p.Dir, path)
			line(rel, fi)
			return nil
		})
	} else {
		for _, l := range [][]fsys.Entry{p.Dirs, p.Files} {
			for _, e := range l {
				if e.Name == ".." {
					continue
				}
				if fi, err := os.Stat(p.path(e.Name)); err == nil && p.path(e.Name) != dst {
					line(e.Name, fi)
				}
			}
		}
	}
	err = w.Flush()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	a.reload()
	if err != nil {
		a.errorBox("File list", err.Error())
		return
	}
	a.flash(fmt.Sprintf("%d entries written to %s", n, dst))
}

// ---------------------------------------------------------------- favorites

// favoritesPopup is Alt+Up / Alt+F.
func (a *App) favoritesPopup() { a.popupAt(-1, -1, a.favoritesMenu()) }

// openFavorite opens a favorite folder; a favorite that names both panels
// sets both.
func (a *App) openFavorite(f config.Favorite) {
	if _, _, ok := archive.ArchivePath(f.Path); ok {
		a.chdir(a.hook, f.Path)
	} else {
		a.goPath(f.Path)
	}
	if f.Other != "" {
		a.single = false
		a.chdir(1-a.hook, f.Other)
	}
}

// addFavorite adds the active folder (and with both, the other panel's).
func (a *App) addFavorite(both bool) {
	f := config.Favorite{Path: a.cur().Dir}
	if both {
		f.Other = a.other().Dir
	}
	name, ok := a.input("Name of the favorite:", filepath.Base(f.Path), inputOpts{title: "Favorite", fresh: true})
	if !ok {
		return
	}
	if name == "" {
		name = filepath.Base(f.Path)
	}
	f.Name = name
	a.cfg.Favorites = append(a.cfg.Favorites, f)
	a.saveFavorites()
}

// addFavoriteSelected adds every selected item as a favorite.
func (a *App) addFavoriteSelected() {
	for _, p := range a.selection() {
		a.cfg.Favorites = append(a.cfg.Favorites, config.Favorite{Name: filepath.Base(p), Path: p})
	}
	a.saveFavorites()
}

func (a *App) saveFavorites() {
	if err := a.saveConfig(); err != nil {
		a.errorBox("Favorites", err.Error())
		return
	}
	a.flash(fmt.Sprintf("%d favorites saved", len(a.cfg.Favorites)))
}

// editFavorites is Favorites > Edit: Enter opens, F2 renames, F4 changes
// the folder, Del removes, Ctrl+Up/Ctrl+Down move.
func (a *App) editFavorites() {
	lb := &listBox{title: "Favorites", width: 60,
		footer: "Enter open  F2 name  F4 folder  Del remove  Ctrl+↑↓ move"}
	fill := func() {
		lb.items = lb.items[:0]
		for _, f := range a.cfg.Favorites {
			s := fmt.Sprintf("%-20s %s", clip(f.Name, 20), f.Path)
			if f.Other != "" {
				s += " | " + f.Other
			}
			lb.items = append(lb.items, s)
		}
	}
	fill()
	changed := false
	lb.keys = func(lb *listBox, ev *tcell.EventKey) int {
		fs := a.cfg.Favorites
		i := lb.cur
		if i < 0 || i >= len(fs) {
			return lbPass
		}
		ctrl := ev.Modifiers()&tcell.ModCtrl != 0
		switch {
		case ev.Key() == tcell.KeyDelete:
			a.cfg.Favorites = append(fs[:i], fs[i+1:]...)
		case ev.Key() == tcell.KeyF2:
			if n, ok := a.input("Name:", fs[i].Name, inputOpts{title: "Favorite"}); ok && n != "" {
				fs[i].Name = n
			}
		case ev.Key() == tcell.KeyF4:
			if n, ok := a.input("Folder:", fs[i].Path, inputOpts{title: "Favorite", complete: pathComplete(a.cur().Dir, true)}); ok && n != "" {
				fs[i].Path = a.absFrom(n)
			}
		case ctrl && ev.Key() == tcell.KeyUp && i > 0:
			fs[i], fs[i-1] = fs[i-1], fs[i]
			lb.cur--
		case ctrl && ev.Key() == tcell.KeyDown && i < len(fs)-1:
			fs[i], fs[i+1] = fs[i+1], fs[i]
			lb.cur++
		default:
			return lbPass
		}
		changed = true
		fill()
		return lbNone
	}
	i := a.runList(lb)
	if changed {
		a.saveFavorites()
	}
	if i >= 0 && i < len(a.cfg.Favorites) {
		a.openFavorite(a.cfg.Favorites[i])
	}
}

// ---------------------------------------------------------------- view

// cycleView is F9: dates, times, comments.
func (a *App) cycleView() {
	a.view = (a.view + 1) % viewModes
	a.flash("File windows show " + [...]string{"dates", "times", "comments"}[a.view])
}

// sortBy is Ctrl+F3..F6: choosing the same order again reverses it.
func (a *App) sortBy(m fsys.SortMode) {
	p := a.cur()
	if p.Sort == m {
		p.Reverse = !p.Reverse
	} else {
		p.Sort, p.Reverse = m, false
	}
	p.resort()
}

func (a *App) toggleHidden() {
	a.cfg.ShowHidden = !a.cfg.ShowHidden
	a.reload()
}

// togglePlain is Ctrl+B: every file below the folder in one flat list.
func (a *App) togglePlain() {
	p := a.cur()
	p.Plain = !p.Plain
	a.refilter(p)
}

// toggleDual is F10: one or two file windows.
func (a *App) toggleDual() { a.single = !a.single }

// toggleQuickView is Ctrl+Q: the other side shows the file under the
// cursor.
func (a *App) toggleQuickView() {
	a.qv.drop()
	a.quickView = !a.quickView
	if a.quickView {
		a.single = false
	}
}

func (a *App) refresh() {
	a.reload()
	a.flash("Refreshed")
}

// swapPanels is Ctrl+U.
func (a *App) swapPanels() {
	a.panels[0], a.panels[1] = a.panels[1], a.panels[0]
	a.hook = 1 - a.hook
}

// sameFolder is Ctrl+E: the other panel shows the active folder.
func (a *App) sameFolder() { a.chdir(1-a.hook, a.cur().Dir) }

// resetView takes away filters and goes back to the default view.
func (a *App) resetView() {
	for _, p := range a.panels {
		p.Quick, p.quickP, p.Filter, p.OnlySel, p.Plain = "", fsys.Pattern{}, nil, false, false
		p.Sort, p.Reverse = fsys.SortName, false
	}
	a.view, a.quickView, a.single = viewDate, false, false
	a.reload()
}

// toggleDisplay is F11.
// DOS-COMPAT: Stereo Shell switched between 25, 43 and 50 line text modes.
// A terminal's size belongs to the terminal, so Kooper File toggles
// between the classic 80x25 page and filling the whole terminal.
func (a *App) toggleDisplay() {
	a.opt.Display = "" // the user's choice replaces --classic or --full
	if a.cfg.Display == config.DisplayClassic {
		a.cfg.Display = config.DisplayFull
	} else {
		a.cfg.Display = config.DisplayClassic
	}
	a.relayout()
	a.scr.Sync()
}
