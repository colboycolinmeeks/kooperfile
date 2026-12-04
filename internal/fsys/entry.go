// Package fsys holds the file-system side of Kooper File: listing
// directories, sorting, volume information and file operations.
package fsys

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Entry is one file or directory in a listing.
type Entry struct {
	Name     string
	Size     int64
	ModTime  time.Time
	Mode     os.FileMode
	IsDir    bool
	IsLink   bool
	Hidden   bool
	WinAttrs uint32 // DOS/Windows attribute bits; zero elsewhere
}

// Ext returns the extension without the dot ("" when there is none).
// A leading dot (".profile") is part of the name, not an extension.
func (e Entry) Ext() string { return Ext(e.Name) }

// Base returns the name without its extension.
func (e Entry) Base() string { return strings.TrimSuffix(e.Name, "."+e.Ext()) }

// Ext returns the extension of name without the dot.
func Ext(name string) string {
	i := strings.LastIndexByte(name, '.')
	if i <= 0 || i == len(name)-1 {
		return ""
	}
	return name[i+1:]
}

// Listing is the content of one directory, split the way Stereo Shell shows
// it: files go in the file window and sub-directories in the centre window.
type Listing struct {
	Dir   string
	Files []Entry
	Dirs  []Entry // always starts with ".." unless Dir is a root
}

// ReadDir lists dir. Hidden entries are left out unless showHidden is set.
func ReadDir(dir string, showHidden bool) (*Listing, error) {
	des, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	l := &Listing{Dir: dir}
	if parent := filepath.Dir(dir); parent != dir {
		l.Dirs = append(l.Dirs, Entry{Name: "..", IsDir: true})
	}
	for _, de := range des {
		e := Entry{Name: de.Name()}
		info, err := de.Info()
		if err != nil {
			continue // vanished between ReadDir and Info
		}
		e.Mode = info.Mode()
		e.ModTime = info.ModTime()
		e.Size = info.Size()
		e.IsDir = info.IsDir()
		if info.Mode()&os.ModeSymlink != 0 {
			e.IsLink = true
			if st, err := os.Stat(filepath.Join(dir, e.Name)); err == nil {
				e.IsDir = st.IsDir()
				if !e.IsDir {
					e.Size = st.Size()
				}
			}
		}
		fillAttrs(&e, info)
		e.Hidden = isHidden(dir, e.Name, info)
		if e.Hidden && !showHidden {
			continue
		}
		if e.IsDir {
			e.Size = 0
			l.Dirs = append(l.Dirs, e)
		} else {
			l.Files = append(l.Files, e)
		}
	}
	sortDirs(l.Dirs)
	return l, nil
}

// sortDirs keeps ".." first and sorts the rest by name, case-insensitively.
func sortDirs(d []Entry) {
	sort.SliceStable(d, func(i, j int) bool {
		if d[i].Name == ".." {
			return d[j].Name != ".."
		}
		if d[j].Name == ".." {
			return false
		}
		return lessFold(d[i].Name, d[j].Name)
	})
}

func lessFold(a, b string) bool { return CompareNames(a, b) < 0 }

// CompareNames orders names the way Finder and FreeCommander do: case is
// ignored and runs of digits compare by value, so "file2" comes before
// "file10". Names that only differ in case or leading zeros still get a
// fixed order.
func CompareNames(a, b string) int {
	c, tie := compareNames(a, b)
	if c != 0 {
		return c
	}
	return tie
}

// compareNames returns the order ignoring case and leading zeros, and
// separately the tie-break for names that are equal in that order.
func compareNames(a, b string) (order, tie int) {
	ra, rb := []rune(a), []rune(b)
	i, j := 0, 0
	for i < len(ra) && j < len(rb) {
		ca, cb := ra[i], rb[j]
		if isDigit(ca) && isDigit(cb) {
			si, sj := i, j
			for i < len(ra) && isDigit(ra[i]) {
				i++
			}
			for j < len(rb) && isDigit(rb[j]) {
				j++
			}
			da := strings.TrimLeft(string(ra[si:i]), "0")
			db := strings.TrimLeft(string(rb[sj:j]), "0")
			if len(da) != len(db) {
				return sign(len(da) - len(db)), 0
			}
			if da != db {
				return strings.Compare(da, db), 0
			}
			if tie == 0 {
				tie = sign((i - si) - (j - sj)) // fewer leading zeros first
			}
			continue
		}
		la, lb := unicode.ToLower(ca), unicode.ToLower(cb)
		if la != lb {
			return sign(int(la) - int(lb)), 0
		}
		if tie == 0 && ca != cb {
			tie = sign(int(ca) - int(cb))
		}
		i++
		j++
	}
	if d := (len(ra) - i) - (len(rb) - j); d != 0 {
		return sign(d), 0
	}
	return 0, tie
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}
