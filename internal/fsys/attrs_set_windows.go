//go:build windows

package fsys

import (
	"golang.org/x/sys/windows"
)

// AttrSupport says which attribute bits this platform can change.
func AttrSupport() [4]bool { return [4]bool{true, true, true, true} }

// GetAttrs reads the attribute bits of path.
func GetAttrs(path string) (Attrs, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return Attrs{}, err
	}
	v, err := windows.GetFileAttributes(p)
	if err != nil {
		return Attrs{}, err
	}
	return Attrs{
		Archive:  v&windows.FILE_ATTRIBUTE_ARCHIVE != 0,
		System:   v&windows.FILE_ATTRIBUTE_SYSTEM != 0,
		Hidden:   v&windows.FILE_ATTRIBUTE_HIDDEN != 0,
		ReadOnly: v&windows.FILE_ATTRIBUTE_READONLY != 0,
	}, nil
}

// SetAttrs writes the attribute bits of path.
func SetAttrs(path string, a Attrs) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	v, err := windows.GetFileAttributes(p)
	if err != nil {
		return err
	}
	set := func(bit uint32, on bool) {
		if on {
			v |= bit
		} else {
			v &^= bit
		}
	}
	set(windows.FILE_ATTRIBUTE_ARCHIVE, a.Archive)
	set(windows.FILE_ATTRIBUTE_SYSTEM, a.System)
	set(windows.FILE_ATTRIBUTE_HIDDEN, a.Hidden)
	set(windows.FILE_ATTRIBUTE_READONLY, a.ReadOnly)
	return windows.SetFileAttributes(p, v)
}
