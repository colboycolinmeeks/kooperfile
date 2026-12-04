//go:build unix && !darwin

package fsys

import (
	"os"
	"path/filepath"
	"syscall"
)

// mountPoint walks up from path until the device number changes.
func mountPoint(path string) string {
	dev := func(p string) (uint64, bool) {
		fi, err := os.Stat(p)
		if err != nil {
			return 0, false
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok {
			return 0, false
		}
		return uint64(st.Dev), true
	}
	p, err := filepath.Abs(path)
	if err != nil {
		return "/"
	}
	d, ok := dev(p)
	if !ok {
		return "/"
	}
	for {
		parent := filepath.Dir(p)
		if parent == p {
			return p
		}
		pd, ok := dev(parent)
		if !ok || pd != d {
			return p
		}
		p = parent
	}
}

func rootLabel() string {
	if h, err := os.Hostname(); err == nil && h != "" {
		return h
	}
	return "ROOT"
}
