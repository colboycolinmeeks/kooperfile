package fsys

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

// Exists reports whether something is at path (a broken symlink counts).
func Exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// Inside reports whether path is dir itself or somewhere beneath it.
func Inside(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// InsideDir is Inside for what is really on disk: symlinks are followed,
// and names that differ only in case match where the file system says so.
// path need not exist yet.
func InsideDir(path, dir string) bool {
	if Inside(path, dir) {
		return true
	}
	di, err := os.Stat(dir)
	if err != nil {
		return false
	}
	for p := realPath(path); ; {
		if fi, err := os.Stat(p); err == nil && os.SameFile(fi, di) {
			return true
		}
		parent := filepath.Dir(p)
		if parent == p {
			return false
		}
		p = parent
	}
}

// realPath resolves the symlinks in the part of path that exists.
func realPath(path string) string {
	rest := ""
	for p := path; ; {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(p)
		if parent == p {
			return path
		}
		rest = filepath.Join(filepath.Base(p), rest)
		p = parent
	}
}

// IntoItself reports whether copying src to dst would put a folder inside
// itself. A symlink is copied as a link, so it may go into its own target.
func IntoItself(src, dst string) bool {
	if Inside(dst, src) {
		return true
	}
	fi, err := os.Lstat(src)
	return err == nil && fi.IsDir() && InsideDir(dst, src)
}

// SameItem reports whether a and b are two spellings of one name, as
// "a.txt" and "A.txt" are on a file system that ignores case.
func SameItem(a, b string) bool {
	if a == b {
		return true
	}
	if !strings.EqualFold(a, b) {
		return false
	}
	fa, erra := os.Lstat(a)
	fb, errb := os.Lstat(b)
	return erra == nil && errb == nil && os.SameFile(fa, fb)
}

// CheckRegular returns an error unless path is a regular file (or a link to
// one). Opening a pipe or a device can block for ever, so everything that
// reads whole files checks first.
func CheckRegular(path string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		return fmt.Errorf("%s is a folder", filepath.Base(path))
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is a pipe, socket or device, not a file", filepath.Base(path))
	}
	return nil
}

// OpenRegular opens a file for reading after CheckRegular.
func OpenRegular(path string) (*os.File, error) {
	if err := CheckRegular(path); err != nil {
		return nil, err
	}
	return os.Open(path)
}

// Copy copies src (file, symlink or directory tree) to dst. dst must be the
// full destination path, not the directory to copy into. An existing
// destination file is replaced; an existing directory is merged into.
// What cannot be copied is left out and reported at the end. progress (may
// be nil) is told the bytes copied so far; cancel (may be nil) stops the
// copy with ErrCanceled.
func Copy(src, dst string, progress func(done int64), cancel func() bool) error {
	c := &treeCopy{progress: progress, cancel: cancel}
	if err := c.item(src, dst); err != nil {
		return err
	}
	return errors.Join(c.errs...)
}

type treeCopy struct {
	done     int64
	progress func(int64)
	cancel   func() bool
	errs     []error
}

// item copies one item. Only a cancel is returned as an error; the rest
// are gathered.
func (c *treeCopy) item(src, dst string) error {
	if c.cancel != nil && c.cancel() {
		return ErrCanceled
	}
	fail := func(err error) error {
		if errors.Is(err, ErrCanceled) {
			return err
		}
		if err != nil {
			c.errs = append(c.errs, err)
		}
		return nil
	}
	if IntoItself(src, dst) {
		return fail(fmt.Errorf("cannot copy %s into itself", filepath.Base(src)))
	}
	fi, err := os.Lstat(src)
	if err != nil {
		return fail(err)
	}
	if !fi.IsDir() {
		base := c.done
		err := CopyFile(src, dst, func(n int64) {
			c.done = base + n
			if c.progress != nil {
				c.progress(c.done)
			}
		}, c.cancel)
		return fail(err)
	}
	created := !Exists(dst)
	if err := os.MkdirAll(dst, fi.Mode().Perm()|0o700); err != nil {
		return fail(err)
	}
	if created {
		CopyXattrs(src, dst)
	}
	des, err := os.ReadDir(src)
	if err != nil {
		return fail(err)
	}
	for _, de := range des {
		if err := c.item(filepath.Join(src, de.Name()), filepath.Join(dst, de.Name())); err != nil {
			return err
		}
	}
	_ = os.Chmod(dst, fi.Mode().Perm())
	_ = os.Chtimes(dst, fi.ModTime(), fi.ModTime())
	return nil
}

// CopyFile copies one file (or symlink) to the full path dst, replacing
// what is there. progress is told the bytes written so far; when cancel
// returns true the copy stops, leaves dst alone and returns ErrCanceled.
func CopyFile(src, dst string, progress func(n int64), cancel func() bool) error {
	return copyOne(src, dst, false, progress, cancel)
}

// CopyFileSync is CopyFile, but the data is on the disk when it returns, so
// that src can be deleted safely.
func CopyFileSync(src, dst string, progress func(n int64), cancel func() bool) error {
	return copyOne(src, dst, true, progress, cancel)
}

func copyOne(src, dst string, sync bool, progress func(n int64), cancel func() bool) error {
	fi, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		t, err := os.Readlink(src)
		if err != nil {
			return err
		}
		_ = os.Remove(dst)
		return os.Symlink(t, dst)
	}
	if fi.IsDir() {
		return fmt.Errorf("%s is a folder", filepath.Base(src))
	}
	return copyFileP(src, dst, fi, sync, progress, cancel)
}

// progressWriter counts bytes and checks for cancellation as it goes.
type progressWriter struct {
	w        io.Writer
	n        int64
	progress func(int64)
	cancel   func() bool
}

func (p *progressWriter) Write(b []byte) (int, error) {
	if p.cancel != nil && p.cancel() {
		return 0, ErrCanceled
	}
	n, err := p.w.Write(b)
	p.n += int64(n)
	if p.progress != nil {
		p.progress(p.n)
	}
	return n, err
}

func copyFileP(src, dst string, fi os.FileInfo, sync bool, progress func(int64), cancel func() bool) error {
	if cancel != nil && cancel() {
		return ErrCanceled
	}
	in, err := OpenRegular(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".kf-partial"
	_ = os.Remove(tmp) // left by a crash
	if !sync && cloneFile(src, tmp) {
		if progress != nil {
			progress(fi.Size())
		}
		return finishCopy(src, tmp, dst, fi)
	}
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, fi.Mode().Perm()|0o200)
	if err != nil {
		return err
	}
	if runtime.GOOS == "linux" {
		err = copyChunks(out, in, progress, cancel)
	} else {
		w := &progressWriter{w: out, progress: progress, cancel: cancel}
		_, err = io.CopyBuffer(w, in, make([]byte, 256<<10))
	}
	if err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if sync {
		// Some network file systems cannot sync; that is no reason to fail.
		if err := out.Sync(); err != nil && !errors.Is(err, errors.ErrUnsupported) && !errors.Is(err, syscall.EINVAL) {
			out.Close()
			os.Remove(tmp)
			return err
		}
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return finishCopy(src, tmp, dst, fi)
}

// copyChunks copies in to out a large piece at a time without going through
// a buffer of ours. On Linux Go then has the kernel do it (copy_file_range),
// which file systems such as btrfs and XFS turn into sharing the blocks.
func copyChunks(out, in *os.File, progress func(int64), cancel func() bool) error {
	const chunk = 16 << 20
	for done := int64(0); ; {
		if cancel != nil && cancel() {
			return ErrCanceled
		}
		n, err := io.CopyN(out, in, chunk)
		done += n
		if progress != nil && n > 0 {
			progress(done)
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// finishCopy gives the complete copy tmp the attributes of src and then the
// name dst.
func finishCopy(src, tmp, dst string, fi os.FileInfo) error {
	CopyXattrs(src, tmp)
	_ = os.Chmod(tmp, fi.Mode().Perm())
	_ = os.Chtimes(tmp, fi.ModTime(), fi.ModTime())
	// Windows will not rename over an existing file.
	if Exists(dst) {
		if err := os.Remove(dst); err != nil {
			os.Remove(tmp)
			return err
		}
	}
	return os.Rename(tmp, dst)
}

// Remove erases a file, or a directory with everything in it. cancel (may
// be nil) stops it part-way with ErrCanceled.
func Remove(path string, cancel func() bool) error {
	if cancel == nil {
		return os.RemoveAll(path)
	}
	if cancel() {
		return ErrCanceled
	}
	fi, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if fi.IsDir() {
		des, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		var errs []error
		for _, de := range des {
			err := Remove(filepath.Join(path, de.Name()), cancel)
			if errors.Is(err, ErrCanceled) {
				return err
			}
			if err != nil {
				errs = append(errs, err)
			}
		}
		if len(errs) > 0 {
			return errors.Join(errs...)
		}
	}
	return os.Remove(path)
}

// Rename renames within a directory. newName must not contain a separator.
func Rename(path, newName string) (string, error) {
	if newName == "" || strings.ContainsAny(newName, `/\`) {
		return "", fmt.Errorf("invalid name %q", newName)
	}
	dst := filepath.Join(filepath.Dir(path), newName)
	if dst == path {
		return dst, nil
	}
	// Allow a case-only rename on case-insensitive file systems.
	if Exists(dst) && !SameItem(dst, path) {
		return "", fmt.Errorf("%s already exists", newName)
	}
	return dst, os.Rename(path, dst)
}

// TreeSize totals the bytes under path. When cancel (may be nil) returns
// true it stops with what it has.
func TreeSize(path string, cancel func() bool) (files int, bytes int64) {
	_ = filepath.WalkDir(path, func(_ string, d os.DirEntry, err error) error {
		if cancel != nil && cancel() {
			return filepath.SkipAll
		}
		if err != nil || d.IsDir() {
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
