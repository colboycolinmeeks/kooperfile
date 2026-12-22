package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

// overwrite modes of the copy/move dialog, as in FreeCommander.
const (
	overAsk = iota
	overAll
	overSkip
	overOlder
	overSmaller
	overRename
)

var overNames = []string{"Ask", "Overwrite all", "Skip all", "Overwrite all older", "Overwrite all smaller", "Rename automatically"}

// xfer is one copy or move job.
type xfer struct {
	move   bool
	srcs   []string
	dest   string // folder to copy into, or the new full name (rename)
	rename bool   // dest is the full target name of the single source
	filter fsys.Pattern
	mode   int
}

// xferResult is what a job did, gathered on the worker goroutine and used
// on the UI goroutine afterwards.
type xferResult struct {
	files  int
	errs   []string
	moved  [][2]string // comment store updates
	doneOK map[string]bool
	undo   undoStep
}

// copyDialog is F5 (copy) and F6 (move): FreeCommander's dialog with the
// target folder, an "include only" filter and what to do with files that
// are already there.
func (a *App) copyDialog(move bool) {
	srcs := a.selection()
	if len(srcs) == 0 {
		return
	}
	verb := "Copy"
	if move {
		verb = "Move"
	}
	target := a.other().Dir
	if a.single || a.other().Dir == a.cur().Dir {
		target = a.cur().realDir()
	}
	targetField := fText("", &target)
	if len(srcs) == 1 && target == a.cur().Dir {
		// Copying or moving within the folder is mostly a rename: select
		// the file name without its extension.
		target = srcs[0]
		if !move {
			target = fsys.UniqueName(srcs[0])
		}
		if fi, err := os.Stat(srcs[0]); err == nil && fi.IsDir() {
			from := len([]rune(target)) - len([]rune(filepath.Base(target)))
			targetField = targetField.selecting(from, len([]rune(target)))
		} else {
			targetField = targetField.selecting(nameSel(target))
		}
	} else if !strings.HasSuffix(target, string(filepath.Separator)) {
		target += string(filepath.Separator)
	}
	filter := ""
	mode := overAsk
	if !a.cfg.ConfirmOver {
		mode = overAll
	}
	what := filepath.Base(srcs[0])
	if len(srcs) > 1 {
		f, d := a.kinds(srcs)
		what = fmt.Sprintf("%d files and %d folders", f, d)
	}
	ok := a.form(verb, []field{
		fLabel(verb + " " + what + " to:"),
		targetField,
		fText("Only files (*.txt;*.doc):", &filter),
		fChoice("If the target exists:", &mode, overNames...),
	}, formOpts{ok: verb, focus: 1, width: 64, validate: func() string {
		if strings.TrimSpace(target) == "" {
			return "enter a target folder"
		}
		if _, err := fsys.ParsePattern(filter, false); err != nil {
			return err.Error()
		}
		return ""
	}})
	if !ok {
		return
	}
	pat, _ := fsys.ParsePattern(filter, false)
	a.transfer(xfer{move: move, srcs: srcs, filter: pat, mode: mode}, target)
}

// quickTransfer is Shift+F5 / Shift+F6: copy or move to the other panel
// without the dialog.
func (a *App) quickTransfer(move bool) {
	srcs := a.selection()
	if len(srcs) == 0 {
		return
	}
	mode := overAsk
	if !a.cfg.ConfirmOver {
		mode = overAll
	}
	dest := a.other().Dir
	if a.single {
		dest = a.cur().realDir()
	}
	a.transfer(xfer{move: move, srcs: srcs, mode: mode}, dest)
}

// kinds is countKinds for the selection, which may be in an archive.
func (a *App) kinds(paths []string) (files, dirs int) {
	v := a.cur().arc
	if v == nil {
		return countKinds(paths)
	}
	for _, p := range paths {
		if n := v.node(p); n != nil && n.IsDir {
			dirs++
		} else {
			files++
		}
	}
	return
}

func countKinds(paths []string) (files, dirs int) {
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			dirs++
		} else {
			files++
		}
	}
	return
}

// transfer resolves the typed target and runs the job in the background.
func (a *App) transfer(x xfer, target string) {
	if a.arcTransfer(x, target) {
		return
	}
	trailing := strings.HasSuffix(target, "/") || strings.HasSuffix(target, `\`)
	dest := a.absFrom(strings.TrimSpace(target))
	fi, err := os.Stat(dest)
	switch {
	case err == nil && fi.IsDir():
		x.dest = dest
	case len(x.srcs) == 1 && !trailing:
		// "Copy to a new name": the parent folder must exist.
		if pfi, err := os.Stat(filepath.Dir(dest)); err != nil || !pfi.IsDir() {
			a.errorBox("Target", filepath.Dir(dest)+" is not a folder")
			return
		}
		x.dest, x.rename = dest, true
	default:
		if !a.yes("The folder "+clipLeft(dest, a.lay.w-42)+" does not exist. Create it?", "") {
			return
		}
		if err := os.MkdirAll(dest, 0o755); err != nil {
			a.errorBox("Create folder", err.Error())
			return
		}
		x.dest = dest
	}
	a.runTransfer(x)
}

// runTransfer does the work of a job and reports on it.
func (a *App) runTransfer(x xfer) xferResult {
	verb, done := "Copying", "copied"
	if x.move {
		verb, done = "Moving", "moved"
	}
	res := xferResult{doneOK: map[string]bool{}}
	err := a.runTask(verb, func(t *task) error {
		var total, files int64
		for _, s := range x.srcs {
			n, b := a.measure(s, x.filter, t.Canceled)
			files += int64(n)
			total += b
		}
		w := &xferWorker{a: a, t: t, x: &x, res: &res, total: total}
		for _, s := range x.srcs {
			if t.Canceled() {
				return fsys.ErrCanceled
			}
			dst := x.dest
			if !x.rename {
				dst = filepath.Join(x.dest, filepath.Base(s))
			}
			if dst == s {
				if x.move {
					res.errs = append(res.errs, filepath.Base(s)+": source and target are the same")
					continue
				}
				dst = fsys.UniqueName(dst)
			}
			if fsys.IntoItself(s, dst) {
				res.errs = append(res.errs, fmt.Sprintf("cannot %s %s into itself", strings.ToLower(verb[:4]), filepath.Base(s)))
				continue
			}
			if err := w.item(s, dst); err != nil {
				if errors.Is(err, fsys.ErrCanceled) {
					return err
				}
				res.errs = append(res.errs, err.Error())
				continue
			}
			res.doneOK[s] = true
		}
		return nil
	})
	if nerr := a.notes.Move(res.moved...); nerr != nil {
		res.errs = append(res.errs, nerr.Error())
	}
	if x.move {
		res.undo.what = "move of " + filepath.Base(x.srcs[0])
		if len(x.srcs) > 1 {
			res.undo.what = fmt.Sprintf("move of %d items", len(x.srcs))
		}
		a.pushUndo(res.undo)
	}
	for s := range res.doneOK {
		a.unmark(s)
	}
	a.reload()
	switch {
	case len(res.errs) > 0:
		a.errorBox(verb, res.errs...)
	case errors.Is(err, fsys.ErrCanceled):
		a.flash(fmt.Sprintf("Canceled after %d files", res.files))
	default:
		a.flash(fmt.Sprintf("%d files %s", res.files, done))
	}
	return res
}

// unmark drops a path's selection mark in whichever panel shows it.
func (a *App) unmark(path string) {
	for _, p := range a.panels {
		if rel, err := filepath.Rel(p.Dir, path); err == nil && !strings.HasPrefix(rel, "..") {
			delete(p.Marked, rel)
		}
	}
}

// measure counts the files and bytes a job will touch.
func (a *App) measure(path string, filter fsys.Pattern, cancel func() bool) (files int, bytes int64) {
	_ = filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
		if cancel != nil && cancel() {
			return filepath.SkipAll
		}
		if err != nil || d.IsDir() {
			return nil
		}
		if !filter.Empty() && !filter.Match(d.Name()) {
			return nil
		}
		if info, err := d.Info(); err == nil {
			files++
			bytes += info.Size()
		}
		return nil
	})
	return
}

type xferWorker struct {
	a     *App
	t     *task
	x     *xfer
	res   *xferResult
	total int64
	done  atomic.Int64
}

func (w *xferWorker) progress(base int64) func(int64) {
	return func(n int64) { w.t.Progress(base+n, w.total) }
}

// movedTo records a finished move, for the comments and for undo.
func (w *xferWorker) movedTo(src, dst string) {
	w.res.moved = append(w.res.moved, [2]string{src, dst})
	w.res.undo.items = append(w.res.undo.items, [2]string{src, dst})
}

// item copies or moves one file or folder tree.
func (w *xferWorker) item(src, dst string) error {
	if w.t.Canceled() {
		return fsys.ErrCanceled
	}
	fi, err := os.Lstat(src)
	if err != nil {
		return err
	}
	// A plain rename is the quickest move when nothing is filtered out.
	if w.x.move && w.x.filter.Empty() && !fsys.Exists(dst) {
		if err := os.Rename(src, dst); err == nil {
			n, b := w.a.measure(dst, w.x.filter, nil)
			w.res.files += n
			w.t.Progress(w.done.Add(b), w.total)
			w.movedTo(src, dst)
			return nil
		}
	}
	if fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 {
		if dfi, err := os.Stat(dst); err == nil && !dfi.IsDir() {
			return fmt.Errorf("%s: a file of that name is in the way", dst)
		}
		created := !fsys.Exists(dst)
		// Merging: a folder further down may be a link back to the source.
		if !created && fsys.IntoItself(src, dst) {
			return fmt.Errorf("%s: source and target are the same folder", dst)
		}
		if err := os.MkdirAll(dst, fi.Mode().Perm()|0o700); err != nil {
			return err
		}
		if created {
			fsys.CopyXattrs(src, dst)
		}
		if w.x.move {
			w.res.undo.dirs = append(w.res.undo.dirs, movedDir{src, dst, fi.Mode(), fi.ModTime(), created})
		}
		des, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		var firstErr error
		for _, de := range des {
			err := w.item(filepath.Join(src, de.Name()), filepath.Join(dst, de.Name()))
			if errors.Is(err, fsys.ErrCanceled) {
				return err
			}
			if err != nil && firstErr == nil {
				firstErr = err
			}
		}
		_ = os.Chmod(dst, fi.Mode().Perm())
		_ = os.Chtimes(dst, fi.ModTime(), fi.ModTime())
		if w.x.move && firstErr == nil {
			// Only an emptied folder goes; filtered-out files keep it.
			if os.Remove(src) == nil {
				w.res.moved = append(w.res.moved, [2]string{src, dst})
			}
		}
		return firstErr
	}
	if !w.x.filter.Empty() && !w.x.filter.Match(filepath.Base(src)) {
		return nil
	}
	dst, ok, err := w.resolve(src, dst, fi)
	if err != nil || !ok {
		return err
	}
	w.t.Status(src)
	replaces := fsys.Exists(dst)
	defer func() {
		if replaces && w.x.move && !fsys.Exists(src) {
			w.res.undo.replaced++
		}
	}()
	base := w.done.Load()
	if w.x.move {
		if err := os.Rename(src, dst); err == nil {
			w.done.Add(fi.Size())
			w.res.files++
			w.movedTo(src, dst)
			return nil
		}
	}
	cp := fsys.CopyFile
	if w.x.move {
		cp = fsys.CopyFileSync // the source is deleted next
	}
	if err := cp(src, dst, w.progress(base), w.t.Canceled); err != nil {
		return err
	}
	w.done.Add(fi.Size())
	w.res.files++
	if w.x.move {
		if err := os.Remove(src); err != nil {
			return err
		}
		w.movedTo(src, dst)
	}
	return nil
}

// resolve decides what to do when dst exists. It returns the name to
// write to and false to skip the file.
func (w *xferWorker) resolve(src, dst string, fi os.FileInfo) (string, bool, error) {
	dfi, err := os.Lstat(dst)
	if err != nil {
		return dst, true, nil
	}
	if dfi.IsDir() {
		return "", false, fmt.Errorf("%s: a folder of that name is in the way", dst)
	}
	if os.SameFile(fi, dfi) {
		return "", false, fmt.Errorf("%s: source and target are the same file", filepath.Base(src))
	}
	for {
		switch w.x.mode {
		case overAll:
			return dst, true, nil
		case overSkip:
			return "", false, nil
		case overOlder:
			return dst, dfi.ModTime().Before(fi.ModTime()), nil
		case overSmaller:
			return dst, dfi.Size() < fi.Size(), nil
		case overRename:
			return fsys.UniqueName(dst), true, nil
		}
		var r rune
		w.t.UI(func() {
			r = w.a.lineAsk(
				fmt.Sprintf("Overwrite %s (%s, %s) with %s (%s, %s)?", clip(dst, 40), human(dfi.Size()),
					fmtDate(dfi.ModTime(), w.a.cfg.DateFormat)+" "+dfi.ModTime().Format("15:04"),
					"the source", human(fi.Size()), fmtDate(fi.ModTime(), w.a.cfg.DateFormat)+" "+fi.ModTime().Format("15:04")),
				"[Y]es  [A]ll  [O]lder all  [N]o  [S]kip all  [R]ename  Enter = no, Esc = stop", "", "yaonsr", 'n')
		})
		switch r {
		case 'y':
			return dst, true, nil
		case 'n':
			return "", false, nil
		case 'a':
			w.x.mode = overAll
		case 'o':
			w.x.mode = overOlder
		case 's':
			w.x.mode = overSkip
		case 'r':
			return fsys.UniqueName(dst), true, nil
		default:
			w.t.cancel.Store(true)
			return "", false, fsys.ErrCanceled
		}
	}
}

// ---------------------------------------------------------------- clipboard

// fileClip is the internal file clipboard (Edit > Cut / Copy / Paste).
type fileClip struct {
	paths []string
	cut   bool
}

// clipFiles is Ctrl+X / Ctrl+C: remember the selection for Ctrl+V. The
// paths go onto the system clipboard as text too.
func (a *App) clipFiles(cut bool) {
	sel := a.selection()
	if len(sel) == 0 {
		return
	}
	a.clip = fileClip{paths: sel, cut: cut}
	_ = a.setClipboard(strings.Join(sel, "\n"))
	verb := "copied"
	if cut {
		verb = "cut"
	}
	a.flash(fmt.Sprintf("%d items %s to the clipboard - Ctrl+V pastes them", len(sel), verb))
}

// pasteFiles is Ctrl+V: copy (or move, after Cut) into the active panel.
func (a *App) pasteFiles() {
	if len(a.clip.paths) == 0 {
		a.flash("The clipboard holds no files")
		return
	}
	var srcs []string
	for _, p := range a.clip.paths {
		if fsys.Exists(p) {
			srcs = append(srcs, p)
		}
	}
	if len(srcs) == 0 {
		a.clip = fileClip{}
		a.flash("The files on the clipboard are gone")
		return
	}
	mode := overAsk
	if !a.cfg.ConfirmOver {
		mode = overAll
	}
	a.runTransfer(xfer{move: a.clip.cut, srcs: srcs, dest: a.cur().Dir, mode: mode})
	if a.clip.cut {
		a.clip = fileClip{}
	}
}
