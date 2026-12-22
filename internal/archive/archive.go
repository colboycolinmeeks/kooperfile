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
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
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
	Mode    os.FileMode
}

// List returns the members of the archive at path.
func List(path string) ([]Item, error) { return ListUntil(path, nil) }

// ListUntil is List for large archives: a compressed tar has to be read to
// its end, and that stops with fsys.ErrCanceled once cancel returns true.
// After any other error the members found so far are returned with it.
func ListUntil(path string, cancel func() bool) ([]Item, error) {
	items, _, err := ListSome(path, 0, cancel)
	return items, err
}

// zipTime is when a zip member was changed. Older programs only store the
// local time without a zone, which archive/zip takes for UTC.
func zipTime(f *zip.File) time.Time {
	t := f.Modified
	if t.IsZero() {
		return t
	}
	// Only ModifiedDate tells that there was a date without a zone.
	if t.Location() == time.UTC && f.ModifiedDate != 0 {
		return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.Local)
	}
	return t.Local()
}

// openZip opens a zip archive, refusing pipes and devices.
func openZip(path string) (*zip.ReadCloser, error) {
	if err := fsys.CheckRegular(path); err != nil {
		return nil, err
	}
	return zip.OpenReader(path)
}

// errEnough ends the reading of a tar early.
var errEnough = errors.New("enough")

// ListSome is ListUntil that stops once it has limit members (0 = all) when
// finding more takes reading on, as it does in a tar. more reports that it
// stopped early.
func ListSome(path string, limit int, cancel func() bool) (items []Item, more bool, err error) {
	switch Detect(path) {
	case Zip:
		r, err := openZip(path)
		if err != nil {
			return nil, false, err
		}
		defer r.Close()
		for _, f := range r.File {
			items = append(items, Item{
				Name:    f.Name,
				Size:    int64(f.UncompressedSize64),
				ModTime: zipTime(f),
				IsDir:   f.FileInfo().IsDir(),
				Mode:    f.Mode(),
			})
		}
		return items, false, nil
	case Tar, TarGz, TarBz2:
		err := walkTar(path, cancel, func(h *tar.Header, _ io.Reader) error {
			if limit > 0 && len(items) >= limit {
				return errEnough
			}
			items = append(items, Item{Name: h.Name, Size: h.Size, ModTime: h.ModTime, IsDir: h.Typeflag == tar.TypeDir, Mode: h.FileInfo().Mode()})
			return nil
		})
		if errors.Is(err, errEnough) {
			return items, true, nil
		}
		return items, false, err
	case Gzip:
		f, err := fsys.OpenRegular(path)
		if err != nil {
			return nil, false, err
		}
		defer f.Close()
		zr, err := gzip.NewReader(cancelReader{f, cancel})
		if err != nil {
			return nil, false, err
		}
		n, err := io.Copy(io.Discard, zr)
		if errors.Is(err, fsys.ErrCanceled) {
			return nil, false, err
		}
		return []Item{{Name: gunzipName(path, zr.Name), Size: n, ModTime: zr.ModTime}}, false, nil
	}
	return nil, false, fmt.Errorf("%s is not a supported archive", filepath.Base(path))
}

func gunzipName(path, header string) string {
	if header != "" {
		return filepath.Base(header)
	}
	b := filepath.Base(path)
	return b[:len(b)-len(filepath.Ext(b))]
}

// cancelReader fails with fsys.ErrCanceled once cancel returns true.
type cancelReader struct {
	r      io.Reader
	cancel func() bool
}

func (c cancelReader) Read(b []byte) (int, error) {
	if c.cancel != nil && c.cancel() {
		return 0, fsys.ErrCanceled
	}
	return c.r.Read(b)
}

// Total adds up the unpacked size of the items that want accepts (all of
// them when it is nil). Sizes come from the archive and may be absurd, so
// the sum stops at the largest int64 instead of wrapping round.
func Total(items []Item, want func(name string) bool) int64 {
	var sum int64
	for _, it := range items {
		if it.IsDir || want != nil && !want(it.Name) {
			continue
		}
		if it.Size < 0 || it.Size > math.MaxInt64-sum {
			return math.MaxInt64
		}
		sum += it.Size
	}
	return sum
}

func walkTar(path string, cancel func() bool, fn func(*tar.Header, io.Reader) error) error {
	r, done, err := openTar(path, cancel)
	if err != nil {
		return err
	}
	defer done()
	return eachMember(r, fn)
}

// openTar opens the tar stream in a (compressed) tar.
func openTar(path string, cancel func() bool) (io.Reader, func(), error) {
	f, err := fsys.OpenRegular(path)
	if err != nil {
		return nil, nil, err
	}
	in := cancelReader{f, cancel}
	var r io.Reader = in
	switch Detect(path) {
	case TarGz:
		if r, err = gzip.NewReader(in); err != nil {
			f.Close()
			return nil, nil, err
		}
	case TarBz2:
		r = bzip2.NewReader(in)
	}
	return r, func() { f.Close() }, nil
}

func eachMember(r io.Reader, fn func(*tar.Header, io.Reader) error) error {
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

// ErrTooBig is returned when an archive unpacks to more than Monitor.Max.
var ErrTooBig = errors.New("the archive holds more data than it says; stopped unpacking")

// Monitor watches over the reading or writing of an archive.
type Monitor struct {
	Max      int64            // most bytes to unpack in all; negative = no limit
	Progress func(done int64) // told the bytes written so far; may be nil
	Cancel   func() bool      // true stops with fsys.ErrCanceled; may be nil

	done int64
}

// copy is io.Copy under the monitor's limits.
func (m *Monitor) copy(w io.Writer, r io.Reader) error {
	r = cancelReader{r, m.Cancel}
	buf := make([]byte, 128<<10)
	for {
		n, err := r.Read(buf)
		if m.Max >= 0 && int64(n) > m.Max-m.done {
			return ErrTooBig
		}
		if _, werr := w.Write(buf[:n]); werr != nil {
			return werr
		}
		m.done += int64(n)
		if m.Progress != nil {
			m.Progress(m.done)
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// writeFile unpacks one file to p. It gets its name only when it is
// complete, so a failed or canceled unpack leaves an existing file alone.
func writeFile(m *Monitor, dest, p string, r io.Reader, mode os.FileMode, mt time.Time) error {
	if err := noLinks(dest, p); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if mode.Perm() == 0 {
		mode = 0o644
	}
	tmp := p + ".kf-partial"
	_ = os.Remove(tmp) // left by a crash; O_EXCL never follows a link
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode.Perm())
	if err != nil {
		return err
	}
	err = m.copy(out, r)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		if !mt.IsZero() {
			_ = os.Chtimes(tmp, mt, mt)
		}
		err = os.Rename(tmp, p)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// link is a symlink member waiting to be made.
type link struct{ name, path, target string }

// makeLinks creates the symlinks of an archive and returns how many it
// made. Links that lead outside dest are left out and reported.
func makeLinks(dest string, links []link) (int, error) {
	n := 0
	var bad []string
	for _, l := range links {
		if !linkInside(dest, l) || noLinks(dest, filepath.Dir(l.path)) != nil {
			bad = append(bad, l.name)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
			return n, err
		}
		if fi, err := os.Lstat(l.path); err == nil {
			if fi.IsDir() {
				bad = append(bad, l.name)
				continue
			}
			if err := os.Remove(l.path); err != nil {
				return n, err
			}
		}
		if err := os.Symlink(filepath.FromSlash(l.target), l.path); err != nil {
			return n, err
		}
		n++
	}
	if len(bad) > 0 {
		return n, fmt.Errorf("%d links not unpacked because they lead outside the folder or a folder is in the way: %s", len(bad), strings.Join(bad, ", "))
	}
	return n, nil
}

// linkInside reports whether a link's target stays inside dest. ".." is
// only accepted at the start of the target: after a name it could climb out
// through another link.
func linkInside(dest string, l link) bool {
	t := filepath.ToSlash(l.target)
	if t == "" || strings.HasPrefix(t, "/") || strings.HasPrefix(t, `\`) || filepath.VolumeName(l.target) != "" {
		return false
	}
	named := false
	for _, part := range strings.Split(t, "/") {
		switch part {
		case "", ".":
		case "..":
			if named {
				return false
			}
		default:
			named = true
		}
	}
	rel, err := filepath.Rel(dest, filepath.Join(filepath.Dir(l.path), filepath.FromSlash(t)))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Extract unpacks the archive at path into dest and returns the number of
// files written.
func Extract(path, dest string) (int, error) { return ExtractSome(path, dest, nil, Monitor{Max: -1}) }

// ExtractSome is Extract limited to the members for which want returns
// true (all members when want is nil), under the limits of m.
func ExtractSome(path, dest string, want func(name string) bool, m Monitor) (int, error) {
	return ExtractAs(path, dest, func(n string) (string, bool) { return n, want == nil || want(n) }, m)
}

// ExtractAs is ExtractSome with names of the caller's choice: name returns
// the path under dest for a member, and false to leave it out.
func ExtractAs(path, dest string, name func(member string) (string, bool), m Monitor) (int, error) {
	n := 0
	// Links are made last, so no member can be written through one.
	var links []link
	switch Detect(path) {
	case Zip:
		r, err := openZip(path)
		if err != nil {
			return 0, err
		}
		defer r.Close()
		for _, f := range r.File {
			as, ok := name(f.Name)
			if !ok {
				continue
			}
			if m.Cancel != nil && m.Cancel() {
				return n, fsys.ErrCanceled
			}
			p, err := safeJoin(dest, as)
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
			if f.Mode()&os.ModeSymlink != 0 {
				target, err := io.ReadAll(io.LimitReader(rc, 4096))
				rc.Close()
				if err != nil {
					return n, err
				}
				links = append(links, link{f.Name, p, string(target)})
				continue
			}
			err = writeFile(&m, dest, p, rc, f.Mode(), zipTime(f))
			rc.Close()
			if err != nil {
				return n, err
			}
			n++
		}
		made, err := makeLinks(dest, links)
		return n + made, err
	case Tar, TarGz, TarBz2:
		err := walkTar(path, m.Cancel, func(h *tar.Header, r io.Reader) error {
			as, ok := name(h.Name)
			if !ok {
				return nil
			}
			p, err := safeJoin(dest, as)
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
				if err := writeFile(&m, dest, p, r, os.FileMode(h.Mode), h.ModTime); err != nil {
					return err
				}
				n++
				return nil
			case tar.TypeSymlink:
				links = append(links, link{h.Name, p, h.Linkname})
			}
			// Hard links and devices are skipped.
			return nil
		})
		if err != nil {
			return n, err
		}
		made, err := makeLinks(dest, links)
		return n + made, err
	case Gzip:
		f, err := fsys.OpenRegular(path)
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
		if err := writeFile(&m, dest, p, zr, 0o644, zr.ModTime); err != nil {
			return 0, err
		}
		return 1, nil
	}
	return 0, fmt.Errorf("%s is not a supported archive", filepath.Base(path))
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
