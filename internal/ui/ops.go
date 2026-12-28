package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/colboycolinmeeks/kooperfile/internal/archive"
	"github.com/colboycolinmeeks/kooperfile/internal/config"
	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
	"github.com/colboycolinmeeks/kooperfile/internal/trash"
)

// target is the item under the cursor: the file in the file window, or
// the folder in the centre window ("..", the way up, does not count).
func (a *App) target() (string, fsys.Entry, bool) {
	p := a.cur()
	if a.foc == focusDirs {
		d, ok := p.curDir()
		if !ok || d.Name == ".." {
			return "", d, false
		}
		return p.path(d.Name), d, true
	}
	f, ok := p.curFile()
	if !ok {
		return "", f, false
	}
	return p.path(f.Name), f, true
}

// selection is what a command works on: the selected items of the active
// panel or, when nothing is selected, the item under the cursor.
func (a *App) selection() []string {
	if m := a.cur().markedPaths(); len(m) > 0 {
		return m
	}
	if path, _, ok := a.target(); ok {
		return []string{path}
	}
	return nil
}

// selectedFiles is the selection without folders.
func (a *App) selectedFiles() []string {
	var out []string
	for _, p := range a.selection() {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			out = append(out, p)
		}
	}
	return out
}

// absFrom resolves a typed path against the active folder and expands ~.
func (a *App) absFrom(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(h, p[1:])
		}
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(a.cur().realDir(), p)
	}
	return filepath.Clean(p)
}

// focusOn puts the cursor of the active panel on name.
func (a *App) focusOn(name string) {
	p := a.cur()
	if i := indexOf(p.Files, name, -1); i >= 0 {
		p.fcur = i
		a.foc = focusFiles
	} else if i := indexOf(p.Dirs, name, -1); i >= 0 {
		p.dcur = i
		a.foc = focusDirs
	}
}

// ---------------------------------------------------------------- open, view, edit

// openCurrent is Enter on a file: an archive opens in the archive
// browser, a checksum file is verified, a program runs, anything else
// opens as Settings > Enter action says.
func (a *App) openCurrent() {
	// ".." is not a target for other commands, but Enter on it goes up.
	if a.foc == focusDirs {
		if d, ok := a.cur().curDir(); ok && d.Name == ".." {
			a.goUp()
			return
		}
	}
	path, e, ok := a.target()
	if !ok {
		return
	}
	if e.IsDir {
		a.chdir(a.hook, path)
		return
	}
	a.openFile(path, e)
}

func (a *App) openFile(path string, e fsys.Entry) {
	switch {
	case a.cur().arc != nil:
		a.viewFile(path)
		return
	case archive.Detect(path).IsArchive():
		a.enterArchive(path)
		return
	case a.isArchive(path):
		a.arcList(path)
		return
	}
	if _, ok := fsys.HashMethodFor(path); ok {
		a.verifyFile(path)
		return
	}
	if isExecutable(path, e.Mode) {
		a.execute(path)
		return
	}
	switch a.cfg.EnterAction {
	case config.EnterView:
		a.viewFile(path)
	case config.EnterEdit:
		a.edit(path)
	default:
		a.launch(path)
	}
}

// execute runs a program after asking for its parameters.
func (a *App) execute(path string) {
	args, ok := a.input("Run "+filepath.Base(path)+" with parameters (Enter = none, Esc = cancel):", "", inputOpts{title: "Run", history: a.inputHist["args"]})
	if !ok {
		return
	}
	a.remember("args", args)
	line := quote(path)
	if args != "" {
		line += " " + args
	}
	if err := a.runForeground(a.shellCmd(line), filepath.Dir(path), true); err != nil {
		a.flash(err.Error())
	}
}

// launch opens a file with the configured launcher for its extension, or
// the desktop's associated program.
// WIN-COMPAT: FreeCommander uses the Windows file associations; Kooper
// File uses its own launchers first, then open / xdg-open / start.
func (a *App) launch(path string) {
	if l, ok := a.cfg.Launcher(fsys.Ext(filepath.Base(path))); ok {
		line := a.expandFor(l.Command, path, []string{path})
		if err := a.runForeground(a.shellCmd(line), filepath.Dir(path), false); err != nil {
			a.errorBox("Open", err.Error())
		}
		return
	}
	if err := openDefault(path, a.postFlash); err != nil {
		a.errorBox("Open", err.Error())
		return
	}
	a.flash("Opening " + filepath.Base(path))
}

// openWith runs a program chosen by the user on the selection.
func (a *App) openWith() {
	sel := a.selection()
	if len(sel) == 0 {
		return
	}
	prog, ok := a.input("Open with program (the selected names are added at the end):", "", inputOpts{title: "Open with", history: a.inputHist["openwith"]})
	if !ok || prog == "" {
		return
	}
	a.remember("openwith", prog)
	line := prog
	for _, s := range sel {
		line += " " + quote(s)
	}
	if err := a.runForeground(a.shellCmd(line), a.cur().Dir, false); err != nil {
		a.flash(err.Error())
	}
}

// viewCurrent is F3: the internal viewer, or the archive browser for an
// archive. On a folder it works out the folder's size.
func (a *App) viewCurrent() {
	path, e, ok := a.target()
	if !ok {
		return
	}
	if e.IsDir {
		a.sizeOf([]string{path})
		return
	}
	if archive.Detect(path).IsArchive() && a.cur().arc == nil {
		a.browseArchive(path)
		return
	}
	a.viewFile(path)
}

func (a *App) viewFile(path string) {
	if v := a.cur().arc; v != nil {
		if n := v.node(path); n != nil && len(n.Raw) > 0 {
			a.viewMember(v.path, n.Raw[len(n.Raw)-1])
			return
		}
	}
	data, trunc, err := readForView(path)
	if err != nil {
		a.errorBox("View", err.Error())
		return
	}
	a.viewer(path, data, trunc)
}

// editCurrent is F4.
func (a *App) editCurrent() {
	if path, e, ok := a.target(); ok && !e.IsDir {
		a.edit(path)
	}
}

func (a *App) edit(path string) {
	line := a.editorCmd() + " " + quote(path)
	if err := a.runForeground(a.shellCmd(line), filepath.Dir(path), false); err != nil {
		a.errorBox("Edit", err.Error())
	}
}

// newFile is Shift+F4: create a file (or open an existing one) and edit it.
func (a *App) newFile() {
	def := ""
	if path, e, ok := a.target(); ok && !e.IsDir {
		def = filepath.Base(path)
	}
	name, ok := a.input("Create and edit a file - name:", def, inputOpts{title: "New file", fresh: true})
	if !ok || name == "" {
		return
	}
	path := a.absFrom(name)
	if !fsys.Exists(path) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			a.errorBox("New file", err.Error())
			return
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			a.errorBox("New file", err.Error())
			return
		}
		f.Close()
	}
	a.edit(path)
	a.reload()
	if filepath.Dir(path) == a.cur().Dir {
		a.focusOn(filepath.Base(path))
	}
}

// printSelected prints the selected files.
func (a *App) printSelected() {
	files := a.selectedFiles()
	if len(files) == 0 {
		return
	}
	if !a.yes(fmt.Sprintf("Print %d files?", len(files)), "") {
		return
	}
	if err := a.printFile(files...); err != nil {
		a.errorBox("Print", err.Error())
		return
	}
	a.flash(fmt.Sprintf("%d files sent to the printer", len(files)))
}

// exit is Alt+F4 / Alt+X.
func (a *App) exit() { a.quit = true }

// ---------------------------------------------------------------- delete

const (
	opTrash = iota
	opPermanent
	opWipe
)

var deleteNames = []string{"Move to the trash", "Delete permanently", "Wipe (overwrite, then delete)"}

// deleteDialog is Del (trash), Shift+Del (permanent) and Shift+Ctrl+Del
// (wipe). The method can still be changed in the dialog.
func (a *App) deleteDialog(op int) {
	sel := a.selection()
	if len(sel) == 0 {
		return
	}
	if a.cur().arc != nil {
		a.deleteFromArchive(sel)
		return
	}
	if op == opTrash && !a.cfg.UseTrash {
		op = opPermanent
	}
	f, d := countKinds(sel)
	what := filepath.Base(sel[0])
	if len(sel) > 1 {
		what = fmt.Sprintf("%d files and %d folders", f, d)
	}
	if a.cfg.ConfirmErase || op == opWipe {
		passes := 0
		fields := []field{
			fLabel("Delete " + what + "?"),
			fChoice("Method:", &op, deleteNames...),
		}
		if op == opWipe {
			fields = append(fields, fChoice("Overwrite passes:", &passes, "1", "3", "7"))
		}
		if d > 0 {
			fields = append(fields, fLabel("Folders are deleted with everything in them."))
		}
		if !a.form("Delete", fields, formOpts{ok: "Delete", focus: 1}) {
			return
		}
		a.deletePaths(sel, op, []int{1, 3, 7}[passes])
		return
	}
	a.deletePaths(sel, op, 1)
}

func (a *App) deletePaths(paths []string, op, passes int) {
	var errs []string
	done := map[string]bool{}
	err := a.runTask(deleteNames[op], func(t *task) error {
		if op == opTrash {
			stopped := false
			for i, err := range trash.MoveAll(paths, t.step(len(paths))) {
				switch {
				case errors.Is(err, trash.ErrStopped):
					stopped = true
				case err != nil:
					errs = append(errs, err.Error())
				default:
					done[paths[i]] = true
				}
			}
			if stopped {
				return fsys.ErrCanceled
			}
			return nil
		}
		for i, p := range paths {
			if t.Canceled() {
				return fsys.ErrCanceled
			}
			t.Status(p)
			t.Progress(int64(i), int64(len(paths)))
			var err error
			switch op {
			case opWipe:
				err = fsys.Wipe(p, passes, t.Canceled)
			default:
				err = fsys.Remove(p, t.Canceled)
			}
			if errors.Is(err, fsys.ErrCanceled) {
				return err
			}
			if err != nil {
				errs = append(errs, err.Error())
				continue
			}
			done[p] = true
		}
		return nil
	})
	var gone []string
	for p := range done {
		gone = append(gone, p)
		a.unmark(p)
	}
	a.noteErr(a.notes.Delete(gone...))
	a.reload()
	switch {
	case len(errs) > 0:
		a.errorBox("Delete", errs...)
	case errors.Is(err, fsys.ErrCanceled):
		a.flash(fmt.Sprintf("Canceled: %d items deleted", len(done)))
	default:
		a.flash(fmt.Sprintf("%d items deleted", len(done)))
	}
}

// ---------------------------------------------------------------- rename

// nameSel is the part of path's last element to select for editing, in
// runes from the start of path: the name without its extension, or the
// whole name for folders and names such as ".bashrc".
func nameSel(path string) (from, to int) {
	base := filepath.Base(path)
	from = len([]rune(path)) - len([]rune(base))
	to = len([]rune(path))
	if fi, err := os.Stat(path); err == nil && fi.IsDir() {
		return from, to
	}
	if ext := fsys.Ext(base); ext != "" && !strings.HasPrefix(base, ".") {
		to -= len([]rune(ext)) + 1
	}
	return from, to
}

// renameCurrent is F2: rename the item under the cursor, or the selected
// items with Multi rename.
func (a *App) renameCurrent() {
	if len(a.cur().markedPaths()) > 1 {
		a.multiRename()
		return
	}
	path, _, ok := a.target()
	if !ok {
		return
	}
	a.rename(path)
}

func (a *App) rename(path string) {
	old := filepath.Base(path)
	// The name is selected without its extension, so typing replaces just
	// the name; Left goes to its start and Right to its end.
	from, to := nameSel(path)
	skip := len([]rune(path)) - len([]rune(old)) // the folder part of path
	name, ok := a.input("Rename "+old+" to:", old, inputOpts{title: "Rename", sel: &[2]int{from - skip, to - skip}})
	if !ok || name == "" || name == old {
		return
	}
	dst, err := fsys.Rename(path, name)
	if err != nil {
		a.errorBox("Rename", err.Error())
		return
	}
	a.noteErr(a.notes.Move([2]string{path, dst}))
	a.pushUndo(undoStep{what: "rename of " + old, rename: true, items: [][2]string{{path, dst}}})
	p := a.cur()
	if p.Marked[old] {
		delete(p.Marked, old)
		p.Marked[name] = true
	}
	a.reload()
	if filepath.Dir(dst) == p.Dir {
		a.focusOn(name)
	}
}

// ---------------------------------------------------------------- comments

// noteErr reports comments that could not be saved after a file operation
// that itself succeeded.
func (a *App) noteErr(err error) {
	if err != nil {
		a.errorBox("Comments", err.Error())
	}
}

// comment is Alt+C: a description stored for the file (FreeCommander
// keeps these in descript.ion; Kooper File keeps its own store).
func (a *App) comment() {
	path, e, ok := a.target()
	if !ok {
		return
	}
	text, ok := a.input("Comment for "+clip(e.Name, 40)+" (Esc = leave unchanged):", a.notes.Get(path), inputOpts{title: "Comment"})
	if !ok {
		return
	}
	if err := a.notes.Set(path, text); err != nil {
		a.errorBox("Comment", err.Error())
		return
	}
	if text != "" && a.view != viewComment {
		a.flash("Comment saved. F9 cycles the file window to show comments.")
	}
}

// ---------------------------------------------------------------- properties

// properties is Alt+Enter.
func (a *App) properties() {
	sel := a.selection()
	if len(sel) == 0 {
		return
	}
	if a.cur().arc != nil {
		a.arcProperties(sel)
		return
	}
	if len(sel) > 1 {
		var files, dirs int
		var bytes int64
		err := a.runTask("Properties", func(t *task) error {
			for _, p := range sel {
				if t.Canceled() {
					return fsys.ErrCanceled
				}
				t.Status(p)
				if fi, err := os.Stat(p); err == nil && fi.IsDir() {
					dirs++
					n, b := fsys.TreeSize(p, t.Canceled)
					files += n
					bytes += b
				} else if err == nil {
					files++
					bytes += fi.Size()
				}
			}
			if t.Canceled() {
				return fsys.ErrCanceled
			}
			return nil
		})
		if err != nil {
			a.flash("Canceled")
			return
		}
		a.info("Properties",
			fmt.Sprintf("%d items selected in %s", len(sel), a.cur().Dir),
			fmt.Sprintf("Contains: %d files, %d folders", files, dirs),
			fmt.Sprintf("Size:     %s (%s bytes)", human(bytes), commas(uint64(bytes))))
		return
	}
	p := sel[0]
	fi, err := os.Lstat(p)
	if err != nil {
		a.errorBox("Properties", err.Error())
		return
	}
	kind := "File"
	if ext := fsys.Ext(fi.Name()); ext != "" && !fi.IsDir() {
		kind = strings.ToUpper(ext) + " file"
	}
	lines := []string{"Name:      " + fi.Name(), "Location:  " + filepath.Dir(p)}
	if fi.Mode()&os.ModeSymlink != 0 {
		t, _ := os.Readlink(p)
		kind = "Link"
		lines = append(lines, "Points to: "+t)
		if tfi, err := os.Stat(p); err == nil {
			fi = tfi
		}
	}
	size := fi.Size()
	if fi.IsDir() {
		kind = "Folder"
		var n int
		err := a.runTask("Size of "+filepath.Base(p), func(t *task) error {
			n, size = fsys.TreeSize(p, t.Canceled)
			if t.Canceled() {
				return fsys.ErrCanceled
			}
			return nil
		})
		if err != nil {
			a.flash("Canceled")
			return
		}
		lines = append(lines, fmt.Sprintf("Contains:  %d files", n))
		a.cur().sizes[filepath.Base(p)] = size
	}
	at, _ := fsys.GetAttrs(p)
	lines = append(lines,
		"Type:      "+kind,
		fmt.Sprintf("Size:      %s (%s bytes)", human(size), commas(uint64(size))),
		"Modified:  "+fi.ModTime().Format("2006-01-02 15:04:05"),
		"Mode:      "+fi.Mode().String(),
		"Attribs:   "+at.String())
	if c := a.notes.Get(p); c != "" {
		lines = append(lines, "Comment:   "+c)
	}
	a.info("Properties", lines...)
}

// ---------------------------------------------------------------- attributes

// attributes is Shift+Enter / Alt+A: FreeCommander's Attributes /
// Timestamp dialog. With several items each attribute starts as "?"
// (leave unchanged).
// WIN-COMPAT: Archive, System and Hidden are Windows attributes; on other
// systems only Read-only (the write permission bits) can be changed.
func (a *App) attributes() {
	sel := a.selection()
	if len(sel) == 0 {
		return
	}
	support := fsys.AttrSupport()
	var bits [4]int
	for i := range bits {
		bits[i] = -1
	}
	stamp := ""
	if len(sel) == 1 {
		at, err := fsys.GetAttrs(sel[0])
		if err != nil {
			a.errorBox("Attributes", err.Error())
			return
		}
		for i := range bits {
			bits[i] = boolInt(at.Get(i))
		}
		if fi, err := os.Stat(sel[0]); err == nil {
			stamp = fi.ModTime().Format("2006-01-02 15:04:05")
		}
	}
	now := false
	recurse := false
	var fields []field
	names := [4]string{"Archive", "System", "Hidden", "Read-only"}
	for i := range bits {
		f := fTri(names[i], &bits[i])
		f.binary = len(sel) == 1
		f.off = !support[i]
		fields = append(fields, f)
	}
	fields = append(fields,
		fText("Modified (yyyy-mm-dd hh:mm):", &stamp),
		fCheck("Set to the current date and time", &now),
		fCheck("Include subfolders", &recurse))
	var when time.Time
	ok := a.form("Attributes / Timestamp", fields, formOpts{width: 60, validate: func() string {
		when = time.Time{}
		if now || strings.TrimSpace(stamp) == "" {
			return ""
		}
		t, err := parseStamp(stamp)
		if err != nil {
			return err.Error()
		}
		when = t
		return ""
	}})
	if !ok {
		return
	}
	if now {
		when = time.Now()
	}
	if len(sel) == 1 && !now {
		if fi, err := os.Stat(sel[0]); err == nil && when.Equal(fi.ModTime().Truncate(time.Second)) {
			when = time.Time{}
		}
	}
	var errs []string
	apply := func(p string) {
		at, err := fsys.GetAttrs(p)
		if err != nil {
			errs = append(errs, err.Error())
			return
		}
		for i, v := range bits {
			if v >= 0 && support[i] && at.Get(i) != (v == 1) {
				at.Toggle(i)
			}
		}
		if err := fsys.SetAttrs(p, at); err != nil {
			errs = append(errs, err.Error())
		}
		if !when.IsZero() {
			if err := os.Chtimes(p, when, when); err != nil {
				errs = append(errs, err.Error())
			}
		}
	}
	for _, p := range sel {
		if recurse {
			_ = filepath.WalkDir(p, func(q string, d os.DirEntry, err error) error {
				if err == nil {
					apply(q)
				}
				return nil
			})
		} else {
			apply(p)
		}
	}
	a.reload()
	if len(errs) > 0 {
		a.errorBox("Attributes", errs...)
	}
}

// parseStamp reads "2006-01-02 15:04:05", with the time optional.
func parseStamp(s string) (time.Time, error) {
	for _, l := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(l, strings.TrimSpace(s), time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("bad date %q: use yyyy-mm-dd hh:mm:ss", s)
}

// ---------------------------------------------------------------- favorite tools

// expandFor fills in the %f %n %d %o %m placeholders for file f, plus any
// extra placeholder/value pairs, in a single pass so that substituted text
// is never scanned again.
func (a *App) expandFor(cmd, f string, marked []string, extra ...string) string {
	var qm []string
	for _, m := range marked {
		qm = append(qm, quote(m))
	}
	name := ""
	if f != "" {
		name = filepath.Base(f)
	}
	pairs := append([]string{}, extra...)
	pairs = append(pairs,
		"%f", quote(f),
		"%n", quote(notFlag(name)),
		"%d", quote(a.cur().Dir),
		"%o", quote(a.other().realDir()),
		"%m", strings.Join(qm, " "),
		"%%", "%",
	)
	return strings.NewReplacer(pairs...).Replace(cmd)
}

// runTool runs a favorite tool (Alt+1..0) on the selection: once with all
// of it when the command uses %m, otherwise once per item.
func (a *App) runTool(u config.UserFunc) {
	if a.cur().arc != nil {
		a.flash("Not possible inside an archive: copy the files out first (F5)")
		return
	}
	paths := a.selection()
	run := func(line string) {
		if err := a.runForeground(a.shellCmd(line), a.cur().Dir, u.Pause); err != nil {
			a.flash(err.Error())
		}
	}
	switch {
	case len(paths) == 0:
		run(a.expandFor(u.Command, "", nil))
	case strings.Contains(u.Command, "%m") || !strings.ContainsAny(u.Command, "%"):
		run(a.expandFor(u.Command, paths[0], paths))
	default:
		for _, p := range paths {
			run(a.expandFor(u.Command, p, []string{p}))
		}
	}
	a.reload()
}

// remember adds a line to a prompt's history.
func (a *App) remember(key, s string) {
	if s == "" {
		return
	}
	h := a.inputHist[key]
	for i, v := range h {
		if v == s {
			h = append(h[:i], h[i+1:]...)
			break
		}
	}
	h = append(h, s)
	if len(h) > maxInputs {
		h = h[len(h)-maxInputs:]
	}
	a.inputHist[key] = h
	a.saveHistory()
}
