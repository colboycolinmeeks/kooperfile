//go:build windows

package fsys

import (
	"os"
	"strings"
	"syscall"
)

func winAttrs(info os.FileInfo) uint32 {
	if d, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return d.FileAttributes
	}
	return 0
}

func isHidden(_ string, name string, info os.FileInfo) bool {
	return winAttrs(info)&syscall.FILE_ATTRIBUTE_HIDDEN != 0 || strings.HasPrefix(name, ".")
}

func fillAttrs(e *Entry, info os.FileInfo) { e.WinAttrs = winAttrs(info) }

// AttrString shows the DOS attributes the way Stereo Shell did: a capital
// letter when set, lower case when clear (e.g. "Ashr").
func AttrString(e Entry) string {
	a := e.WinAttrs
	flag := func(bit uint32, c byte) byte {
		if a&bit != 0 {
			return c - 'a' + 'A'
		}
		return c
	}
	return string([]byte{
		flag(syscall.FILE_ATTRIBUTE_ARCHIVE, 'a'),
		flag(syscall.FILE_ATTRIBUTE_SYSTEM, 's'),
		flag(syscall.FILE_ATTRIBUTE_HIDDEN, 'h'),
		flag(syscall.FILE_ATTRIBUTE_READONLY, 'r'),
	})
}
