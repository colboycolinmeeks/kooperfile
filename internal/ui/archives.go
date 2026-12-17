package ui

import (
	"fmt"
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
	dir := a.other().Dir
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
		for _, s := range sel {
			name := strings.TrimSuffix(filepath.Base(s), filepath.Ext(s))
			if fi, err := os.Stat(s); err == nil && fi.IsDir() {
				name = filepath.Base(s)
			}
			jobs[filepath.Join(filepath.Dir(dst), name+"."+f.ext)] = []string{s}
		}
	} else {
		jobs[dst] = sel
	}
	for d := range jobs {
		if fsys.Exists(d) && !a.yes(filepath.Base(d)+" exists. Replace it? [Y]/n", d) {
			delete(jobs, d)
		}
	}
	if len(jobs) == 0 {
		return
	}
	srcBase := a.cur().Dir
	var errs []string
	packed := map[string]bool{}
	if f.arc != nil {
		for d, paths := range jobs {
			_ = os.Remove(d)
			if err := a.runForeground(a.shellCmd(a.arcCmd(f.arc.Create, d, srcBase, relTo(srcBase, paths))), srcBase, true); err != nil {
				errs = append(errs, err.Error())
				continue
			}
			for _, p := range paths {
				packed[p] = true
			}
		}
	} else {
		total := 0
		a.runTask("Packing", func(t *task) error {
			for d, paths := range jobs {
				if t.Canceled() {
					return fsys.ErrCanceled
				}
				t.Status(d)
				srcs, err := archive.Collect(srcBase, paths)
				if err != nil {
					errs = append(errs, err.Error())
					continue
				}
				n, err := archive.Create(d, f.kind, srcs)
				if err != nil {
					errs = append(errs, err.Error())
					continue
				}
				total += n
				for _, p := range paths {
					packed[p] = true
				}
			}
			return nil
		})
		a.flash(fmt.Sprintf("%d files packed into %d archive(s)", total, len(jobs)))
	}
	if moveIn && len(errs) == 0 {
		for p := range packed {
			if err := fsys.Remove(p); err != nil {
				errs = append(errs, err.Error())
			}
		}
	}
	a.reload()
	if len(errs) > 0 {
		a.errorBox("Pack", errs...)
	}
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
	target := a.other().Dir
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
		if err != nil {
			errs = append(errs, filepath.Base(arc)+": "+err.Error())
		}
	}
	a.reload()
	if len(errs) > 0 {
		a.errorBox("Unpack", errs...)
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
	// Ask once if anything would be overwritten.
	if items, err := archive.List(arc); err == nil {
		for _, it := range items {
			if !it.IsDir && (want == nil || want(it.Name)) && fsys.Exists(filepath.Join(dir, filepath.FromSlash(it.Name))) {
				if !a.yes("Files in "+dir+" would be overwritten. Continue? [Y]/n", it.Name) {
					return 0, nil
				}
				break
			}
		}
	}
	var n int
	var err error
	a.runTask("Unpacking "+filepath.Base(arc), func(t *task) error {
		t.Status(arc)
		n, err = archive.ExtractSome(arc, dir, want)
		return err
	})
	return n, err
}

// openArchive is Ctrl+PgDn.
func (a *App) openArchive() {
	path, e, ok := a.target()
	if !ok || e.IsDir {
		return
	}
	switch {
	case archive.Detect(path).IsArchive():
		a.browseArchive(path)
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

// browseArchive shows the files in an archive: F3/Enter view, F5 unpack
// the selected files to the other panel, Del delete them from the archive.
// WIN-COMPAT: FreeCommander opens archives as folders in the panel; Kooper
// File shows them in a list over the panels.
func (a *App) browseArchive(path string) {
	k := archive.Detect(path)
	load := func() ([]archive.Item, error) {
		all, err := archive.List(path)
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
		data, err := archive.ReadMember(path, items[lb.cur].Name, maxView)
		if err != nil {
			a.errorBox("View", err.Error())
			return
		}
		a.viewer(path+" : "+items[lb.cur].Name, data, false)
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
			dest := a.other().Dir
			if d, ok := a.input(fmt.Sprintf("Unpack %d files to:", len(want)), dest, inputOpts{title: "Unpack", complete: pathComplete(a.cur().Dir, true)}); ok && d != "" {
				dest = a.absFrom(d)
				var n int
				var err error
				a.runTask("Unpacking", func(t *task) error {
					n, err = archive.ExtractSome(path, dest, func(s string) bool { return want[s] })
					return err
				})
				a.reload()
				if err != nil {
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
			if !a.yes(fmt.Sprintf("Delete %d files from %s? [Y]/n", len(del), filepath.Base(path)), "") {
				return lbNone
			}
			if _, err := archive.Delete(path, del); err != nil {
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
