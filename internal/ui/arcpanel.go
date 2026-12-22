package ui

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/colboycolinmeeks/kooperfile/internal/archive"
	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

// An archive opens as a folder: the panel's Dir is then a path such as
// /home/me/a.zip/docs. The operating system knows no such path, so a command
// that does not know about archives fails and cannot touch another file.
// Those in notInArchive are switched off.

// arcView is an archive that has been read. It does not change once made.
type arcView struct {
	path  string
	mod   time.Time
	size  int64
	items []archive.Item
	tree  *archive.Tree
}

// notInArchive lists the commands that need real files.
var notInArchive = func() map[string]bool {
	m := map[string]bool{}
	for _, id := range strings.Fields(`openwith edit newfile movedlg move wipe rename multirename comparefiles
		pack unpack update openarchive checksums verify split combine attributes permissions print comment
		cut copyclip paste newfolder filelist compare sync`) {
		m[id] = true
	}
	return m
}()

// blocked says why a command cannot run now, or "".
func (a *App) blocked(id string) string {
	if notInArchive[id] && a.panels[0] != nil {
		if a.cur().arc != nil {
			return "Not possible inside an archive: copy the files out first (F5)"
		}
		if (id == "compare" || id == "sync" || id == "comparefiles") && a.other().arc != nil {
			return "Not possible while the other panel shows an archive"
		}
	}
	return ""
}

// realDir is the panel's folder or, in an archive, the folder of the archive.
func (p *Panel) realDir() string {
	if p.arc != nil {
		return filepath.Dir(p.arc.path)
	}
	return p.Dir
}

// node returns what the panel's archive has at a full path.
func (v *arcView) node(full string) *archive.Node {
	rel, err := filepath.Rel(v.path, full)
	if err != nil {
		return nil
	}
	c, ok := archive.Clean(filepath.ToSlash(rel))
	if !ok {
		return nil
	}
	return v.tree.Get(c)
}

// readArc returns the archive at path, reading it when it is new or changed.
func (a *App) readArc(path string) (*arcView, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	for _, v := range []*arcView{a.panels[0].arc, a.panels[1].arc, a.lastArc} {
		if v != nil && v.path == path && v.mod.Equal(fi.ModTime()) && v.size == fi.Size() {
			return v, nil
		}
	}
	items, err := a.listArchive(path)
	if err != nil {
		return nil, err
	}
	a.lastArc = &arcView{path: path, mod: fi.ModTime(), size: fi.Size(), items: items, tree: archive.NewTree(items)}
	return a.lastArc, nil
}

// listing shows folder dir of the archive the way fsys.ReadDir does, or
// with plain every file under it.
func (v *arcView) listing(dir string, plain, hidden bool) (*fsys.Listing, map[string]int64, error) {
	n := v.node(dir)
	if n == nil || !n.IsDir {
		return nil, nil, &fs.PathError{Op: "open", Path: dir, Err: fs.ErrNotExist}
	}
	l := &fsys.Listing{Dir: dir, Dirs: []fsys.Entry{{Name: "..", IsDir: true}}}
	sizes := map[string]int64{}
	entry := func(k *archive.Node, name string) fsys.Entry {
		e := fsys.Entry{Name: name, ModTime: k.ModTime, Mode: k.Mode, IsDir: k.IsDir,
			IsLink: k.Mode&os.ModeSymlink != 0, Hidden: strings.HasPrefix(k.Name, ".")}
		if !k.IsDir {
			e.Size = k.Size
		}
		return e
	}
	for _, k := range n.Kids {
		e := entry(k, k.Name)
		switch {
		case e.Hidden && !hidden:
		case k.IsDir:
			l.Dirs = append(l.Dirs, e)
			_, sizes[k.Name] = k.Sum()
		case !plain:
			l.Files = append(l.Files, e)
		}
	}
	if plain {
		var walk func(d *archive.Node, prefix string)
		walk = func(d *archive.Node, prefix string) {
			for _, k := range d.Kids {
				if strings.HasPrefix(k.Name, ".") && !hidden {
					continue
				}
				if k.IsDir {
					walk(k, prefix+k.Name+string(filepath.Separator))
				} else {
					l.Files = append(l.Files, entry(k, prefix+k.Name))
				}
			}
		}
		walk(n, "")
	}
	fsys.SortDirs(l.Dirs)
	return l, sizes, nil
}

// enterArchive is Enter or Ctrl+PgDn on an archive.
func (a *App) enterArchive(path string) {
	if !a.chdir(a.hook, path) {
		return
	}
	p := a.cur()
	if len(p.Files) == 0 && len(p.Dirs) > 1 {
		a.foc = focusDirs
	}
	if p.arc != nil && p.arc.tree.Unsafe > 0 {
		a.flash(fmt.Sprintf("%d members with unsafe names are left out; F3 on the archive lists them", p.arc.tree.Unsafe))
	}
}

// viewMember shows a file of an archive in the viewer.
func (a *App) viewMember(arc, name string) {
	var data []byte
	err := a.runTask("Reading "+name, func(t *task) error {
		var err error
		data, err = archive.ReadMember(arc, name, maxView, t.Canceled)
		return err
	})
	if errors.Is(err, fsys.ErrCanceled) {
		return
	}
	if err != nil {
		a.errorBox("View", err.Error())
		return
	}
	a.viewer(arc+" : "+name, data, false)
}

// arcProperties is Alt+Enter in an archive.
func (a *App) arcProperties(sel []string) {
	v := a.cur().arc
	var files, dirs int
	var bytes int64
	for _, p := range sel {
		if n := v.node(p); n != nil {
			f, b := n.Sum()
			files += f
			bytes += b
			dirs += boolInt(n.IsDir)
		}
	}
	size := fmt.Sprintf("%s (%s bytes)", human(bytes), commas(uint64(max(bytes, 0))))
	if n := v.node(sel[0]); len(sel) == 1 && n != nil {
		lines := []string{"Name:      " + n.Name, "Archive:   " + v.path, "Folder:    /" + strings.TrimPrefix(path.Dir(n.Path), ".")}
		if n.IsDir {
			lines = append(lines, fmt.Sprintf("Contains:  %d files", files))
		}
		lines = append(lines, "Size:      "+size)
		if !n.ModTime.IsZero() {
			lines = append(lines, "Modified:  "+n.ModTime.Format("2006-01-02 15:04:05"))
		}
		a.info("Properties", append(lines, "Mode:      "+n.Mode.String())...)
		return
	}
	a.info("Properties", fmt.Sprintf("%d items selected in %s", len(sel), a.cur().Dir),
		fmt.Sprintf("Contains: %d files, %d folders", files, dirs), "Size:     "+size)
}

// deleteFromArchive is Del in an archive.
func (a *App) deleteFromArchive(sel []string) {
	v := a.cur().arc
	if !archive.Detect(v.path).Writable() {
		a.errorBox("Delete", "archives of this kind can only be read")
		return
	}
	names := map[string]bool{}
	for _, p := range sel {
		if n := v.node(p); n != nil {
			n.Walk(func(k *archive.Node) {
				for _, r := range k.Raw {
					names[r] = true
				}
			})
		}
	}
	what := clip(filepath.Base(sel[0]), 30)
	if len(sel) > 1 {
		what = fmt.Sprintf("%d items", len(sel))
	}
	if !a.confirm("Delete "+what+" from "+clip(filepath.Base(v.path), 30)+"?", "This cannot be undone") {
		return
	}
	err := a.runTask("Deleting from "+filepath.Base(v.path), func(t *task) error {
		_, err := archive.Delete(v.path, names, archive.Monitor{Cancel: t.Canceled})
		return err
	})
	if err == nil {
		for _, p := range sel {
			a.unmark(p)
		}
	}
	a.reload()
	switch {
	case errors.Is(err, fsys.ErrCanceled):
		a.flash("Canceled: nothing deleted")
	case err != nil:
		a.errorBox("Delete", err.Error())
	default:
		a.flash(fmt.Sprintf("%d items deleted from the archive", len(sel)))
	}
}

// ---------------------------------------------------------------- copying

// arcTransfer handles a copy job from or into an archive. It returns false
// when target and the sources are ordinary paths.
func (a *App) arcTransfer(x xfer, target string) bool {
	trailing := strings.HasSuffix(target, "/") || strings.HasSuffix(target, `\`)
	dest := a.absFrom(strings.TrimSpace(target))
	src, _, out := archive.ArchivePath(x.srcs[0])
	dst, inner, in := archive.ArchivePath(dest)
	if in && inner == "" && !trailing {
		// The name of an archive file: replace or copy over the file, unless
		// a panel shows it as a folder.
		in = a.panels[0].Dir == dest || a.panels[1].Dir == dest
	}
	verb := "Copy"
	if x.move {
		verb = "Move"
	}
	switch {
	case !out && !in:
		return false
	case x.move:
		a.errorBox(verb, "files can be copied into and out of an archive, not moved; Pack (Alt+F5) has \"Move to archive\"")
	case out && in:
		a.errorBox(verb, "files cannot go from one archive to another at once: copy them to a folder first")
	case out:
		a.copyOut(src, x, dest, trailing)
	default:
		a.copyIn(dst, inner, x, trailing)
	}
	return true
}

// arcCopy is one file on its way into or out of an archive.
type arcCopy struct {
	to    string // slash separated, from the target folder
	size  int64
	mod   time.Time
	there bool // the target has a file of that name, of this size and date:
	tSize int64
	tMod  time.Time
}

// pickCopies decides which files to copy when some exist, giving new names
// where the mode asks for them. It returns false when the user stops.
func (a *App) pickCopies(cs []*arcCopy, mode int, taken func(string) bool) (keep []bool, ok bool) {
	n := 0
	first := ""
	for _, c := range cs {
		if c.there {
			if n == 0 {
				first = c.to
			}
			n++
		}
	}
	if n > 0 && mode == overAsk {
		q := fmt.Sprintf("%d of the files exist. Replace them?", n)
		if n == 1 {
			q = clip(path.Base(first), a.lay.w-24) + " exists. Replace it?"
		}
		switch a.lineAsk(q, "[Y]es  [N]o, keep  (Enter = no, Esc = stop)", first, "yn", 'n') {
		case 'y':
			mode = overAll
		case 'n':
			mode = overSkip
		default:
			return nil, false
		}
	}
	used := map[string]bool{}
	for _, c := range cs {
		used[c.to] = true
	}
	for _, c := range cs {
		k := true
		if c.there {
			switch mode {
			case overSkip:
				k = false
			case overOlder:
				k = c.tMod.Before(c.mod)
			case overSmaller:
				k = c.tSize < c.size
			case overRename:
				ext := path.Ext(c.to)
				if strings.HasPrefix(path.Base(c.to), ".") && strings.Count(path.Base(c.to), ".") == 1 {
					ext = ""
				}
				stem := strings.TrimSuffix(c.to, ext)
				for i := 2; used[c.to] || taken(c.to); i++ {
					c.to = fmt.Sprintf("%s(%d)%s", stem, i, ext)
				}
				used[c.to] = true
			}
		}
		keep = append(keep, k)
	}
	return keep, true
}

// copyOut unpacks the files and folders x.srcs of an archive to dest.
func (a *App) copyOut(arc string, x xfer, dest string, trailing bool) {
	v, err := a.readArc(arc)
	if err != nil {
		a.arcError("Copy", err)
		return
	}
	dir, newName := dest, ""
	if fi, err := os.Stat(dest); err != nil || !fi.IsDir() {
		pfi, perr := os.Stat(filepath.Dir(dest))
		switch {
		case len(x.srcs) == 1 && !trailing && perr == nil && pfi.IsDir():
			dir, newName = filepath.Dir(dest), filepath.Base(dest)
		case err == nil:
			a.errorBox("Copy", dest+" is not a folder")
			return
		case !a.yes("The folder "+clipLeft(dest, a.lay.w-42)+" does not exist. Create it?", ""):
			return
		default:
			if err := os.MkdirAll(dest, 0o755); err != nil {
				a.errorBox("Create folder", err.Error())
				return
			}
		}
	}
	names := map[string]string{} // member -> path under dir
	var files []*arcCopy
	var nodes []*archive.Node
	var errs []string
	for _, s := range x.srcs {
		n := v.node(s)
		if n == nil {
			errs = append(errs, filepath.Base(s)+" is no longer in the archive")
			continue
		}
		base := n.Name
		if newName != "" {
			base = newName
		}
		n.Walk(func(k *archive.Node) {
			to := base + strings.TrimPrefix(k.Path, n.Path)
			if k.IsDir {
				if x.filter.Empty() {
					for _, r := range k.Raw {
						names[r] = to
					}
				}
				return
			}
			if !x.filter.Empty() && !x.filter.Match(k.Name) {
				return
			}
			c := &arcCopy{to: to, size: k.Size, mod: k.ModTime}
			if fi, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(to))); err == nil {
				c.there, c.tSize, c.tMod = true, fi.Size(), fi.ModTime()
			}
			files = append(files, c)
			nodes = append(nodes, k)
		})
	}
	keep, ok := a.pickCopies(files, x.mode, func(to string) bool {
		return fsys.Exists(filepath.Join(dir, filepath.FromSlash(to)))
	})
	if !ok {
		return
	}
	for i, k := range nodes {
		if keep[i] {
			for _, r := range k.Raw {
				names[r] = files[i].to
			}
		}
	}
	want := func(raw string) bool { _, ok := names[raw]; return ok }
	total := archive.Total(v.items, want)
	if !a.sizeOK(arc, dir, total) {
		return
	}
	n := 0
	if len(names) > 0 {
		err = a.runTask("Copying from "+filepath.Base(arc), func(t *task) error {
			t.Status(arc)
			var err error
			n, err = archive.ExtractAs(arc, dir, func(raw string) (string, bool) { to, ok := names[raw]; return to, ok },
				archive.Monitor{Max: total, Cancel: t.Canceled, Progress: func(done int64) { t.Progress(done, total) }})
			return err
		})
	}
	a.arcDone(x, n, err, errs)
}

// copyIn adds files and folders to folder inner of an archive.
func (a *App) copyIn(arc, inner string, x xfer, trailing bool) {
	if !archive.Detect(arc).Writable() {
		a.errorBox("Copy", "archives of this kind can only be read")
		return
	}
	v, err := a.readArc(arc)
	if err != nil {
		a.arcError("Copy", err)
		return
	}
	switch n := v.tree.Get(inner); {
	case n == nil && !trailing:
		a.errorBox("Copy", "the archive has no folder "+inner+"; end the name with / to make it")
		return
	case n != nil && !n.IsDir:
		a.errorBox("Copy", inner+" is a file in the archive, not a folder")
		return
	}
	var srcs []archive.Source
	var files []*arcCopy
	var errs []string
	err = a.runTask("Reading", func(t *task) error {
		for _, s := range x.srcs {
			if fsys.InsideDir(arc, s) {
				errs = append(errs, filepath.Base(s)+": the archive is inside it")
				continue
			}
			ss, skipped, err := archive.Collect(filepath.Dir(s), []string{s}, t.Canceled)
			if errors.Is(err, fsys.ErrCanceled) {
				return err
			}
			if err != nil {
				errs = append(errs, err.Error())
				continue
			}
			for _, p := range skipped {
				errs = append(errs, filepath.Base(p)+" cannot be stored in an archive")
			}
			for _, src := range ss {
				folder := strings.HasSuffix(src.Name, "/")
				if !x.filter.Empty() && (folder || !x.filter.Match(path.Base(src.Name))) {
					continue
				}
				c := &arcCopy{to: path.Join(inner, src.Name)}
				if !folder {
					if fi, err := os.Lstat(src.Path); err == nil {
						c.size, c.mod = fi.Size(), fi.ModTime()
					}
					if n := v.tree.Get(c.to); n != nil && !n.IsDir {
						c.there, c.tSize, c.tMod = true, n.Size, n.ModTime
					}
				}
				srcs = append(srcs, src)
				files = append(files, c)
			}
		}
		return nil
	})
	if err != nil {
		a.arcError("Copy", err)
		return
	}
	keep, ok := a.pickCopies(files, x.mode, func(to string) bool { return v.tree.Get(to) != nil })
	if !ok {
		return
	}
	var add []archive.Source
	var total int64
	n := 0
	for i, s := range srcs {
		if !keep[i] {
			continue
		}
		if strings.HasSuffix(s.Name, "/") {
			s.Name = files[i].to + "/"
		} else {
			s.Name = files[i].to
			total += files[i].size
			n++
		}
		add = append(add, s)
	}
	if len(add) > 0 {
		err = a.runTask("Copying to "+filepath.Base(arc), func(t *task) error {
			t.Status(arc)
			return archive.Add(arc, add, archive.Monitor{Cancel: t.Canceled, Progress: func(done int64) { t.Progress(min(done, total), total) }})
		})
		if err != nil {
			n = 0
		}
	}
	a.arcDone(x, n, err, errs)
}

// arcError reports why an archive could not be read; a cancel is no error.
func (a *App) arcError(title string, err error) {
	if errors.Is(err, fsys.ErrCanceled) {
		a.flash("Canceled")
		return
	}
	a.errorBox(title, err.Error())
}

// arcDone ends a copy from or into an archive.
func (a *App) arcDone(x xfer, n int, err error, errs []string) {
	canceled := errors.Is(err, fsys.ErrCanceled)
	if err != nil && !canceled {
		errs = append(errs, err.Error())
	}
	if len(errs) == 0 && !canceled {
		for _, s := range x.srcs {
			a.unmark(s)
		}
	}
	a.reload()
	switch {
	case len(errs) > 0:
		a.errorBox("Copy", errs...)
	case canceled:
		a.flash(fmt.Sprintf("Canceled after %d files", n))
	default:
		a.flash(fmt.Sprintf("%d files copied", n))
	}
}

// ---------------------------------------------------------------- test and update

// testArchives is File > Test archive: read the selected archives (or the
// one the panel is in) to the end.
func (a *App) testArchives() {
	var arcs []string
	if v := a.cur().arc; v != nil {
		arcs = []string{v.path}
	} else {
		for _, s := range a.selection() {
			if a.isArchive(s) || archive.Detect(s) != archive.None {
				arcs = append(arcs, s)
			}
		}
	}
	if len(arcs) == 0 {
		a.flash("No archive selected")
		return
	}
	var errs []string
	good, files, outside := 0, 0, 0
	err := a.runTask("Testing", func(t *task) error {
		for _, arc := range arcs {
			if archive.Detect(arc) == archive.None {
				continue
			}
			t.Status(arc)
			n, err := archive.Test(arc, archive.Monitor{Cancel: t.Canceled, Progress: func(done int64) { t.Progress(done, 0) }})
			if errors.Is(err, fsys.ErrCanceled) {
				return err
			}
			if err != nil {
				errs = append(errs, filepath.Base(arc)+": "+err.Error())
				continue
			}
			good++
			files += n
		}
		return nil
	})
	if err == nil {
		for _, arc := range arcs {
			if archive.Detect(arc) != archive.None {
				continue
			}
			ar, _ := a.cfg.Archiver(archiveExt(arc))
			if ar.Test == "" || !toolPresent(ar.Test) {
				errs = append(errs, filepath.Base(arc)+": no test program for ."+archiveExt(arc)+" is installed")
				continue
			}
			outside++ // the program itself shows how it went
			if err := a.runForeground(a.shellCmd(a.arcCmd(ar.Test, arc, filepath.Dir(arc), nil)), filepath.Dir(arc), true); err != nil {
				errs = append(errs, filepath.Base(arc)+": "+err.Error())
			}
		}
	}
	switch {
	case len(errs) > 0:
		a.errorBox("Test archive", errs...)
	case err != nil:
		a.flash("Canceled")
	case good > 0:
		a.flash(fmt.Sprintf("No errors: %d files in %d archive(s) read", files, good))
	case outside > 0:
		a.flash(fmt.Sprintf("%d archive(s) tested", outside))
	}
}

// updateArchive is File > Update archive: add the selected files that are
// new, or newer than in the archive.
func (a *App) updateArchive() {
	sel := a.selection()
	if len(sel) == 0 {
		return
	}
	base := a.cur().Dir
	target := filepath.Join(a.other().realDir(), filepath.Base(base)+".zip")
	if v := a.other().arc; v != nil {
		target = v.path
	} else if f, ok := a.other().curFile(); ok && a.isArchive(f.Name) {
		target = a.other().path(f.Name)
	}
	fresh := false
	if !a.form("Update archive", []field{
		fText("Archive:", &target),
		fCheck("Only files that are in the archive already", &fresh),
		fLabel("Files that are not newer than in the archive are left out."),
	}, formOpts{ok: "Update", width: 70, validate: func() string {
		if strings.TrimSpace(target) == "" {
			return "enter the archive"
		}
		return ""
	}}) {
		return
	}
	arc := a.absFrom(strings.TrimSpace(target))
	for _, s := range sel {
		if fsys.InsideDir(arc, s) || arc == s {
			a.errorBox("Update archive", filepath.Base(s)+": the archive is inside it")
			return
		}
	}
	if !fsys.Exists(arc) && (fresh || !a.yes(clip(filepath.Base(arc), a.lay.w-34)+" does not exist. Create it?", arc)) {
		if fresh {
			a.errorBox("Update archive", arc+" does not exist")
		}
		return
	}
	if !archive.Detect(arc).Writable() {
		a.updateOutside(arc, base, sel, fresh)
		return
	}
	var errs []string
	n := 0
	err := a.runTask("Updating "+filepath.Base(arc), func(t *task) error {
		t.Status(arc)
		srcs, skipped, err := archive.Collect(base, sel, t.Canceled)
		if err != nil {
			return err
		}
		for _, p := range skipped {
			errs = append(errs, filepath.Base(p)+" cannot be stored in an archive")
		}
		n, err = archive.Update(arc, srcs, fresh, archive.Monitor{Cancel: t.Canceled, Progress: func(done int64) { t.Progress(done, 0) }})
		return err
	})
	a.reload()
	if err != nil && !errors.Is(err, fsys.ErrCanceled) {
		errs = append(errs, err.Error())
	}
	switch {
	case len(errs) > 0:
		a.errorBox("Update archive", errs...)
	case err != nil:
		a.flash("Canceled: the archive is as it was")
	case n == 0:
		a.flash("The archive is up to date")
	default:
		a.flash(fmt.Sprintf("%d files updated in %s", n, filepath.Base(arc)))
	}
}

// updateOutside updates an archive with an external program.
func (a *App) updateOutside(arc, base string, sel []string, fresh bool) {
	ar, _ := a.cfg.Archiver(archiveExt(arc))
	switch {
	case ar.Add == "" || !toolPresent(ar.Add):
		a.errorBox("Update archive", "no program that can update ."+archiveExt(arc)+" archives is installed")
	case fresh:
		a.errorBox("Update archive", "only zip, tar and tar.gz can be limited to files that are in the archive already")
	default:
		if err := a.runForeground(a.shellCmd(a.arcCmd(ar.Add, arc, base, relTo(base, sel))), base, true); err != nil {
			a.errorBox("Update archive", err.Error())
		}
	}
}
