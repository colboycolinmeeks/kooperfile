package ui

import (
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/gdamore/tcell/v2"

	"github.com/colboycolinmeeks/kooperfile/internal/archive"
	"github.com/colboycolinmeeks/kooperfile/internal/config"
	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

// archiveExt is the extension used to look up an external archiver.
func archiveExt(path string) string {
	n := strings.ToLower(filepath.Base(path))
	for _, e := range []string{"tar.gz", "tar.bz2", "tar.xz"} {
		if strings.HasSuffix(n, "."+e) {
			return e
		}
	}
	return fsys.Ext(n)
}

// isArchive reports whether name is an archive Kooper File can open
// itself or through a configured external program.
func (a *App) isArchive(name string) bool {
	if archive.Detect(name).IsArchive() {
		return true
	}
	_, ok := a.cfg.Archiver(archiveExt(name))
	return ok
}

// toolPresent reports whether the program a command line starts with is
// installed.
func toolPresent(cmd string) bool {
	f := strings.Fields(cmd)
	if len(f) == 0 {
		return false
	}
	_, err := exec.LookPath(f[0])
	return err == nil
}

// arcCmd expands an external archiver command: %a archive, %m members,
// %d folder.
func (a *App) arcCmd(cmd, arc, dir string, files []string) string {
	var q []string
	for _, f := range files {
		q = append(q, quote(f))
	}
	return strings.NewReplacer("%a", quote(arc), "%m", strings.Join(q, " "), "%d", quote(dir)).Replace(cmd)
}

// relTo makes paths relative to dir for an external program's command
// line. A name starting with "-" gets "./" in front, so that the program
// cannot take it for an option.
func relTo(dir string, paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		r, err := filepath.Rel(dir, p)
		if err != nil {
			r = p
		}
		out = append(out, notFlag(r))
	}
	return out
}

// notFlag guards a relative name that would look like an option.
func notFlag(name string) string {
	if strings.HasPrefix(name, "-") {
		return "." + string(filepath.Separator) + name
	}
	return name
}

// packFormat is one choice of the Pack dialog.
type packFormat struct {
	label string
	kind  archive.Kind     // built in, or None for an external program
	ext   string           // without the leading dot
	arc   *config.Archiver // external program
}

// packFormats lists what Pack can create: the built-in formats, then each
// configured archiver whose program is installed.
func (a *App) packFormats() []packFormat {
	fs := []packFormat{
		{label: "zip", kind: archive.Zip, ext: "zip"},
		{label: "tar.gz", kind: archive.TarGz, ext: "tar.gz"},
		{label: "tar", kind: archive.Tar, ext: "tar"},
	}
	for i := range a.cfg.Archivers {
		ar := &a.cfg.Archivers[i]
		if ar.Create == "" || !toolPresent(ar.Create) {
			continue
		}
		fs = append(fs, packFormat{label: ar.Ext + " (" + strings.Fields(ar.Create)[0] + ")", ext: ar.Ext, arc: ar})
	}
	return fs
}

// packDialog is Alt+F5: FreeCommander's Pack dialog.
func (a *App) packDialog() {
	sel := a.selection()
	if len(sel) == 0 {
		return
	}
	formats := a.packFormats()
	fi := 0
	base := strings.TrimSuffix(filepath.Base(sel[0]), filepath.Ext(sel[0]))
	if len(sel) > 1 {
		base = filepath.Base(a.cur().Dir)
	}
	dir := a.other().realDir()
	if a.single {
		dir = a.cur().Dir
	}
	target := filepath.Join(dir, base+".zip")
	each, moveIn := false, false
	var labels []string
	for _, f := range formats {
		labels = append(labels, f.label)
	}
	lastFmt := 0
	fields := []field{
		fText("Archive:", &target),
		fChoice("Format:", &fi, labels...),
		fCheck("Each file/folder in a separate archive", &each),
		fCheck("Move to archive (delete the originals)", &moveIn),
	}
	if !a.form("Pack", fields, formOpts{ok: "Pack", width: 70, changed: func() {
		// Keep the extension in step with the format.
		if fi != lastFmt {
			old := "." + formats[lastFmt].ext
			if strings.HasSuffix(strings.ToLower(target), old) {
				target = target[:len(target)-len(old)] + "." + formats[fi].ext
				fields[0].ed.set(target)
			}
			lastFmt = fi
		}
	}}) {
		return
	}
	f := formats[fi]
	dst := a.absFrom(target)
	if !strings.HasSuffix(strings.ToLower(dst), "."+f.ext) {
		dst += "." + f.ext
	}
	jobs := map[string][]string{}
	if each {
		for i, d := range packNames(filepath.Dir(dst), sel, f.ext) {
			jobs[d] = []string{sel[i]}
		}
	} else {
		jobs[dst] = sel
	}
	for d := range jobs {
		if !a.replaceOK(d) {
			delete(jobs, d)
		}
	}
	if len(jobs) == 0 {
		return
	}
	srcBase := a.cur().Dir
	var errs []string
	packed := map[string]bool{}
	var kept []string // originals "Move to archive" must not delete, and why
	keep := func(p, why string) {
		if moveIn {
			kept = append(kept, filepath.Base(p)+" was not deleted: "+why)
		}
		delete(packed, p)
	}
	if f.arc != nil {
		for d, paths := range jobs {
			_ = os.Remove(d)
			if err := a.runForeground(a.shellCmd(a.arcCmd(f.arc.Create, d, srcBase, relTo(srcBase, paths))), srcBase, true); err != nil {
				errs = append(errs, err.Error())
				continue
			}
			for _, p := range paths {
				packed[p] = true
				if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() && !storesFolders(f.arc.Create) {
					keep(p, "check that the archive holds all of it")
				}
			}
		}
	} else {
		total, made := 0, 0
		var bytes, size int64
		err := a.runTask("Packing", func(t *task) error {
			for d, paths := range jobs {
				if t.Canceled() {
					return fsys.ErrCanceled
				}
				t.Status(d)
				srcs, skipped, err := archive.Collect(srcBase, paths, t.Canceled)
				if errors.Is(err, fsys.ErrCanceled) {
					return err
				}
				if err != nil {
					errs = append(errs, err.Error())
					continue
				}
				for _, s := range srcs {
					if fi, err := os.Lstat(s.Path); err == nil && fi.Mode().IsRegular() {
						size += fi.Size()
					}
				}
				base := bytes
				n, err := archive.Create(d, f.kind, srcs, archive.Monitor{Cancel: t.Canceled, Progress: func(done int64) {
					bytes = base + done
					t.Progress(bytes, size)
				}})
				if errors.Is(err, fsys.ErrCanceled) {
					return err
				}
				if err != nil {
					errs = append(errs, err.Error())
					continue
				}
				total += n
				made++
				for _, p := range paths {
					packed[p] = true
					for _, s := range skipped {
						if fsys.Inside(s, p) {
							keep(p, filepath.Base(s)+" cannot be stored in an archive")
							break
						}
					}
				}
			}
			return nil
		})
		a.flash(fmt.Sprintf("%d files packed into %d archive(s)", total, made))
		if errors.Is(err, fsys.ErrCanceled) {
			moveIn = false
			a.flash(fmt.Sprintf("Canceled: %d archive(s) made, nothing deleted", made))
		}
	}
	if moveIn && len(errs) == 0 {
		var gone []string
		for p := range packed {
			if d := jobInside(jobs, p); d != "" {
				keep(p, "the archive is inside it")
				continue
			}
			gone = append(gone, p)
		}
		err := a.runTask("Deleting the originals", func(t *task) error {
			for i, p := range gone {
				if !t.step(len(gone))(i, p) {
					return fsys.ErrCanceled
				}
				if err := fsys.Remove(p, t.Canceled); errors.Is(err, fsys.ErrCanceled) {
					return err
				} else if err != nil {
					errs = append(errs, err.Error())
				}
			}
			return nil
		})
		if errors.Is(err, fsys.ErrCanceled) {
			a.flash("Packed; deleting the originals was canceled")
		}
	}
	a.reload()
	if errs = append(errs, kept...); len(errs) > 0 {
		a.errorBox("Pack", errs...)
	}
}

// packNames gives each of paths an archive of its own in dir. The name is
// the file's without its extension, or with it when "a.txt" and "a.md" would
// otherwise share an archive.
func packNames(dir string, paths []string, ext string) []string {
	short := func(p string) string {
		b := filepath.Base(p)
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			return b
		}
		if s := strings.TrimSuffix(b, filepath.Ext(b)); s != "" {
			return s
		}
		return b
	}
	count := map[string]int{}
	for _, p := range paths {
		count[strings.ToLower(short(p))]++
	}
	used := map[string]bool{}
	out := make([]string, len(paths))
	for i, p := range paths {
		stem := short(p)
		if count[strings.ToLower(stem)] > 1 {
			stem = filepath.Base(p)
		}
		name := stem
		for n := 2; used[strings.ToLower(name)]; n++ {
			name = fmt.Sprintf("%s(%d)", stem, n)
		}
		used[strings.ToLower(name)] = true
		out[i] = filepath.Join(dir, name+"."+ext)
	}
	return out
}

// jobInside returns an archive written to p or somewhere beneath it.
func jobInside(jobs map[string][]string, p string) string {
	for d := range jobs {
		if fsys.IntoItself(p, d) {
			return d
		}
	}
	return ""
}

// storesFolders reports whether an external archiver is known to store
// folders with everything in them. Some (arj) only do so with an option.
func storesFolders(cmd string) bool {
	f := strings.Fields(cmd)
	if len(f) == 0 {
		return false
	}
	switch strings.TrimSuffix(strings.ToLower(filepath.Base(f[0])), ".exe") {
	case "7z", "7za", "7zz", "7zr", "rar":
		return true
	}
	return false
}

// unpackDialog is Alt+F6: unpack the selected archives.
func (a *App) unpackDialog() {
	var arcs []string
	for _, s := range a.selection() {
		if a.isArchive(s) || archive.Detect(s) != archive.None {
			arcs = append(arcs, s)
		}
	}
	if len(arcs) == 0 {
		a.flash("No archive selected")
		return
	}
	target := a.other().realDir()
	if a.single {
		target = a.cur().Dir
	}
	only := ""
	separate := len(arcs) > 1
	var pat fsys.Pattern
	if !a.form("Unpack", []field{
		fText("Unpack to:", &target),
		fText("Files to unpack (e.g. *.txt):", &only),
		fCheck("Each archive to its own folder", &separate),
	}, formOpts{ok: "Unpack", width: 70, validate: func() string {
		var err error
		if pat, err = fsys.ParsePattern(only, false); err != nil {
			return err.Error()
		}
		return ""
	}}) {
		return
	}
	dest := a.absFrom(target)
	var errs []string
	total := 0
	canceled := false
	for _, arc := range arcs {
		d := dest
		if separate {
			d = filepath.Join(dest, arcBase(arc))
		}
		if err := os.MkdirAll(d, 0o755); err != nil {
			errs = append(errs, err.Error())
			continue
		}
		n, err := a.unpack(arc, d, pat)
		total += n
		if errors.Is(err, fsys.ErrCanceled) {
			canceled = true
			break
		}
		if err != nil {
			errs = append(errs, filepath.Base(arc)+": "+err.Error())
		}
	}
	a.reload()
	if len(errs) > 0 {
		a.errorBox("Unpack", errs...)
		return
	}
	if canceled {
		a.flash(fmt.Sprintf("Canceled after %d files", total))
		return
	}
	a.flash(fmt.Sprintf("%d files unpacked to %s", total, dest))
}

// arcBase is an archive's name without its archive extension.
func arcBase(path string) string {
	b := filepath.Base(path)
	if ext := archiveExt(b); ext != "" && len(b) > len(ext)+1 {
		return b[:len(b)-len(ext)-1]
	}
	return b
}

// unpack extracts the members of arc matching pat into dir.
func (a *App) unpack(arc, dir string, pat fsys.Pattern) (int, error) {
	if archive.Detect(arc) == archive.None {
		ar, _ := a.cfg.Archiver(archiveExt(arc))
		if ar.Extract == "" {
			return 0, fmt.Errorf("no extract command for .%s", archiveExt(arc))
		}
		return 0, a.runForeground(a.shellCmd(a.arcCmd(ar.Extract, arc, dir, nil)), dir, true)
	}
	var want func(string) bool
	if !pat.Empty() {
		want = func(n string) bool { return pat.Match(filepath.Base(n)) }
	}
	// A damaged archive may still be good up to a point, so only a cancel
	// ends it here; unpacking reports the damage.
	items, err := a.listArchive(arc)
	if errors.Is(err, fsys.ErrCanceled) {
		return 0, err
	}
	return a.extract(arc, dir, items, want)
}

// listArchive reads an archive's contents in the background: a compressed
// tar has to be unpacked to its end to find them.
func (a *App) listArchive(path string) (items []archive.Item, err error) {
	err = a.runTask("Reading "+filepath.Base(path), func(t *task) error {
		t.Status(path)
		var err error
		items, err = archive.ListUntil(path, t.Canceled)
		return err
	})
	return items, err
}

// extract unpacks the items that want accepts into dir, after asking about
// anything doubtful. fsys.ErrCanceled means that the user stopped it.
func (a *App) extract(arc, dir string, items []archive.Item, want func(string) bool) (int, error) {
	total := archive.Total(items, want)
	if !a.unpackOK(items, dir, want) || !a.sizeOK(arc, dir, total) {
		return 0, fsys.ErrCanceled
	}
	n := 0
	err := a.runTask("Unpacking "+filepath.Base(arc), func(t *task) error {
		t.Status(arc)
		var err error
		// Never more than the archive says it holds, which was checked.
		n, err = archive.ExtractSome(arc, dir, want, archive.Monitor{
			Max: total, Cancel: t.Canceled, Progress: func(done int64) { t.Progress(done, total) },
		})
		return err
	})
	return n, err
}

// An archive that unpacks to more than bombSize and bombRatio times its own
// size is taken for a possible "zip bomb".
const (
	bombSize  = 1 << 30
	bombRatio = 100
)

// sizeWarning says what is worrying about unpacking total bytes from an
// archive of size bytes with free bytes on the disk (0 = unknown), or "".
func sizeWarning(total, size int64, free uint64) string {
	switch {
	case free > 0 && uint64(total) > free:
		return fmt.Sprintf("This unpacks to %s, but only %s is free.", human(total), human(int64(min(free, math.MaxInt64))))
	case total > bombSize && total/bombRatio > size:
		return fmt.Sprintf("This %s archive unpacks to %s: it may be made to fill the disk.", human(size), human(total))
	}
	return ""
}

// sizeOK asks before an archive is unpacked that may fill the disk. Enter
// and a mouse click mean no.
func (a *App) sizeOK(arc, dir string, total int64) bool {
	var size int64
	if fi, err := os.Stat(arc); err == nil {
		size = fi.Size()
	}
	w := sizeWarning(total, size, fsys.VolumeInfo(dir).Free)
	return w == "" || a.confirm("Unpack it anyway? "+w, arc)
}

// unpackOK asks once if unpacking items into dir would overwrite anything.
func (a *App) unpackOK(items []archive.Item, dir string, want func(string) bool) bool {
	for _, it := range items {
		if !it.IsDir && (want == nil || want(it.Name)) && fsys.Exists(filepath.Join(dir, filepath.FromSlash(it.Name))) {
			return a.confirm("Files in "+clipLeft(dir, a.lay.w-46)+" would be overwritten. Continue?", it.Name)
		}
	}
	return true
}

// openArchive is Ctrl+PgDn.
func (a *App) openArchive() {
	path, e, ok := a.target()
	if !ok || e.IsDir {
		return
	}
	switch {
	case archive.Detect(path).IsArchive():
		a.enterArchive(path)
	case a.isArchive(path):
		a.arcList(path)
	default:
		a.flash(e.Name + " is not an archive")
	}
}

// arcList shows an external archiver's listing in the viewer.
func (a *App) arcList(path string) {
	ar, _ := a.cfg.Archiver(archiveExt(path))
	if ar.List == "" || !toolPresent(ar.List) {
		a.errorBox("Archive", "no list program for ."+archiveExt(path)+" is installed")
		return
	}
	out, _ := a.shellCmd(a.arcCmd(ar.List, path, filepath.Dir(path), nil)).CombinedOutput()
	a.viewer(path+" (contents)", out, false)
}

// browseArchive is F3 on an archive: all its files in one list. F3/Enter
// view, F5 unpack the selected files to the other panel, Del delete them.
func (a *App) browseArchive(path string) {
	k := archive.Detect(path)
	load := func() ([]archive.Item, error) {
		all, err := a.listArchive(path)
		if err != nil {
			return nil, err
		}
		var items []archive.Item
		for _, it := range all {
			if !it.IsDir {
				items = append(items, it)
			}
		}
		sort.SliceStable(items, func(i, j int) bool { return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name) })
		return items, nil
	}
	items, err := load()
	if errors.Is(err, fsys.ErrCanceled) {
		return
	}
	if err != nil {
		a.errorBox("Archive", err.Error())
		return
	}
	foot := "F3 view  F5 unpack  Space mark"
	if k.Writable() {
		foot += "  Del delete"
	}
	lb := &listBox{title: filepath.Base(path), multi: true, full: true, footer: foot + "  Esc close"}
	fill := func() {
		lb.items = lb.items[:0]
		var total int64
		for _, it := range items {
			lb.items = append(lb.items, fmt.Sprintf("%-*s %12s  %s", max(20, a.lay.w-36), it.Name, commas(uint64(it.Size)), it.ModTime.Format("2006-01-02 15:04")))
			total += it.Size
		}
		lb.header = fmt.Sprintf("%d files, %s bytes", len(items), commas(uint64(total)))
	}
	fill()
	names := func() []string {
		var out []string
		for _, i := range lb.marked() {
			out = append(out, items[i].Name)
		}
		return out
	}
	view := func() {
		if lb.cur >= len(items) {
			return
		}
		a.viewMember(path, items[lb.cur].Name)
	}
	lb.keys = func(lb *listBox, ev *tcell.EventKey) int {
		switch ev.Key() {
		case tcell.KeyEnter, tcell.KeyF3:
			view()
		case tcell.KeyF5:
			if len(items) == 0 {
				return lbNone
			}
			want := map[string]bool{}
			for _, n := range names() {
				want[n] = true
			}
			dest := a.other().realDir()
			if d, ok := a.input(fmt.Sprintf("Unpack %d files to:", len(want)), dest, inputOpts{title: "Unpack", complete: pathComplete(a.cur().Dir, true)}); ok && d != "" {
				dest = a.absFrom(d)
				n, err := a.extract(path, dest, items, func(s string) bool { return want[s] })
				a.reload()
				if errors.Is(err, fsys.ErrCanceled) {
					a.flash(fmt.Sprintf("Canceled after %d files", n))
				} else if err != nil {
					a.errorBox("Unpack", err.Error())
				} else {
					a.flash(fmt.Sprintf("%d files unpacked to %s", n, dest))
					lb.marks = map[int]bool{}
				}
			}
		case tcell.KeyDelete:
			if !k.Writable() || len(items) == 0 {
				return lbNone
			}
			del := map[string]bool{}
			for _, n := range names() {
				del[n] = true
			}
			if !a.confirm(fmt.Sprintf("Delete %d files from %s?", len(del), filepath.Base(path)), "") {
				return lbNone
			}
			err := a.runTask("Deleting from "+filepath.Base(path), func(t *task) error {
				_, err := archive.Delete(path, del, archive.Monitor{Cancel: t.Canceled})
				return err
			})
			if errors.Is(err, fsys.ErrCanceled) {
				return lbNone
			}
			if err != nil {
				a.errorBox("Delete", err.Error())
				return lbNone
			}
			if items, err = load(); err != nil {
				a.errorBox("Archive", err.Error())
				return lbClose
			}
			lb.marks = map[int]bool{}
			fill()
		default:
			return lbPass
		}
		return lbNone
	}
	a.runList(lb)
	a.reload()
}
