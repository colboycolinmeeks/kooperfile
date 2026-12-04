//go:build !windows

package fsys

import "os"

// AttrSupport says which attribute bits this platform can change.
// DOS-COMPAT: Unix has no archive or system bits, and "hidden" is a
// leading dot in the name, so only read-only (the write permission bits)
// can be toggled.
func AttrSupport() [4]bool { return [4]bool{false, false, false, true} }

// GetAttrs reads the attribute bits of path.
func GetAttrs(path string) (Attrs, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return Attrs{}, err
	}
	return Attrs{
		Hidden:   isHidden("", fi.Name(), fi),
		ReadOnly: fi.Mode().Perm()&0o200 == 0,
	}, nil
}

// SetAttrs applies the bits this platform supports.
func SetAttrs(path string, a Attrs) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	m := fi.Mode().Perm()
	if a.ReadOnly {
		m &^= 0o222
	} else if m&0o200 == 0 {
		m |= 0o200
	}
	return os.Chmod(path, m)
}
