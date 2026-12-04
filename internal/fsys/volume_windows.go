//go:build windows

package fsys

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

// VolumeInfo returns the drive, label and free space for path.
func VolumeInfo(path string) Volume {
	root := filepath.VolumeName(path) + `\`
	v := Volume{Mount: root, Label: "NO_LABEL"}
	p, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return v
	}
	var free, total, totalFree uint64
	if windows.GetDiskFreeSpaceEx(p, &free, &total, &totalFree) == nil {
		v.Free, v.Total = free, total
	}
	name := make([]uint16, windows.MAX_PATH+1)
	if windows.GetVolumeInformation(p, &name[0], uint32(len(name)), nil, nil, nil, nil, 0) == nil {
		if s := windows.UTF16ToString(name); s != "" {
			v.Label = s
		}
	}
	return v
}
