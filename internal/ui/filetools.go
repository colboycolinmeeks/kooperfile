package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/gdamore/tcell/v2"

	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

// ---------------------------------------------------------------- checksums

// createChecksums is Ctrl+K: FreeCommander's "Create checksums". The sums
// are written in the usual "hash *name" format that md5sum and sha256sum
// -c read too.
func (a *App) createChecksums() {
	sel := a.selection()
	if len(sel) == 0 {
		return
	}
	method := 2 // SHA256
	each := false
	ext := func() string { return strings.ToLower(fsys.HashMethods[method]) }
	name := filepath.Base(a.cur().Dir)
	if len(sel) == 1 {
		name = filepath.Base(sel[0])
	}
	target := filepath.Join(a.cur().Dir, name+"."+ext())
	last := method
	fields := []field{
		fChoice("Method:", &method, fsys.HashMethods...),
		fText("Checksum file:", &target),
		fCheck("One checksum file for each file", &each),
	}
	if !a.form("Create checksums", fields, formOpts{ok: "Create", width: 64, changed: func() {
		if method != last {
			old := "." + strings.ToLower(fsys.HashMethods[last])
			if strings.HasSuffix(target, old) {
				target = strings.TrimSuffix(target, old) + "." + ext()
				fields[1].ed.set(target)
			}
			last = method
		}
	}}) {
		return
	}
	m := fsys.HashMethods[method]
	base := a.cur().Dir
	// Gather the files, walking into folders.
	var files []string
	for _, s := range sel {
		_ = filepath.WalkDir(s, func(p string, d os.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				files = append(files, p)
			}
			return nil
		})
	}
	dst := a.absFrom(target)
	outs := []string{dst}
	if each {
		outs = nil
		for _, f := range files {
			outs = append(outs, f+"."+strings.ToLower(m))
		}
	}
	if !a.replaceOK(outs...) {
		return
	}
	var lines []string
	var errs []string
	written := 0
	err := a.runTask("Creating checksums", func(t *task) error {
		for i, f := range files {
			if t.Canceled() {
				return fsys.ErrCanceled
			}
			if f == dst {
				continue
			}
			t.Status(f)
			t.Progress(int64(i), int64(len(files)))
			sum, err := fsys.HashFile(f, m, t.Canceled)
			if err != nil {
				if errors.Is(err, fsys.ErrCanceled) {
					return err
				}
				errs = append(errs, err.Error())
				continue
			}
			if each {
				line := sum + " *" + filepath.Base(f) + "\n"
				if err := os.WriteFile(f+"."+strings.ToLower(m), []byte(line), 0o644); err != nil {
					errs = append(errs, err.Error())
					continue
				}
				written++
				continue
			}
			rel, _ := filepath.Rel(filepath.Dir(dst), f)
			if strings.HasPrefix(rel, "..") {
				rel, _ = filepath.Rel(base, f)
			}
			lines = append(lines, sum+" *"+filepath.ToSlash(rel))
		}
		return nil
	})
	if err == nil && !each && len(lines) > 0 {
		if werr := os.WriteFile(dst, []byte(strings.Join(lines, "\n")+"\n"), 0o644); werr != nil {
			errs = append(errs, werr.Error())
		} else {
			written = 1
		}
	}
	a.reload()
	if len(errs) > 0 {
		a.errorBox("Checksums", errs...)
		return
	}
	if each {
		a.flash(fmt.Sprintf("%d checksum files written", written))
	} else if written > 0 {
		a.flash(fmt.Sprintf("%d %s checksums written to %s", len(lines), m, filepath.Base(dst)))
	}
}

// verifyChecksums is File > Verify checksums, and Enter on a checksum file.
func (a *App) verifyChecksums() {
	path, e, ok := a.target()
	if !ok || e.IsDir {
		return
	}
	if _, ok := fsys.HashMethodFor(path); !ok {
		a.flash("Put the cursor on a .md5, .sha1, .sha256 or .sha512 file")
		return
	}
	a.verifyFile(path)
}

func (a *App) verifyFile(path string) {
	method, _ := fsys.HashMethodFor(path)
	sums, err := fsys.ReadChecksums(path)
	if err != nil {
		a.errorBox("Verify", err.Error())
		return
	}
	dir := filepath.Dir(path)
	results := make([]string, len(sums))
	bad := 0
	err = a.runTask("Verifying checksums", func(t *task) error {
		for i, s := range sums {
			if t.Canceled() {
				return fsys.ErrCanceled
			}
			f := filepath.Join(dir, filepath.FromSlash(s.Name))
			t.Status(f)
			t.Progress(int64(i), int64(len(sums)))
			got, err := fsys.HashFile(f, method, t.Canceled)
			switch {
			case errors.Is(err, fsys.ErrCanceled):
				return err
			case os.IsNotExist(err):
				results[i] = "MISSING  " + s.Name
				bad++
			case err != nil:
				results[i] = "ERROR    " + s.Name + ": " + err.Error()
				bad++
			case !strings.EqualFold(got, s.Sum):
				results[i] = "FAILED   " + s.Name
				bad++
			default:
				results[i] = "OK       " + s.Name
			}
		}
		return nil
	})
	if errors.Is(err, fsys.ErrCanceled) {
		a.flash("Verification canceled")
		return
	}
	// Problems first.
	sort.SliceStable(results, func(i, j int) bool {
		return !strings.HasPrefix(results[i], "OK") && strings.HasPrefix(results[j], "OK")
	})
	title := fmt.Sprintf("%s: all %d files OK", filepath.Base(path), len(sums))
	if bad > 0 {
		title = fmt.Sprintf("%s: %d of %d files failed", filepath.Base(path), bad, len(sums))
	}
	a.runList(&listBox{title: title, items: results, width: 60, footer: "Esc close",
		style: func(i int) (st tcell.Style, ok bool) {
			if !strings.HasPrefix(results[i], "OK") {
				return a.th.Side[a.hook].Error, true
			}
			return st, false
		}})
}

// ---------------------------------------------------------------- split / combine

// splitFile is File > Split: cut a file into parts, with a .split file
// that Combine uses to check the result.
func (a *App) splitFile() {
	path, e, ok := a.target()
	if !ok || e.IsDir {
		return
	}
	size := "100M"
	presets := []string{"(as typed)", "1440K (floppy)", "100M", "650M (CD)", "4095M (FAT32)"}
	preset := 0
	target := a.other().realDir()
	var part int64
	fields := []field{
		fLabel(fmt.Sprintf("Split %s (%s)", e.Name, human(e.Size))),
		fText("Part size (e.g. 1440K, 100M):", &size),
		fChoice("Preset:", &preset, presets...),
		fText("Write the parts to:", &target),
	}
	if !a.form("Split", fields, formOpts{ok: "Split", width: 64, changed: func() {
		if preset > 0 {
			size = strings.Fields(presets[preset])[0]
			fields[1].ed.set(size)
		}
	}, validate: func() string {
		var err error
		if part, err = fsys.ParseSize(size); err != nil {
			return err.Error()
		}
		if part <= 0 {
			return "the part size must be more than 0"
		}
		if e.Size/part > 9999 {
			return "that would make more than 9999 parts"
		}
		return ""
	}}) {
		return
	}
	dir := a.absFrom(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		a.errorBox("Split", err.Error())
		return
	}
	if fi, err := os.Stat(path); err == nil {
		outs := fsys.SplitParts(filepath.Base(path), fi.Size(), dir, part)
		if !a.replaceOK(append(outs, filepath.Join(dir, filepath.Base(path)+".split"))...) {
			return
		}
	}
	var parts []string
	err := a.runTask("Splitting "+e.Name, func(t *task) error {
		var err error
		parts, err = fsys.SplitFile(path, dir, part, func(n int64) { t.Progress(n, e.Size) }, t.Canceled)
		return err
	})
	a.reload()
	switch {
	case errors.Is(err, fsys.ErrCanceled):
		a.flash("Split canceled")
	case err != nil:
		a.errorBox("Split", err.Error())
	default:
		a.flash(fmt.Sprintf("%s split into %d parts in %s", e.Name, len(parts), dir))
	}
}

// combineFiles is File > Combine files: put the cursor on name.001 (or
// name.split).
func (a *App) combineFiles() {
	path, e, ok := a.target()
	if !ok || e.IsDir {
		return
	}
	info, err := fsys.FindParts(path)
	if err != nil {
		a.errorBox("Combine", err.Error(), "Put the cursor on the .001 part or the .split file.")
		return
	}
	target := filepath.Join(a.other().realDir(), info.Name)
	check := "size and SHA-256 are checked"
	if info.SHA256 == "" {
		check = "no .split file: the result cannot be checked"
	}
	if !a.form("Combine files", []field{
		fLabel(fmt.Sprintf("%d parts of %s (%s)", len(info.Parts), info.Name, check)),
		fText("Combine to:", &target),
	}, formOpts{ok: "Combine", width: 64, focus: 1}) {
		return
	}
	dst := a.absFrom(target)
	if !a.replaceOK(dst) {
		return
	}
	err = a.runTask("Combining "+info.Name, func(t *task) error {
		return fsys.CombineFiles(info, dst, func(n int64) { t.Progress(n, info.Size) }, t.Canceled)
	})
	a.reload()
	switch {
	case errors.Is(err, fsys.ErrCanceled):
		a.flash("Combine canceled")
	case err != nil:
		a.errorBox("Combine", err.Error())
	default:
		a.flash(info.Name + " combined")
	}
}

// ---------------------------------------------------------------- compare files

// compareFiles is File > Compare files: the two selected files, or the
// file under the cursor and the file of the same name in the other panel.
// It runs Settings > Compare command (diff by default).
func (a *App) compareFiles() {
	var f1, f2 string
	if files := a.selectedFiles(); len(files) == 2 {
		f1, f2 = files[0], files[1]
	} else if path, e, ok := a.target(); ok && !e.IsDir {
		f1 = path
		o := a.other()
		if _, ok := o.entry(e.Name); ok {
			f2 = o.path(e.Name)
		} else if f, ok := o.curFile(); ok {
			f2 = o.path(f.Name)
		}
	}
	if f1 == "" || f2 == "" {
		a.flash("Select two files, or put the cursor on a file that is in both panels")
		return
	}
	line := strings.NewReplacer("%1", quote(f1), "%2", quote(f2)).Replace(a.cfg.CompareCmd())
	if err := a.runForeground(a.shellCmd(line), a.cur().Dir, false); err != nil {
		a.flash(err.Error())
	}
}
