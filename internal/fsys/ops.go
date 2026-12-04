package fsys

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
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

// Copy copies src (file, symlink or directory tree) to dst. dst must be the
// full destination path, not the directory to copy into. An existing
// destination file is replaced; an existing directory is merged into.
func Copy(src, dst string) error {
	if Inside(dst, src) {
		return fmt.Errorf("cannot copy %s into itself", filepath.Base(src))
	}
	fi, err := os.Lstat(src)
	if err != nil {
		return err
	}
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		t, err := os.Readlink(src)
		if err != nil {
			return err
		}
		_ = os.Remove(dst)
		return os.Symlink(t, dst)
	case fi.IsDir():
		if err := os.MkdirAll(dst, fi.Mode().Perm()|0o700); err != nil {
			return err
		}
		des, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, de := range des {
			if err := Copy(filepath.Join(src, de.Name()), filepath.Join(dst, de.Name())); err != nil {
				return err
			}
		}
		_ = os.Chmod(dst, fi.Mode().Perm())
		_ = os.Chtimes(dst, fi.ModTime(), fi.ModTime())
		return nil
	default:
		return copyFile(src, dst, fi)
	}
}

func copyFile(src, dst string, fi os.FileInfo) error {
	return copyFileP(src, dst, fi, nil, nil)
}

// CopyFile copies one file (or symlink) to the full path dst, replacing
// what is there. progress is told the bytes written so far; when cancel
// returns true the copy stops, leaves dst alone and returns ErrCanceled.
func CopyFile(src, dst string, progress func(n int64), cancel func() bool) error {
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
	return copyFileP(src, dst, fi, progress, cancel)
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

func copyFileP(src, dst string, fi os.FileInfo, progress func(int64), cancel func() bool) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".kf-partial"
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, fi.Mode().Perm()|0o200)
	if err != nil {
		return err
	}
	var w io.Writer = out
	if progress != nil || cancel != nil {
		w = &progressWriter{w: out, progress: progress, cancel: cancel}
	}
	if _, err := io.CopyBuffer(w, in, make([]byte, 256<<10)); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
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

// Move moves src to dst (a full path). It renames when it can and falls
// back to copy-then-delete across file systems.
func Move(src, dst string) error {
	if Inside(dst, src) {
		return fmt.Errorf("cannot move %s into itself", filepath.Base(src))
	}
	if Exists(dst) {
		if fi, err := os.Lstat(dst); err == nil && !fi.IsDir() {
			if err := os.Remove(dst); err != nil {
				return err
			}
		}
	}
	err := os.Rename(src, dst)
	if err == nil {
		return nil
	}
	var le *os.LinkError
	if !errors.As(err, &le) {
		return err
	}
	if err := Copy(src, dst); err != nil {
		return err
	}
	return os.RemoveAll(src)
}

// Remove erases a file, or a directory with everything in it.
func Remove(path string) error {
	return os.RemoveAll(path)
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
	if Exists(dst) && !strings.EqualFold(dst, path) {
		return "", fmt.Errorf("%s already exists", newName)
	}
	return dst, os.Rename(path, dst)
}

// TreeSize totals the bytes under path.
func TreeSize(path string) (files int, bytes int64) {
	_ = filepath.WalkDir(path, func(_ string, d os.DirEntry, err error) error {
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
