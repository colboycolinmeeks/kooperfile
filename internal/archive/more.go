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

// Source is a file to add to an archive under Name.
type Source struct {
	Name string // member name, slash separated
	Path string // file on disk
}

// Collect turns paths (files or directories) into sources named relative
// to base. Directories are walked; only regular files are included.
func Collect(base string, paths []string) ([]Source, error) {
	var out []Source
	for _, p := range paths {
		err := filepath.WalkDir(p, func(q string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.Type().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(base, q)
			if err != nil {
				return err
			}
			out = append(out, Source{Name: filepath.ToSlash(rel), Path: q})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Create writes a new archive of kind k at dst holding srcs.
func Create(dst string, k Kind, srcs []Source) (int, error) {
	if !k.Writable() {
		return 0, fmt.Errorf("cannot create %s archives", strings.TrimPrefix(k.Ext(), "."))
	}
	return rewrite("", dst, k, nil, srcs)
}

// Test reads every member, checking the data (zip CRCs are verified as a
// side effect of reading). It returns the number of members read.
func Test(path string) (int, error) {
	n := 0
	switch k := Detect(path); k {
	case Zip:
		r, err := zip.OpenReader(path)
		if err != nil {
			return 0, err
		}
		defer r.Close()
		for _, f := range r.File {
			rc, err := f.Open()
			if err != nil {
				return n, fmt.Errorf("%s: %w", f.Name, err)
			}
			_, err = io.Copy(io.Discard, rc)
			rc.Close()
			if err != nil {
				return n, fmt.Errorf("%s: %w", f.Name, err)
			}
			n++
		}
		return n, nil
	case Tar, TarGz, TarBz2:
		err := walkTar(path, func(h *tar.Header, r io.Reader) error {
			if _, err := io.Copy(io.Discard, r); err != nil {
				return fmt.Errorf("%s: %w", h.Name, err)
			}
			n++
			return nil
		})
		return n, err
	case Gzip:
		_, err := List(path)
		if err != nil {
			return 0, err
		}
		return 1, nil
	}
	return 0, fmt.Errorf("%s is not a supported archive", filepath.Base(path))
}

// ReadMember returns the content of one member (at most limit bytes).
func ReadMember(path, name string, limit int64) ([]byte, error) {
	var out []byte
	found := false
	switch Detect(path) {
	case Zip:
		r, err := zip.OpenReader(path)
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
			return io.ReadAll(io.LimitReader(rc, limit))
		}
	case Tar, TarGz, TarBz2:
		err := walkTar(path, func(h *tar.Header, r io.Reader) error {
			if h.Name != name || found {
				return nil
			}
			found = true
			var err error
			out, err = io.ReadAll(io.LimitReader(r, limit))
			return err
		})
		if err != nil || found {
			return out, err
		}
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
		return io.ReadAll(io.LimitReader(zr, limit))
	}
	return nil, fmt.Errorf("%s not found in archive", name)
}

// Delete removes the named members from the archive.
func Delete(path string, names map[string]bool) (int, error) {
	k := Detect(path)
	if !k.Writable() {
		return 0, fmt.Errorf("cannot modify %s archives", strings.TrimPrefix(k.Ext(), "."))
	}
	before, err := List(path)
	if err != nil {
		return 0, err
	}
	if _, err := rewrite(path, path, k, func(n string) bool { return names[n] }, nil); err != nil {
		return 0, err
	}
	after, _ := List(path)
	return len(before) - len(after), nil
}

// Update adds srcs to the archive, replacing members of the same name when
// the file on disk is newer (or when the member is missing). With freshen
// set, only members already in the archive are replaced and nothing new is
// added. It returns the number of members written.
func Update(path string, srcs []Source, freshen bool) (int, error) {
	k := Detect(path)
	if !k.Writable() {
		return 0, fmt.Errorf("cannot modify %s archives", strings.TrimPrefix(k.Ext(), "."))
	}
	existing := map[string]time.Time{}
	if fsExists(path) {
		items, err := List(path)
		if err != nil {
			return 0, err
		}
		for _, it := range items {
			existing[it.Name] = it.ModTime
		}
	}
	var add []Source
	for _, s := range srcs {
		old, ok := existing[s.Name]
		if freshen && !ok {
			continue
		}
		fi, err := os.Stat(s.Path)
		if err != nil {
			continue
		}
		// Archive times are often rounded to 2 seconds.
		if ok && !fi.ModTime().After(old.Add(2*time.Second)) {
			continue
		}
		add = append(add, s)
	}
	if len(add) == 0 {
		return 0, nil
	}
	replace := map[string]bool{}
	for _, s := range add {
		replace[s.Name] = true
	}
	src := path
	if !fsExists(path) {
		src = ""
	}
	if _, err := rewrite(src, path, k, func(n string) bool { return replace[n] }, add); err != nil {
		return 0, err
	}
	return len(add), nil
}

func fsExists(p string) bool { _, err := os.Stat(p); return err == nil }

// rewrite writes a kind-k archive at dst: the members of src (if any) not
// dropped, then srcs. It writes to a temporary file and renames it into
// place, so dst may equal src.
func rewrite(src, dst string, k Kind, drop func(string) bool, srcs []Source) (int, error) {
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
			r, err := zip.OpenReader(src)
			if err != nil {
				return fail(err)
			}
			for _, f := range r.File {
				if drop(f.Name) {
					continue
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
			if err := addZip(zw, s); err != nil {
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
			err := walkTar(src, func(h *tar.Header, r io.Reader) error {
				if drop(h.Name) {
					return nil
				}
				if err := tw.WriteHeader(h); err != nil {
					return err
				}
				_, err := io.Copy(tw, r)
				n++
				return err
			})
			if err != nil {
				return fail(err)
			}
		}
		for _, s := range srcs {
			if err := addTar(tw, s); err != nil {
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

func addZip(zw *zip.Writer, s Source) error {
	fi, err := os.Stat(s.Path)
	if err != nil {
		return err
	}
	h, err := zip.FileInfoHeader(fi)
	if err != nil {
		return err
	}
	h.Name = s.Name
	h.Method = zip.Deflate
	w, err := zw.CreateHeader(h)
	if err != nil {
		return err
	}
	f, err := os.Open(s.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}

func addTar(tw *tar.Writer, s Source) error {
	fi, err := os.Stat(s.Path)
	if err != nil {
		return err
	}
	h, err := tar.FileInfoHeader(fi, "")
	if err != nil {
		return err
	}
	h.Name = s.Name
	if err := tw.WriteHeader(h); err != nil {
		return err
	}
	f, err := os.Open(s.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(tw, f)
	return err
}
