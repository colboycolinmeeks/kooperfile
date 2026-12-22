package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

// undoStep is a rename or move that Ctrl+Z can take back.
type undoStep struct {
	what     string      // "rename of a.txt"
	rename   bool        // names changed within their folders, all at once
	items    [][2]string // what went from where to where, in that order
	dirs     []movedDir  // folders whose content was moved piece by piece, parents first
	replaced int         // files that were overwritten, which cannot come back
}

// movedDir is a folder that was made, or merged into, at to.
type movedDir struct {
	from, to string
	mode     os.FileMode
	mod      time.Time
	made     bool // to did not exist before
}

const maxUndo = 20

func (a *App) pushUndo(s undoStep) {
	if len(s.items) == 0 {
		return
	}
	a.undo = append(a.undo, s)
	if len(a.undo) > maxUndo {
		a.undo = a.undo[1:]
	}
}

// undoLast is Ctrl+Z: put back what the last rename or move of this session
// moved. Nothing is ever overwritten for it.
func (a *App) undoLast() {
	if len(a.undo) == 0 {
		a.flash("Nothing to undo: only renaming and moving can be undone")
		return
	}
	s := a.undo[len(a.undo)-1]
	detail := ""
	if s.replaced > 0 {
		detail = fmt.Sprintf("%d replaced files stay lost", s.replaced)
	}
	if !a.yes("Undo the "+clip(s.what, a.lay.w-20)+"?", detail) {
		return
	}
	a.undo = a.undo[:len(a.undo)-1]
	var back, dirs [][2]string
	var errs []string
	var err error
	left := 0
	if s.rename {
		back, errs = a.undoRename(s)
	} else {
		err = a.runTask("Undo", func(t *task) error {
			var err error
			back, dirs, errs, left, err = undoMove(s, t)
			return err
		})
		if nerr := a.notes.Move(append(dirs, back...)...); nerr != nil {
			errs = append(errs, nerr.Error())
		}
	}
	if errors.Is(err, fsys.ErrCanceled) {
		// What is left can still be undone.
		s.items = s.items[:left]
		a.pushUndo(s)
	}
	a.reload()
	if len(back) == 1 && filepath.Dir(back[0][1]) == a.cur().Dir {
		a.focusOn(filepath.Base(back[0][1]))
	}
	switch {
	case len(errs) > 0:
		a.errorBox("Undo", errs...)
	case err != nil:
		a.flash(fmt.Sprintf("Canceled: %d items put back", len(back)))
	default:
		a.flash(fmt.Sprintf("Undone: %d items put back", len(back)))
	}
}

// undoRename gives items their old names back, leaving out those that are
// gone or whose old name is taken.
func (a *App) undoRename(s undoStep) (back [][2]string, errs []string) {
	var plan []renameItem
	for _, it := range s.items {
		if !fsys.Exists(it[1]) {
			errs = append(errs, it[1]+" is no longer there")
			continue
		}
		plan = append(plan, renameItem{from: it[1], to: it[0]})
	}
	// Leaving one out can keep the name of another taken, so go on until
	// nothing changes.
	for again := true; again; {
		again = false
		for i, it := range plan {
			if !fsys.Exists(it.to) {
				continue
			}
			free := false
			for _, o := range plan {
				free = free || fsys.SameItem(o.from, it.to)
			}
			if !free {
				errs = append(errs, it.to+" exists again")
				plan = append(plan[:i:i], plan[i+1:]...)
				again = true
				break
			}
		}
	}
	back, rerrs := a.applyRenames(plan)
	return back, append(errs, rerrs...)
}

// undoMove moves items back, the last one first. left is how many it did not
// get to before a cancel, and dirs the folders it made again. It runs on a task.
func undoMove(s undoStep, t *task) (back, dirs [][2]string, errs []string, left int, err error) {
	remade := map[int]bool{}
	for i, d := range s.dirs {
		if fsys.Exists(d.from) {
			continue
		}
		if err := os.MkdirAll(d.from, d.mode.Perm()|0o700); err == nil {
			fsys.CopyXattrs(d.to, d.from)
			remade[i] = true
		}
	}
	step := t.step(len(s.items))
	for i := len(s.items) - 1; i >= 0; i-- {
		from, to := s.items[i][1], s.items[i][0]
		if !step(len(s.items)-1-i, from) {
			left, err = i+1, fsys.ErrCanceled
			break
		}
		e := moveBack(from, to, t.Canceled)
		if errors.Is(e, fsys.ErrCanceled) {
			left, err = i+1, e
			break
		}
		if e != nil {
			errs = append(errs, e.Error())
			continue
		}
		back = append(back, [2]string{from, to})
	}
	for i := len(s.dirs) - 1; i >= 0; i-- {
		d := s.dirs[i]
		if remade[i] {
			_ = os.Chmod(d.from, d.mode.Perm())
			_ = os.Chtimes(d.from, d.mod, d.mod)
			dirs = append(dirs, [2]string{d.to, d.from})
		}
		if d.made && err == nil {
			_ = os.Remove(d.to) // only when it is empty
		}
	}
	return back, dirs, errs, left, err
}

// moveBack moves one item to a place that must be free.
func moveBack(from, to string, cancel func() bool) error {
	fi, err := os.Lstat(from)
	if err != nil {
		return fmt.Errorf("%s is no longer there", from)
	}
	if fsys.Exists(to) && !fsys.SameItem(from, to) {
		return fmt.Errorf("%s exists again", to)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	err = os.Rename(from, to)
	if err == nil || fi.IsDir() {
		return err
	}
	// Another disk: the copy must be safe before this one is deleted.
	if err := fsys.CopyFileSync(from, to, nil, cancel); err != nil {
		return err
	}
	return os.Remove(from)
}
