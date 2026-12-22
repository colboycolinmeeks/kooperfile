package ui

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
	"github.com/colboycolinmeeks/kooperfile/internal/trash"
)

// timeSlack allows for file systems that store times coarsely (FAT keeps
// two-second times).
const timeSlack = 2 * time.Second

// compareFolders is Alt+V: FreeCommander's Compare folders. The files
// that are missing from the other panel, or newer than the copy there,
// are selected in each panel.
func (a *App) compareFolders() {
	if a.single {
		a.single = false
	}
	by := 0
	if !a.form("Compare folders", []field{
		fLabel("Select the files that differ between the two panels."),
		fChoice("Compare by:", &by, "Date and size", "Size only", "Content"),
	}, formOpts{ok: "Compare", focus: 1}) {
		return
	}
	l, r := a.panels[0], a.panels[1]
	// The worker reads copies, so the panels may be redrawn meanwhile.
	lfiles, rfiles := l.Files, r.Files
	rByName := map[string]fsys.Entry{}
	for _, f := range rfiles {
		rByName[f.Name] = f
	}
	lByName := map[string]fsys.Entry{}
	for _, f := range lfiles {
		lByName[f.Name] = f
	}
	lpath, rpath := l.path, r.path
	lm, rm := map[string]bool{}, map[string]bool{}
	var nl, nr, same int
	both := func(n string) {
		lm[n], rm[n] = true, true
		nl++
		nr++
	}
	err := a.runTask("Comparing", func(t *task) error {
		for _, f := range lfiles {
			if t.Canceled() {
				return fsys.ErrCanceled
			}
			o, ok := rByName[f.Name]
			if !ok {
				lm[f.Name] = true
				nl++
				continue
			}
			t.Status(f.Name)
			switch by {
			case 0:
				switch d := f.ModTime.Sub(o.ModTime); {
				case d > timeSlack:
					lm[f.Name] = true
					nl++
				case d < -timeSlack:
					rm[f.Name] = true
					nr++
				case f.Size != o.Size:
					both(f.Name)
				default:
					same++
				}
			case 1:
				if f.Size != o.Size {
					both(f.Name)
				} else {
					same++
				}
			default:
				eq, err := sameContent(lpath(f.Name), rpath(f.Name), t.Canceled)
				if errors.Is(err, fsys.ErrCanceled) {
					return err
				}
				if !eq {
					both(f.Name)
				} else {
					same++
				}
			}
		}
		for _, f := range rfiles {
			if _, ok := lByName[f.Name]; !ok {
				rm[f.Name] = true
				nr++
			}
		}
		return nil
	})
	l.Marked, r.Marked = lm, rm
	if errors.Is(err, fsys.ErrCanceled) {
		a.flash("Compare canceled")
		return
	}
	a.flash(fmt.Sprintf("Selected: %d on the left, %d on the right; %d files are the same", nl, nr, same))
}

// sameContent compares two files byte for byte.
func sameContent(p1, p2 string, cancel func() bool) (bool, error) {
	f1, err := fsys.OpenRegular(p1)
	if err != nil {
		return false, err
	}
	defer f1.Close()
	f2, err := fsys.OpenRegular(p2)
	if err != nil {
		return false, err
	}
	defer f2.Close()
	b1, b2 := make([]byte, 128<<10), make([]byte, 128<<10)
	for {
		if cancel() {
			return false, fsys.ErrCanceled
		}
		n1, e1 := io.ReadFull(f1, b1)
		n2, e2 := io.ReadFull(f2, b2)
		if n1 != n2 || !bytes.Equal(b1[:n1], b2[:n2]) {
			return false, nil
		}
		if e1 == io.EOF || e1 == io.ErrUnexpectedEOF {
			return e2 == io.EOF || e2 == io.ErrUnexpectedEOF, nil
		}
		if e1 != nil {
			return false, e1
		}
		if e2 != nil {
			return false, e2
		}
	}
}

// ---------------------------------------------------------------- synchronize

// syncOp is one step of a synchronization plan.
type syncOp struct {
	rel    string
	toLeft bool // copy right to left (else left to right)
	del    bool // delete rel on the target side
	dir    bool
	size   int64
	why    string
	skip   bool

	conflict bool  // the files differ and neither is newer: the user picks a side
	altSize  int64 // size of the file on the other side of a conflict
}

// turn makes a conflict copy the other way.
func (op *syncOp) turn(toLeft bool) {
	if op.toLeft != toLeft {
		op.toLeft = toLeft
		op.size, op.altSize = op.altSize, op.size
	}
}

// synchronize is Alt+S: FreeCommander's Synchronize folders. It works out
// a plan, shows it, and carries out the steps that are left ticked.
func (a *App) synchronize() {
	a.single = false
	l, r := a.panels[0].Dir, a.panels[1].Dir
	if fsys.InsideDir(l, r) || fsys.InsideDir(r, l) {
		a.errorBox("Synchronize", "the folders are the same, or one is inside the other")
		return
	}
	dir, sub, mirror, content := 2, true, false, false
	if !a.form("Synchronize", []field{
		fLabel("Left:  " + clipLeft(l, 60)),
		fLabel("Right: " + clipLeft(r, 60)),
		fChoice("Direction:", &dir, "Left → Right", "Right → Left", "Both ways (newer wins)"),
		fCheck("Include subfolders", &sub),
		fCheck("Delete what is not in the source (one way only)", &mirror),
		fCheck("Compare content when date and size agree", &content),
	}, formOpts{ok: "Compare", focus: 2, width: 72}) {
		return
	}
	var plan []syncOp
	var unread []string
	err := a.runTask("Comparing folders", func(t *task) error {
		lf, lbad, err := scanTree(l, sub, a.cfg.ShowHidden, t)
		if err != nil {
			return err
		}
		rf, rbad, err := scanTree(r, sub, a.cfg.ShowHidden, t)
		if err != nil {
			return err
		}
		// What could not be read is unknown, not missing: without a full
		// picture of both sides nothing is deleted.
		unread = append(lbad, rbad...)
		plan = syncPlan(lf, rf, dir, mirror && len(unread) == 0)
		if content {
			for rel, li := range lf {
				ri, ok := rf[rel]
				if !ok || li.IsDir() || ri.IsDir() || li.Size() != ri.Size() || !sameTime(li.ModTime(), ri.ModTime()) {
					continue
				}
				t.Status(rel)
				eq, err := sameContent(filepath.Join(l, rel), filepath.Join(r, rel), t.Canceled)
				if err != nil {
					return err
				}
				if !eq {
					op := syncOp{rel: rel, toLeft: dir == 1, size: li.Size(), why: "content differs"}
					if dir == 2 {
						op = conflictOp(rel, li, ri, "content differs")
					}
					plan = append(plan, op)
				}
			}
			sort.Slice(plan, func(i, j int) bool { return plan[i].rel < plan[j].rel })
		}
		plan = withoutUnread(plan, unread)
		return nil
	})
	if err != nil {
		if !errors.Is(err, fsys.ErrCanceled) {
			a.errorBox("Synchronize", err.Error())
		}
		return
	}
	if len(unread) > 0 && !a.yes(
		fmt.Sprintf("%d items could not be read. Leave them out, and delete nothing?", len(unread)),
		strings.Join(unread, ", ")) {
		return
	}
	if len(plan) == 0 && len(unread) > 0 {
		a.info("Synchronize", "No differences in what could be read.")
		return
	}
	if len(plan) == 0 {
		a.info("Synchronize", "The folders are already the same.")
		return
	}
	if !a.reviewPlan(plan) {
		return
	}
	a.runPlan(l, r, plan)
}

func sameTime(t1, t2 time.Time) bool {
	d := t1.Sub(t2)
	return d < timeSlack && d > -timeSlack
}

// conflictOp is a step for two files that differ though neither is newer.
// It starts unticked, pointing left to right.
func conflictOp(rel string, l, r os.FileInfo, why string) syncOp {
	return syncOp{rel: rel, size: l.Size(), altSize: r.Size(), conflict: true, skip: true,
		why: "conflict: " + why + ", ←/→ picks the copy to make"}
}

// withoutUnread drops the steps for items that could not be read, or that
// are inside such a folder.
func withoutUnread(plan []syncOp, unread []string) []syncOp {
	out := plan[:0]
	for _, op := range plan {
		known := true
		for _, u := range unread {
			known = known && !fsys.Inside(op.rel, u)
		}
		if known {
			out = append(out, op)
		}
	}
	return out
}

// scanTree lists everything under root by relative path. unread has the
// items that could not be read; a root that cannot be read is an error.
func scanTree(root string, sub, hidden bool, t *task) (out map[string]os.FileInfo, unread []string, err error) {
	out = map[string]os.FileInfo{}
	err = filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if p == root {
			return err
		}
		if t.Canceled() {
			return fsys.ErrCanceled
		}
		if !hidden && strings.HasPrefix(filepath.Base(p), ".") {
			if fi != nil && fi.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if fi != nil {
			out[rel] = fi
		}
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) { // not just deleted meanwhile
				unread = append(unread, rel)
			}
			return nil
		}
		if fi.IsDir() && !sub {
			return filepath.SkipDir
		}
		return nil
	})
	return out, unread, err
}

// syncPlan works out the copies (and deletions) that make the trees
// agree. dir: 0 left to right, 1 right to left, 2 both ways.
func syncPlan(lf, rf map[string]os.FileInfo, dir int, mirror bool) []syncOp {
	var plan []syncOp
	covered := func(rel string, m map[string]os.FileInfo, planned map[string]bool) bool {
		// A file inside a folder that is copied whole needs no step.
		for d := filepath.Dir(rel); d != "."; d = filepath.Dir(d) {
			if planned[d] {
				return true
			}
		}
		return false
	}
	add := func(src, dst map[string]os.FileInfo, toLeft bool, mine map[string]bool) {
		keys := make([]string, 0, len(src))
		for k := range src {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, rel := range keys {
			fi := src[rel]
			if covered(rel, src, mine) {
				continue
			}
			o, ok := dst[rel]
			switch {
			case !ok:
				mine[rel] = fi.IsDir()
				plan = append(plan, syncOp{rel: rel, toLeft: toLeft, dir: fi.IsDir(), size: fi.Size(), why: "missing"})
			case fi.IsDir() || o.IsDir():
				if fi.IsDir() != o.IsDir() {
					plan = append(plan, syncOp{rel: rel, toLeft: toLeft, why: "file/folder clash", skip: true})
				}
			case fi.ModTime().Sub(o.ModTime()) > timeSlack:
				plan = append(plan, syncOp{rel: rel, toLeft: toLeft, size: fi.Size(), why: "newer"})
			case dir == 2:
				// The older file is dealt with from the other side, which
				// also makes one step, not two, of a conflict.
				if !toLeft && fi.Size() != o.Size() && o.ModTime().Sub(fi.ModTime()) <= timeSlack {
					plan = append(plan, conflictOp(rel, fi, o, "same date, other size"))
				}
			case fi.Size() != o.Size() || o.ModTime().Sub(fi.ModTime()) > timeSlack:
				why := "differs"
				if o.ModTime().Sub(fi.ModTime()) > timeSlack {
					why = "target is newer"
				}
				plan = append(plan, syncOp{rel: rel, toLeft: toLeft, size: fi.Size(), why: why})
			}
		}
	}
	lm, rm := map[string]bool{}, map[string]bool{}
	switch dir {
	case 0:
		add(lf, rf, false, lm)
	case 1:
		add(rf, lf, true, rm)
	default:
		add(lf, rf, false, lm)
		add(rf, lf, true, rm)
	}
	if mirror && dir != 2 {
		src, dst := lf, rf
		if dir == 1 {
			src, dst = rf, lf
		}
		gone := map[string]bool{}
		keys := make([]string, 0, len(dst))
		for k := range dst {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, rel := range keys {
			if _, ok := src[rel]; ok || covered(rel, dst, gone) {
				continue
			}
			gone[rel] = true
			plan = append(plan, syncOp{rel: rel, toLeft: dir == 1, del: true, dir: dst[rel].IsDir(), why: "not in the source"})
		}
	}
	sort.SliceStable(plan, func(i, j int) bool { return plan[i].rel < plan[j].rel })
	return plan
}

func (op syncOp) String() string {
	arrow := "→"
	if op.toLeft {
		arrow = "←"
	}
	if op.del {
		arrow = "✗"
	}
	tick := "[x]"
	if op.skip {
		tick = "[ ]"
	}
	name := op.rel
	if op.dir {
		name += string(filepath.Separator)
	}
	return fmt.Sprintf("%s %s %s  (%s)", tick, arrow, name, op.why)
}

// reviewPlan shows the plan: Space ticks or unticks a step, Enter runs
// the ticked steps, Esc cancels. On a conflict Left and Right choose which
// way to copy, and tick it.
func (a *App) reviewPlan(plan []syncOp) bool {
	lb := &listBox{full: true, footer: "Space tick/untick   Enter synchronize   Esc cancel"}
	fill := func() {
		lb.items = lb.items[:0]
		n := 0
		for _, op := range plan {
			lb.items = append(lb.items, op.String())
			if !op.skip {
				n++
			}
		}
		lb.title = fmt.Sprintf("Synchronize: %d of %d steps ticked   → left to right   ← right to left   ✗ delete", n, len(plan))
	}
	fill()
	lb.keys = func(lb *listBox, ev *tcell.EventKey) int {
		if ev.Key() == tcell.KeyRune && ev.Rune() == ' ' || ev.Key() == tcell.KeyInsert {
			plan[lb.cur].skip = !plan[lb.cur].skip
			lb.cur++
			fill()
			return lbNone
		}
		if k := ev.Key(); (k == tcell.KeyLeft || k == tcell.KeyRight) && plan[lb.cur].conflict {
			plan[lb.cur].turn(k == tcell.KeyLeft)
			plan[lb.cur].skip = false
			fill()
			return lbNone
		}
		return lbPass
	}
	return a.runList(lb) >= 0
}

// runPlan carries out the ticked steps.
func (a *App) runPlan(l, r string, plan []syncOp) {
	var errs []string
	done := 0
	var gone []string // to delete: done first, and together
	for _, op := range plan {
		if op.del && !op.skip {
			root := r
			if op.toLeft {
				root = l
			}
			gone = append(gone, filepath.Join(root, op.rel))
		}
	}
	side := func(op syncOp) (src, dst string) {
		src, dst = filepath.Join(l, op.rel), filepath.Join(r, op.rel)
		if op.toLeft {
			src, dst = dst, src
		}
		return src, dst
	}
	err := a.runTask("Synchronizing", func(t *task) error {
		remove := trash.MoveAll
		if !a.cfg.UseTrash {
			remove = func(paths []string, step func(int, string) bool) []error {
				out := make([]error, len(paths))
				for i, p := range paths {
					step(i, p)
					out[i] = fsys.Remove(p, t.Canceled)
				}
				return out
			}
		}
		for _, err := range remove(gone, t.step(len(gone))) {
			switch {
			case errors.Is(err, trash.ErrStopped), errors.Is(err, fsys.ErrCanceled):
				return fsys.ErrCanceled
			case err != nil:
				errs = append(errs, err.Error())
			default:
				done++
			}
		}
		// A folder's own size says nothing: count what is in it.
		var bytes, total int64
		for i, op := range plan {
			if op.skip || op.del {
				continue
			}
			if op.dir {
				src, _ := side(op)
				_, plan[i].size = fsys.TreeSize(src, t.Canceled)
			}
			total += plan[i].size
		}
		for _, op := range plan {
			if op.skip || op.del {
				continue
			}
			if t.Canceled() {
				return fsys.ErrCanceled
			}
			src, dst := side(op)
			t.Status(op.rel)
			base := bytes
			progress := func(n int64) { t.Progress(base+n, total) }
			var err error
			if op.dir {
				err = fsys.Copy(src, dst, progress, t.Canceled)
			} else if err = os.MkdirAll(filepath.Dir(dst), 0o755); err == nil {
				err = fsys.CopyFile(src, dst, progress, t.Canceled)
			}
			bytes += op.size
			t.Progress(bytes, total)
			if errors.Is(err, fsys.ErrCanceled) {
				return err
			}
			if err != nil {
				errs = append(errs, err.Error())
				continue
			}
			done++
		}
		return nil
	})
	a.reload()
	switch {
	case len(errs) > 0:
		a.errorBox("Synchronize", errs...)
	case errors.Is(err, fsys.ErrCanceled):
		a.flash(fmt.Sprintf("Synchronize canceled after %d steps", done))
	default:
		a.flash(fmt.Sprintf("Synchronized: %d steps done", done))
	}
}
