//go:build unix

package fsys

import (
	"path/filepath"

	"golang.org/x/sys/unix"
)

// VolumeInfo returns details of the volume holding path.
// DOS-COMPAT: drive letters and volume labels have no direct Unix
// equivalent; the mount point stands in for the drive and its name for the
// label.
func VolumeInfo(path string) Volume {
	v := Volume{Mount: mountPoint(path)}
	var st unix.Statfs_t
	if unix.Statfs(path, &st) == nil {
		v.Free = uint64(st.Bavail) * uint64(st.Bsize)
		v.Total = uint64(st.Blocks) * uint64(st.Bsize)
	}
	if v.Mount == "/" {
		v.Label = rootLabel()
	} else {
		v.Label = filepath.Base(v.Mount)
	}
	return v
}
