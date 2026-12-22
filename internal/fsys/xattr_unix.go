//go:build darwin || linux || freebsd || netbsd

package fsys

import (
	"strings"

	"golang.org/x/sys/unix"
)

// CopyXattrs copies the extended attributes of src to dst: Finder tags,
// resource forks and the quarantine flag on macOS, ACLs and user attributes
// on Linux. It is a best effort, like the copying of dates and permissions:
// the target file system may not have them, and some belong to the system.
func CopyXattrs(src, dst string) {
	n, err := unix.Llistxattr(src, nil)
	if err != nil || n <= 0 {
		return
	}
	names := make([]byte, n)
	if n, err = unix.Llistxattr(src, names); err != nil {
		return
	}
	for _, name := range strings.Split(string(names[:n]), "\x00") {
		if name == "" {
			continue
		}
		size, err := unix.Lgetxattr(src, name, nil)
		if err != nil {
			continue
		}
		val := make([]byte, size)
		if size > 0 {
			if size, err = unix.Lgetxattr(src, name, val); err != nil {
				continue
			}
		}
		_ = unix.Lsetxattr(dst, name, val[:size], 0)
	}
}
