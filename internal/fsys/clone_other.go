//go:build !darwin

package fsys

// cloneFile is only for macOS; copyChunks does the same job on Linux.
func cloneFile(src, dst string) bool { return false }
