//go:build darwin

package fsys

import "golang.org/x/sys/unix"

// cloneFile makes dst a clone of src where the file system can (APFS): it is
// instant and takes no space until one of the two changes. It reports
// whether it did; if not there is no dst.
func cloneFile(src, dst string) bool {
	// A clone of a locked file is locked too, and could not be renamed.
	const locked = unix.UF_IMMUTABLE | unix.UF_APPEND | unix.SF_IMMUTABLE | unix.SF_APPEND
	var st unix.Stat_t
	if unix.Lstat(src, &st) != nil || st.Flags&locked != 0 {
		return false
	}
	return unix.Clonefile(src, dst, unix.CLONE_NOFOLLOW|unix.CLONE_NOOWNERCOPY) == nil
}
