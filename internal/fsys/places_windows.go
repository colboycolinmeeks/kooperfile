//go:build windows

package fsys

import (
	"golang.org/x/sys/windows"
)

// Places lists drive letters A: to Z:. Unlike the Unix list, the index of
// each place is fixed so that key 1 is always A:, 3 is always C:, and so on,
// exactly as in Stereo Shell. Missing drives have an empty Path.
func Places() []Place {
	mask, _ := windows.GetLogicalDrives()
	ps := make([]Place, 26)
	for i := 0; i < 26; i++ {
		l := string(rune('A' + i))
		ps[i].Label = l + ":"
		if mask&(1<<uint(i)) != 0 {
			ps[i].Path = l + `:\`
		}
	}
	return ps
}
