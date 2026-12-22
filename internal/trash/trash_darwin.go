//go:build darwin

package trash

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// errDenied means that kf may not control Finder.
var errDenied = errors.New("not permitted to use Finder")

// finderDelete asks Finder to trash the paths, all in one go: starting
// osascript takes longer than the work. Tests replace it.
var finderDelete = func(paths []string) error {
	var items []string
	for _, p := range paths {
		esc := strings.ReplaceAll(strings.ReplaceAll(p, `\`, `\\`), `"`, `\"`)
		items = append(items, `POSIX file "`+esc+`" as alias`)
	}
	script := `tell application "Finder" to delete {` + strings.Join(items, ", ") + `}`
	out, err := exec.Command("osascript", "-e", script).CombinedOutput()
	if err != nil && strings.Contains(string(out), "-1743") {
		return errDenied
	}
	return err
}

// batch is how many items go to Finder at a time; a cancel waits for that.
const batch = 100

// MoveAll sends paths to the Trash; see Move. It returns an error for each
// path, nil when it went. step is called with the number of paths dealt
// with; when it returns false the rest is left alone, with ErrStopped.
func MoveAll(paths []string, step func(done int, path string) bool) []error {
	errs := make([]error, len(paths))
	denied := false
	for start := 0; start < len(paths); start += batch {
		end := min(start+batch, len(paths))
		if !step(start, paths[start]) {
			return stopped(errs, start)
		}
		sent := map[int]bool{}
		var abs []string
		for i := start; i < end && !denied; i++ {
			p, err := filepath.Abs(paths[i])
			if err != nil {
				continue
			}
			if fi, err := os.Lstat(p); err == nil && fi.Mode()&os.ModeSymlink == 0 {
				sent[i] = true
				abs = append(abs, p)
			}
		}
		if len(abs) > 0 {
			denied = errors.Is(finderDelete(abs), errDenied)
		}
		// One bad item can stop the whole batch: whatever is still there
		// gets another try by itself.
		for i := start; i < end; i++ {
			if _, err := os.Lstat(paths[i]); sent[i] && os.IsNotExist(err) {
				continue
			}
			if !step(i, paths[i]) {
				return stopped(errs, i)
			}
			errs[i] = move(paths[i], denied)
		}
	}
	return errs
}

// Move sends path to the macOS Trash. It asks Finder first (which supports
// "Put Back"); if that is not permitted it moves the item into ~/.Trash.
// A symlink never goes through Finder: an AppleScript alias resolves to the
// link's target, so Finder would trash the target and leave the link.
func Move(path string) error { return move(path, false) }

func move(path string, denied bool) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	fi, err := os.Lstat(abs)
	if err != nil {
		return err
	}
	link := fi.Mode()&os.ModeSymlink != 0
	if !link && !denied && finderDelete([]string{abs}) == nil {
		return nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".Trash")
	err = renameUnique(abs, dir)
	if link && errors.Is(err, unix.EXDEV) {
		// The link is on another volume: remake it in the Trash.
		return relink(abs, dir)
	}
	return err
}

// trashName is the i-th name to try for base: "a.txt", "a 2.txt"...
func trashName(dir, base string, i int) string {
	if i > 1 {
		ext := filepath.Ext(base)
		base = fmt.Sprintf("%s %d%s", strings.TrimSuffix(base, ext), i, ext)
	}
	return filepath.Join(dir, base)
}

// renameUnique moves abs into dir without ever replacing what is there.
func renameUnique(abs, dir string) error {
	for i := 1; ; i++ {
		dst := trashName(dir, filepath.Base(abs), i)
		err := unix.RenamexNp(abs, dst, unix.RENAME_EXCL)
		if err == nil {
			return nil
		}
		if !errors.Is(err, unix.EEXIST) {
			return &os.LinkError{Op: "rename", Old: abs, New: dst, Err: err}
		}
	}
}

func relink(abs, dir string) error {
	target, err := os.Readlink(abs)
	if err != nil {
		return err
	}
	for i := 1; ; i++ {
		err := os.Symlink(target, trashName(dir, filepath.Base(abs), i))
		if err == nil {
			return os.Remove(abs)
		}
		if !errors.Is(err, os.ErrExist) {
			return err
		}
	}
}
