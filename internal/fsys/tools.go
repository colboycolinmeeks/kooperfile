package fsys

import (
	"bufio"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// ErrCanceled is returned by long operations when their cancel func says so.
var ErrCanceled = errors.New("canceled")

// UniqueName returns path, or "name(2).ext", "name(3).ext"... the first
// that does not exist yet (FreeCommander's "auto rename").
func UniqueName(path string) string {
	if !Exists(path) {
		return path
	}
	dir, base := filepath.Split(path)
	ext := ""
	if e := Ext(base); e != "" {
		ext = "." + e
	}
	stem := strings.TrimSuffix(base, ext)
	for i := 2; ; i++ {
		p := filepath.Join(dir, fmt.Sprintf("%s(%d)%s", stem, i, ext))
		if !Exists(p) {
			return p
		}
	}
}

// Wipe overwrites a file runs times with 0xC1, 0x3E and random bytes,
// renames it to a random name and removes it, as FreeCommander's "Wipe"
// does. Directories are wiped file by file. Flash memory and copy-on-write
// file systems may keep old blocks, so this is a best effort.
func Wipe(path string, runs int, cancel func() bool) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		des, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		for _, de := range des {
			if cancel != nil && cancel() {
				return ErrCanceled
			}
			if err := Wipe(filepath.Join(path, de.Name()), runs, cancel); err != nil {
				return err
			}
		}
		return os.Remove(path)
	}
	if fi.Mode().IsRegular() && fi.Size() > 0 {
		if runs < 1 {
			runs = 1
		}
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		buf := make([]byte, 64*1024)
		for r := 0; r < runs; r++ {
			for _, fill := range []int{0xC1, 0x3E, -1} {
				if _, err := f.Seek(0, io.SeekStart); err != nil {
					f.Close()
					return err
				}
				for left := fi.Size(); left > 0; {
					if cancel != nil && cancel() {
						f.Close()
						return ErrCanceled
					}
					n := int64(len(buf))
					if left < n {
						n = left
					}
					if fill < 0 {
						_, _ = rand.Read(buf[:n])
					} else {
						for i := range buf[:n] {
							buf[i] = byte(fill)
						}
					}
					if _, err := f.Write(buf[:n]); err != nil {
						f.Close()
						return err
					}
					left -= n
				}
				_ = f.Sync()
			}
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	var rb [8]byte
	_, _ = rand.Read(rb[:])
	tmp := filepath.Join(filepath.Dir(path), hex.EncodeToString(rb[:]))
	if os.Rename(path, tmp) == nil {
		path = tmp
	}
	return os.Remove(path)
}

// HashMethods are the checksum methods offered by Create checksums, with
// the file extension each one uses.
var HashMethods = []string{"MD5", "SHA1", "SHA256", "SHA512"}

// NewHash returns the hash for a method name.
func NewHash(method string) (hash.Hash, error) {
	switch strings.ToUpper(method) {
	case "MD5":
		return md5.New(), nil
	case "SHA1":
		return sha1.New(), nil
	case "SHA256":
		return sha256.New(), nil
	case "SHA512":
		return sha512.New(), nil
	}
	return nil, fmt.Errorf("unknown checksum method %q", method)
}

// HashMethodFor returns the method a checksum file's extension stands for.
func HashMethodFor(name string) (string, bool) {
	switch strings.ToLower(Ext(name)) {
	case "md5":
		return "MD5", true
	case "sha1":
		return "SHA1", true
	case "sha256":
		return "SHA256", true
	case "sha512":
		return "SHA512", true
	}
	return "", false
}

// HashFile returns the hex checksum of a file.
func HashFile(path, method string, cancel func() bool) (string, error) {
	h, err := NewHash(method)
	if err != nil {
		return "", err
	}
	f, err := OpenRegular(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	buf := make([]byte, 256*1024)
	for {
		if cancel != nil && cancel() {
			return "", ErrCanceled
		}
		n, err := f.Read(buf)
		h.Write(buf[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ChecksumLine is one "hash *name" line of a checksum file.
type ChecksumLine struct {
	Sum, Name string
}

// ReadChecksums parses an md5sum/sha*sum style file ("hash  name" or
// "hash *name"; lines starting with ";" or "#" are comments).
func ReadChecksums(path string) ([]ChecksumLine, error) {
	f, err := OpenRegular(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []ChecksumLine
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\uFEFF"))
		if l == "" || strings.HasPrefix(l, ";") || strings.HasPrefix(l, "#") {
			continue
		}
		i := strings.IndexAny(l, " \t")
		if i < 0 {
			continue
		}
		name := strings.TrimLeft(l[i:], " \t")
		name = strings.TrimPrefix(name, "*")
		out = append(out, ChecksumLine{Sum: strings.ToLower(l[:i]), Name: filepath.FromSlash(strings.ReplaceAll(name, `\`, "/"))})
	}
	return out, sc.Err()
}

// ParseSize reads "1440K", "650 MB", "4g" or a plain number of bytes.
func ParseSize(s string) (int64, error) {
	t := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), " ", ""))
	t = strings.TrimSuffix(strings.TrimSuffix(t, "B"), "I")
	mult := int64(1)
	if t != "" {
		switch t[len(t)-1] {
		case 'K':
			mult = 1 << 10
		case 'M':
			mult = 1 << 20
		case 'G':
			mult = 1 << 30
		case 'T':
			mult = 1 << 40
		}
		if mult > 1 {
			t = t[:len(t)-1]
		}
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil || f < 0 {
		return 0, fmt.Errorf("not a size: %q", s)
	}
	return int64(f * float64(mult)), nil
}

// SplitParts names the parts SplitFile makes of a file of size bytes:
// name.001, name.002, ... in dir.
func SplitParts(name string, size int64, dir string, partSize int64) []string {
	n := max(1, int((size+partSize-1)/partSize))
	digits := max(3, len(strconv.Itoa(n)))
	parts := make([]string, n)
	for i := range parts {
		parts[i] = filepath.Join(dir, fmt.Sprintf("%s.%0*d", name, digits, i+1))
	}
	return parts
}

// SplitFile cuts src into the parts named by SplitParts, and writes
// name.split describing them for Combine. It returns the part paths. The
// parts get their names only when all are written, so a split that fails
// or is canceled leaves nothing behind and replaces nothing.
func SplitFile(src, dir string, partSize int64, progress func(done int64), cancel func() bool) (parts []string, err error) {
	if partSize < 1 {
		return nil, errors.New("part size must be at least one byte")
	}
	in, err := OpenRegular(src)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return nil, err
	}
	base := filepath.Base(src)
	names := SplitParts(base, fi.Size(), dir, partSize)
	const partial = ".kf-partial"
	var tmps []string
	defer func() {
		if err != nil {
			for _, t := range tmps {
				os.Remove(t)
			}
		}
	}()
	h := sha256.New()
	pw := &progressWriter{w: h, progress: progress, cancel: cancel}
	buf := make([]byte, 256*1024)
	for _, p := range names {
		out, err := os.Create(p + partial)
		if err != nil {
			return nil, err
		}
		tmps = append(tmps, p+partial)
		if _, err := io.CopyBuffer(io.MultiWriter(out, pw), io.LimitReader(in, partSize), buf); err != nil {
			out.Close()
			return nil, err
		}
		if err := out.Close(); err != nil {
			return nil, err
		}
	}
	for _, p := range names {
		if err := os.Rename(p+partial, p); err != nil {
			return nil, err
		}
	}
	ctl := fmt.Sprintf("filename=%s\nsize=%d\nparts=%d\nsha256=%s\n", base, fi.Size(), len(names), hex.EncodeToString(h.Sum(nil)))
	return names, os.WriteFile(filepath.Join(dir, base+".split"), []byte(ctl), 0o644)
}

// SplitInfo describes a set of part files found by FindParts.
type SplitInfo struct {
	Name   string   // name of the original file
	Size   int64    // -1 when unknown
	SHA256 string   // empty when unknown
	Parts  []string // in order
}

// FindParts locates the parts belonging to a ".split" control file or to
// any one numbered part ("name.001").
func FindParts(path string) (SplitInfo, error) {
	dir := filepath.Dir(path)
	base := filepath.Base(path)
	info := SplitInfo{Size: -1}
	if strings.EqualFold(Ext(base), "split") {
		if err := CheckRegular(path); err != nil {
			return info, err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return info, err
		}
		for _, l := range strings.Split(string(data), "\n") {
			k, v, ok := strings.Cut(strings.TrimSpace(l), "=")
			if !ok {
				continue
			}
			switch k {
			case "filename":
				info.Name = filepath.Base(v)
			case "size":
				info.Size, _ = strconv.ParseInt(v, 10, 64)
			case "sha256":
				info.SHA256 = strings.ToLower(v)
			}
		}
		if info.Name == "" {
			info.Name = strings.TrimSuffix(base, "."+Ext(base))
		}
	} else {
		e := Ext(base)
		if _, err := strconv.Atoi(e); err != nil || e == "" {
			return info, fmt.Errorf("%s is not a part file (name.001) or .split file", base)
		}
		info.Name = strings.TrimSuffix(base, "."+e)
		if ctl := filepath.Join(dir, info.Name+".split"); Exists(ctl) {
			return FindParts(ctl)
		}
	}
	des, err := os.ReadDir(dir)
	if err != nil {
		return info, err
	}
	type part struct {
		n    int
		path string
	}
	var ps []part
	for _, de := range des {
		n := de.Name()
		if !strings.HasPrefix(n, info.Name+".") {
			continue
		}
		num, err := strconv.Atoi(strings.TrimPrefix(n, info.Name+"."))
		if err != nil || num < 1 {
			continue
		}
		ps = append(ps, part{num, filepath.Join(dir, n)})
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].n < ps[j].n })
	for i, p := range ps {
		if p.n != i+1 {
			return info, fmt.Errorf("part %d of %s is missing", i+1, info.Name)
		}
		info.Parts = append(info.Parts, p.path)
	}
	if len(info.Parts) == 0 {
		return info, fmt.Errorf("no parts of %s found", info.Name)
	}
	return info, nil
}

// CombineFiles joins parts into dst and checks the size and checksum when
// they are known.
func CombineFiles(info SplitInfo, dst string, progress func(done int64), cancel func() bool) error {
	tmp := dst + ".kf-partial"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	h := sha256.New()
	var done int64
	buf := make([]byte, 256*1024)
	fail := func(err error) error {
		out.Close()
		os.Remove(tmp)
		return err
	}
	for _, p := range info.Parts {
		in, err := OpenRegular(p)
		if err != nil {
			return fail(err)
		}
		for {
			if cancel != nil && cancel() {
				in.Close()
				return fail(ErrCanceled)
			}
			n, rerr := in.Read(buf)
			if n > 0 {
				if _, err := out.Write(buf[:n]); err != nil {
					in.Close()
					return fail(err)
				}
				h.Write(buf[:n])
				done += int64(n)
				if progress != nil {
					progress(done)
				}
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				in.Close()
				return fail(rerr)
			}
		}
		in.Close()
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if info.Size >= 0 && done != info.Size {
		os.Remove(tmp)
		return fmt.Errorf("combined size %d does not match the original %d", done, info.Size)
	}
	if info.SHA256 != "" && hex.EncodeToString(h.Sum(nil)) != info.SHA256 {
		os.Remove(tmp)
		return errors.New("checksum of the combined file does not match the original")
	}
	if Exists(dst) {
		if err := os.Remove(dst); err != nil {
			os.Remove(tmp)
			return err
		}
	}
	return os.Rename(tmp, dst)
}

// WalkFiles lists the files (not directories) under dir with names
// relative to it, stopping after limit entries.
func WalkFiles(dir string, showHidden bool, limit int) ([]Entry, error) {
	var out []Entry
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			if p == dir {
				return err
			}
			return nil
		}
		if p == dir {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		if !showHidden && isHidden(filepath.Dir(p), d.Name(), info) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		e := Entry{Name: rel, Size: info.Size(), ModTime: info.ModTime(), Mode: info.Mode(),
			IsLink: info.Mode()&os.ModeSymlink != 0}
		fillAttrs(&e, info)
		out = append(out, e)
		if limit > 0 && len(out) >= limit {
			return filepath.SkipAll
		}
		return nil
	})
	return out, err
}
