package archive

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

// Ext returns the usual file extension for a writable kind.
func (k Kind) Ext() string {
	switch k {
	case Zip:
		return ".zip"
	case Tar:
		return ".tar"
	case TarGz:
		return ".tar.gz"
	case TarBz2:
		return ".tar.bz2"
	case Gzip:
		return ".gz"
	}
	return ""
}

// Writable reports whether Kooper File can create and modify this kind
// itself. (bzip2 can only be read by the Go standard library.)
func (k Kind) Writable() bool { return k == Zip || k == Tar || k == TarGz }

// IsArchive reports whether k holds several members (not a lone .gz).
func (k Kind) IsArchive() bool { return k != None && k != Gzip }

// Source is something to add to an archive under Name: a file, a symlink
// (stored as a link) or an empty folder (its name ends in a slash).
type Source struct {
	Name string // member name, slash separated
	Path string // where it is on disk
}

// Collect turns paths (files or directories) into sources named relative
// to base. Directories are walked. An archive cannot hold sockets, pipes and
// devices; their paths are returned as skipped. cancel may be nil.
func Collect(base string, paths []string, cancel func() bool) (srcs []Source, skipped []string, err error) {
	for _, p := range paths {
		err := filepath.WalkDir(p, func(q string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if cancel != nil && cancel() {
				return fsys.ErrCanceled
			}
			rel, err := filepath.Rel(base, q)
			if err != nil {
				return err
			}
			name := filepath.ToSlash(rel)
			switch {
			case d.IsDir():
				// A folder with something in it exists through its members.
				des, err := os.ReadDir(q)
				if err != nil {
					return err
				}
				if len(des) > 0 {
					return nil
				}
				name += "/"
			case !d.Type().IsRegular() && d.Type() != os.ModeSymlink:
				skipped = append(skipped, q)
				return nil
			}
			srcs = append(srcs, Source{Name: name, Path: q})
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}
	return srcs, skipped, nil
}

// Create writes a new archive of kind k at dst holding srcs. m reports the
// bytes packed and can cancel; an existing dst is replaced only at the end.
func Create(dst string, k Kind, srcs []Source, m Monitor) (int, error) {
	if !k.Writable() {
		return 0, fmt.Errorf("cannot create %s archives", strings.TrimPrefix(k.Ext(), "."))
	}
	return rewrite("", dst, k, nil, srcs, m)
}

// Test reads every member to its end, which checks the checksums of zip and
// gzip. It returns the number of files read; m reports the bytes read and
// can cancel.
func Test(path string, m Monitor) (int, error) {
	m.Max = -1
	n := 0
	switch Detect(path) {
	case Zip:
		r, err := openZip(path)
		if err != nil {
			return 0, err
		}
		defer r.Close()
		for _, f := range r.File {
			if f.FileInfo().IsDir() {
				continue
			}
			rc, err := f.Open()
			if err == nil {
				err = m.copy(io.Discard, rc)
				rc.Close()
			}
			if errors.Is(err, fsys.ErrCanceled) {
				return n, err
			}
			if err != nil {
				return n, fmt.Errorf("%s: %w", f.Name, err)
			}
			n++
		}
		return n, nil
	case Tar, TarGz, TarBz2:
		r, done, err := openTar(path, m.Cancel)
		if err != nil {
			return 0, err
		}
		defer done()
		err = eachMember(r, func(h *tar.Header, r io.Reader) error {
			if h.Typeflag == tar.TypeDir {
				return nil
			}
			if err := m.copy(io.Discard, r); err != nil {
				if errors.Is(err, fsys.ErrCanceled) {
					return err
				}
				return fmt.Errorf("%s: %w", h.Name, err)
			}
			n++
			return nil
		})
		if err == nil { // the checksum comes after the end of the tar
			_, err = io.Copy(io.Discard, r)
		}
		return n, err
	case Gzip:
		f, err := fsys.OpenRegular(path)
		if err != nil {
			return 0, err
		}
		defer f.Close()
		zr, err := gzip.NewReader(cancelReader{f, m.Cancel})
		if err != nil {
			return 0, err
		}
		if err := m.copy(io.Discard, zr); err != nil {
			return 0, err
		}
		return 1, nil
	}
	return 0, fmt.Errorf("%s is not a supported archive", filepath.Base(path))
}

// ReadMember returns the content of one member (at most limit bytes).
// cancel may be nil.
func ReadMember(path, name string, limit int64, cancel func() bool) ([]byte, error) {
	var out []byte
	switch Detect(path) {
	case Zip:
		r, err := openZip(path)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		for _, f := range r.File {
			if f.Name != name {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(io.LimitReader(cancelReader{rc, cancel}, limit))
		}
	case Tar, TarGz, TarBz2:
		err := walkTar(path, cancel, func(h *tar.Header, r io.Reader) error {
			if h.Name != name {
				return nil
			}
			var err error
			if out, err = io.ReadAll(io.LimitReader(r, limit)); err != nil {
				return err
			}
			return errEnough
		})
		if errors.Is(err, errEnough) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
	case Gzip:
		f, err := fsys.OpenRegular(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		zr, err := gzip.NewReader(cancelReader{f, cancel})
		if err != nil {
			return nil, err
		}
		return io.ReadAll(io.LimitReader(zr, limit))
	}
	return nil, fmt.Errorf("%s not found in archive", name)
}

// Delete removes the named members from the archive. m can cancel, which
// leaves the archive as it was.
func Delete(path string, names map[string]bool, m Monitor) (int, error) {
	k := Detect(path)
	if !k.Writable() {
		return 0, fmt.Errorf("cannot modify %s archives", strings.TrimPrefix(k.Ext(), "."))
	}
	before, err := ListUntil(path, m.Cancel)
	if err != nil {
		return 0, err
	}
	if _, err := rewrite(path, path, k, func(n string) bool { return names[n] }, nil, m); err != nil {
		return 0, err
	}
	after, _ := List(path)
	return len(before) - len(after), nil
}

// Update adds srcs to the archive, replacing members of the same name when
// the file on disk is newer (or when the member is missing). With freshen
// set, only members already in the archive are replaced and nothing new is
// added. It returns the number of members written. m reports the bytes
// packed and can cancel, which leaves the archive as it was.
func Update(path string, srcs []Source, freshen bool, m Monitor) (int, error) {
	k := Detect(path)
	if !k.Writable() {
		return 0, fmt.Errorf("cannot modify %s archives", strings.TrimPrefix(k.Ext(), "."))
	}
	var items []Item
	src := ""
	if fsExists(path) {
		src = path
		var err error
		if items, err = ListUntil(path, m.Cancel); err != nil {
			return 0, err
		}
	}
	tree := NewTree(items)
	var add []Source
	for _, s := range srcs {
		c, _ := Clean(s.Name)
		old := tree.Get(c)
		if freshen && old == nil {
			continue
		}
		fi, err := os.Lstat(s.Path)
		if err != nil {
			return 0, err
		}
		// A folder has nothing to update. Archive times are often rounded
		// to 2 seconds.
		if old != nil && (fi.IsDir() && old.IsDir || !fi.ModTime().After(old.ModTime.Add(2*time.Second))) {
			continue
		}
		add = append(add, s)
	}
	if len(add) == 0 {
		return 0, nil
	}
	if err := tree.fits(add); err != nil {
		return 0, err
	}
	if _, err := rewrite(src, path, k, replacing(add), add, m); err != nil {
		return 0, err
	}
	return len(add), nil
}

func fsExists(p string) bool { _, err := os.Stat(p); return err == nil }

// rewrite writes a kind-k archive at dst: the members of src (if any) not
// dropped, then srcs. It writes to a temporary file and renames it into
// place, so dst may equal src.
func rewrite(src, dst string, k Kind, drop func(string) bool, srcs []Source, m Monitor) (int, error) {
	m.Max = -1
	if drop == nil {
		drop = func(string) bool { return false }
	}
	tmp := dst + ".kf-tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return 0, err
	}
	n := 0
	fail := func(err error) (int, error) {
		out.Close()
		os.Remove(tmp)
		return 0, err
	}
	switch k {
	case Zip:
		zw := zip.NewWriter(out)
		if src != "" {
			r, err := openZip(src)
			if err != nil {
				return fail(err)
			}
			for _, f := range r.File {
				if drop(f.Name) {
					continue
				}
				if m.Cancel != nil && m.Cancel() {
					r.Close()
					return fail(fsys.ErrCanceled)
				}
				if err := zw.Copy(f); err != nil {
					r.Close()
					return fail(err)
				}
				n++
			}
			r.Close()
		}
		for _, s := range srcs {
			if err := addZip(zw, s, &m); err != nil {
				return fail(err)
			}
			n++
		}
		if err := zw.Close(); err != nil {
			return fail(err)
		}
	case Tar, TarGz:
		var w io.Writer = out
		var zw *gzip.Writer
		if k == TarGz {
			zw = gzip.NewWriter(out)
			w = zw
		}
		tw := tar.NewWriter(w)
		if src != "" {
			err := walkTar(src, m.Cancel, func(h *tar.Header, r io.Reader) error {
				if drop(h.Name) {
					return nil
				}
				if err := tw.WriteHeader(h); err != nil {
					return err
				}
				n++
				return m.copy(tw, r)
			})
			if err != nil {
				return fail(err)
			}
		}
		for _, s := range srcs {
			if err := addTar(tw, s, &m); err != nil {
				return fail(err)
			}
			n++
		}
		if err := tw.Close(); err != nil {
			return fail(err)
		}
		if zw != nil {
			if err := zw.Close(); err != nil {
				return fail(err)
			}
		}
	default:
		return fail(errors.New("unsupported archive type"))
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return 0, err
	}
	if fsExists(dst) {
		if err := os.Remove(dst); err != nil {
			os.Remove(tmp)
			return 0, err
		}
	}
	return n, os.Rename(tmp, dst)
}

// content opens what a source stores: the data of a file, the target of a
// link, or nothing for a folder.
func (s Source) content() (fi os.FileInfo, link string, r io.ReadCloser, err error) {
	if fi, err = os.Lstat(s.Path); err != nil {
		return
	}
	switch {
	case fi.IsDir():
		r = io.NopCloser(strings.NewReader(""))
	case fi.Mode()&os.ModeSymlink != 0:
		link, err = os.Readlink(s.Path)
		link = filepath.ToSlash(link)
		r = io.NopCloser(strings.NewReader(link))
	case fi.Mode().IsRegular():
		r, err = fsys.OpenRegular(s.Path)
	default:
		err = fmt.Errorf("%s is not a file", s.Path)
	}
	return
}

func addZip(zw *zip.Writer, s Source, m *Monitor) error {
	fi, _, r, err := s.content()
	if err != nil {
		return err
	}
	defer r.Close()
	h, err := zip.FileInfoHeader(fi)
	if err != nil {
		return err
	}
	h.Name = s.Name
	if fi.Mode().IsRegular() {
		h.Method = zip.Deflate
	}
	w, err := zw.CreateHeader(h)
	if err != nil || fi.IsDir() {
		return err
	}
	return m.copy(w, r)
}

func addTar(tw *tar.Writer, s Source, m *Monitor) error {
	fi, link, r, err := s.content()
	if err != nil {
		return err
	}
	defer r.Close()
	h, err := tar.FileInfoHeader(fi, link)
	if err != nil {
		return err
	}
	h.Name = s.Name
	if err := tw.WriteHeader(h); err != nil || !fi.Mode().IsRegular() {
		return err
	}
	return m.copy(tw, r)
}
