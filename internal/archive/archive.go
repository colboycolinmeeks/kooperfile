// Package archive gives Kooper File built-in compression support.
//
// Stereo Shell drove external programs (PKZIP, LHA, ARJ, ...) defined in its
// setup. Kooper File reads and writes zip and tar (plain, gzip or bzip2
// compressed) itself, so no setup is needed for them.
// DOS-COMPAT: ARC, LZH/LHA, ARJ, ZOO and PAK are not built in; the
// "archivers" entries of the settings file drive external tools for them.
package archive

import (
	"archive/tar"
	"archive/zip"
	"compress/bzip2"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Kind is an archive format.
type Kind int

// The supported formats.
const (
	None Kind = iota
	Zip
	Tar
	TarGz
	TarBz2
	Gzip // a single gzipped file
)

// Detect works out the format from the file name.
func Detect(name string) Kind {
	n := strings.ToLower(name)
	switch {
	case strings.HasSuffix(n, ".zip"), strings.HasSuffix(n, ".jar"):
		return Zip
	case strings.HasSuffix(n, ".tar"):
		return Tar
	case strings.HasSuffix(n, ".tar.gz"), strings.HasSuffix(n, ".tgz"):
		return TarGz
	case strings.HasSuffix(n, ".tar.bz2"), strings.HasSuffix(n, ".tbz2"), strings.HasSuffix(n, ".tbz"):
		return TarBz2
	case strings.HasSuffix(n, ".gz"):
		return Gzip
	}
	return None
}

// Item is one member of an archive.
type Item struct {
	Name    string
	Size    int64
	ModTime time.Time
	IsDir   bool
}

// List returns the members of the archive at path.
func List(path string) ([]Item, error) {
	switch Detect(path) {
	case Zip:
		r, err := zip.OpenReader(path)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		var items []Item
		for _, f := range r.File {
			items = append(items, Item{
				Name:    f.Name,
				Size:    int64(f.UncompressedSize64),
				ModTime: f.Modified,
				IsDir:   f.FileInfo().IsDir(),
			})
		}
		return items, nil
	case Tar, TarGz, TarBz2:
		var items []Item
		err := walkTar(path, func(h *tar.Header, _ io.Reader) error {
			items = append(items, Item{Name: h.Name, Size: h.Size, ModTime: h.ModTime, IsDir: h.Typeflag == tar.TypeDir})
			return nil
		})
		return items, err
	case Gzip:
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		zr, err := gzip.NewReader(f)
		if err != nil {
			return nil, err
		}
		n, _ := io.Copy(io.Discard, zr)
		return []Item{{Name: gunzipName(path, zr.Name), Size: n, ModTime: zr.ModTime}}, nil
	}
	return nil, fmt.Errorf("%s is not a supported archive", filepath.Base(path))
}

func gunzipName(path, header string) string {
	if header != "" {
		return filepath.Base(header)
	}
	b := filepath.Base(path)
	return b[:len(b)-len(filepath.Ext(b))]
}

func walkTar(path string, fn func(*tar.Header, io.Reader) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var r io.Reader = f
	switch Detect(path) {
	case TarGz:
		zr, err := gzip.NewReader(f)
		if err != nil {
			return err
		}
		defer zr.Close()
		r = zr
	case TarBz2:
		r = bzip2.NewReader(f)
	}
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := fn(h, tr); err != nil {
			return err
		}
	}
}

// safeJoin joins an archive member name onto dest, refusing names that
// would land outside dest ("zip slip").
func safeJoin(dest, name string) (string, error) {
	if filepath.IsAbs(name) || filepath.VolumeName(name) != "" ||
		strings.HasPrefix(name, "/") || strings.HasPrefix(name, `\`) {
		return "", fmt.Errorf("unsafe path in archive: %s", name)
	}
	p := filepath.Join(dest, filepath.FromSlash(name))
	rel, err := filepath.Rel(dest, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(name) {
		return "", fmt.Errorf("unsafe path in archive: %s", name)
	}
	return p, nil
}

// noLinks refuses p if any path component between dest and p (p included)
// is an existing symlink, so extraction never writes through a link.
func noLinks(dest, p string) error {
	rel, err := filepath.Rel(dest, p)
	if err != nil {
		return err
	}
	cur := dest
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if err != nil {
			return nil // nothing there yet, so nothing deeper either
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to extract through symlink %s", cur)
		}
	}
	return nil
}

func writeFile(dest, p string, r io.Reader, mode os.FileMode, mt time.Time) error {
	if err := noLinks(dest, p); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if mode.Perm() == 0 {
		mode = 0o644
	}
	out, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode.Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, r); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if !mt.IsZero() {
		_ = os.Chtimes(p, mt, mt)
	}
	return nil
}

// Extract unpacks the archive at path into dest and returns the number of
// files written.
func Extract(path, dest string) (int, error) { return ExtractSome(path, dest, nil) }

// ExtractSome is Extract limited to the members for which want returns
// true (all members when want is nil).
func ExtractSome(path, dest string, want func(name string) bool) (int, error) {
	if want == nil {
		want = func(string) bool { return true }
	}
	n := 0
	switch Detect(path) {
	case Zip:
		r, err := zip.OpenReader(path)
		if err != nil {
			return 0, err
		}
		defer r.Close()
		for _, f := range r.File {
			if !want(f.Name) {
				continue
			}
			p, err := safeJoin(dest, f.Name)
			if err != nil {
				return n, err
			}
			if f.FileInfo().IsDir() {
				if err := noLinks(dest, p); err != nil {
					return n, err
				}
				if err := os.MkdirAll(p, 0o755); err != nil {
					return n, err
				}
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return n, err
			}
			err = writeFile(dest, p, rc, f.Mode(), f.Modified)
			rc.Close()
			if err != nil {
				return n, err
			}
			n++
		}
		return n, nil
	case Tar, TarGz, TarBz2:
		err := walkTar(path, func(h *tar.Header, r io.Reader) error {
			if !want(h.Name) {
				return nil
			}
			p, err := safeJoin(dest, h.Name)
			if err != nil {
				return err
			}
			switch h.Typeflag {
			case tar.TypeDir:
				if err := noLinks(dest, p); err != nil {
					return err
				}
				return os.MkdirAll(p, 0o755)
			case tar.TypeReg:
				n++
				return writeFile(dest, p, r, os.FileMode(h.Mode), h.ModTime)
			}
			// Symlinks, hard links and devices are skipped: a link could
			// point outside dest and let a later entry write through it.
			return nil
		})
		return n, err
	case Gzip:
		f, err := os.Open(path)
		if err != nil {
			return 0, err
		}
		defer f.Close()
		zr, err := gzip.NewReader(f)
		if err != nil {
			return 0, err
		}
		defer zr.Close()
		p := filepath.Join(dest, gunzipName(path, zr.Name))
		return 1, writeFile(dest, p, zr, 0o644, zr.ModTime)
	}
	return 0, fmt.Errorf("%s is not a supported archive", filepath.Base(path))
}

// CreateZip writes a zip archive at dst holding the given paths (files or
// directories), stored relative to base.
func CreateZip(dst, base string, paths []string) (int, error) {
	out, err := os.Create(dst)
	if err != nil {
		return 0, err
	}
	zw := zip.NewWriter(out)
	n := 0
	add := func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == dst {
			return nil
		}
		rel, err := filepath.Rel(base, p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		h, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		h.Name = filepath.ToSlash(rel)
		if d.IsDir() {
			h.Name += "/"
			_, err = zw.CreateHeader(h)
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		h.Method = zip.Deflate
		w, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		if _, err := io.Copy(w, in); err != nil {
			return err
		}
		n++
		return nil
	}
	for _, p := range paths {
		if err := filepath.WalkDir(p, add); err != nil {
			zw.Close()
			out.Close()
			os.Remove(dst)
			return 0, err
		}
	}
	if err := zw.Close(); err != nil {
		out.Close()
		return n, err
	}
	return n, out.Close()
}

// LocalPath maps an archive member name onto a file under dir, for reading
// local files that correspond to members (freshen). Names that would leave
// dir, or that pass through a symlink, are refused.
func LocalPath(dir, name string) (string, error) {
	p, err := safeJoin(dir, name)
	if err != nil {
		return "", err
	}
	if err := noLinks(dir, filepath.Dir(p)); err != nil {
		return "", err
	}
	return p, nil
}
