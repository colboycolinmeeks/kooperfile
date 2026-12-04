//go:build darwin

package fsys

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func mountPoint(path string) string {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return "/"
	}
	b := make([]byte, 0, len(st.Mntonname))
	for _, c := range st.Mntonname {
		if c == 0 {
			break
		}
		b = append(b, byte(c))
	}
	m := string(b)
	// The sealed system volume and the data volume are both "/" to the user.
	if m == "" || m == "/System/Volumes/Data" {
		return "/"
	}
	return m
}

// rootLabel finds the Finder name of the boot volume: /Volumes holds a
// symlink to "/" named after it (usually "Macintosh HD").
func rootLabel() string {
	des, err := os.ReadDir("/Volumes")
	if err == nil {
		for _, de := range des {
			if t, err := os.Readlink(filepath.Join("/Volumes", de.Name())); err == nil && t == "/" {
				return de.Name()
			}
		}
	}
	return "ROOT"
}
