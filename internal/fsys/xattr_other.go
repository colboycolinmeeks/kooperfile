//go:build !darwin && !linux && !freebsd && !netbsd

package fsys

// CopyXattrs does nothing here.
// WIN-COMPAT: alternate data streams are not copied.
func CopyXattrs(src, dst string) {}
