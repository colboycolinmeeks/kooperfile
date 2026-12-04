package fsys

import "sort"

// SortMode says how a file window is ordered.
type SortMode string

// The sort modes.
const (
	SortName SortMode = "name" // name/ext.
	SortExt  SortMode = "ext"  // ext./name
	SortSize SortMode = "size"
	SortDate SortMode = "date"
	SortNone SortMode = "none" // directory order
)

// SortModes lists every mode in the order of StS's "SELECT A SORT
// CRITERION" menu.
var SortModes = []SortMode{SortExt, SortName, SortDate, SortSize, SortNone}

// ParseSort converts a saved string into a mode, defaulting to name.
func ParseSort(s string) SortMode {
	for _, m := range SortModes {
		if string(m) == s {
			return m
		}
	}
	return SortName
}

// Label is the text shown after "sorted by:".
func (m SortMode) Label() string {
	switch m {
	case SortExt:
		return "ext./name"
	case SortSize:
		return "file size"
	case SortDate:
		return "file date"
	case SortNone:
		return "un-sorted"
	default:
		return "name/ext."
	}
}

// MenuText is the line in the F3 sort menu.
func (m SortMode) MenuText() string {
	switch m {
	case SortExt:
		return "Extension/name."
	case SortSize:
		return "Sizes of files."
	case SortDate:
		return "Dates of files."
	case SortNone:
		return "Unsorted (disk order)."
	default:
		return "Name/extension."
	}
}

// lessName is the name order: the name without its extension first, so
// "a.txt" comes before "a-b.txt" and "readme" before "Readme.md", then the
// extension; both compared as CompareNames does, with case deciding last.
func lessName(a, b Entry) bool {
	cb, tb := compareNames(a.Base(), b.Base())
	if cb != 0 {
		return cb < 0
	}
	ce, te := compareNames(a.Ext(), b.Ext())
	if ce != 0 {
		return ce < 0
	}
	// Only case or leading zeros differ.
	if tb != 0 {
		return tb < 0
	}
	if te != 0 {
		return te < 0
	}
	return a.Name < b.Name
}

// Sort orders files in place. Size and date sort largest/newest first, as
// a directory listing user usually wants; reverse flips any mode.
func Sort(files []Entry, m SortMode, reverse bool) {
	var less func(a, b Entry) bool
	switch m {
	case SortNone:
		if reverse {
			for i, j := 0, len(files)-1; i < j; i, j = i+1, j-1 {
				files[i], files[j] = files[j], files[i]
			}
		}
		return
	case SortExt:
		less = func(a, b Entry) bool {
			if c := CompareNames(a.Ext(), b.Ext()); c != 0 {
				return c < 0
			}
			return lessName(a, b)
		}
	case SortSize:
		less = func(a, b Entry) bool {
			if a.Size != b.Size {
				return a.Size > b.Size
			}
			return lessFold(a.Name, b.Name)
		}
	case SortDate:
		less = func(a, b Entry) bool {
			if !a.ModTime.Equal(b.ModTime) {
				return a.ModTime.After(b.ModTime)
			}
			return lessFold(a.Name, b.Name)
		}
	default:
		less = lessName
	}
	sort.SliceStable(files, func(i, j int) bool {
		if reverse {
			return less(files[j], files[i])
		}
		return less(files[i], files[j])
	})
}
