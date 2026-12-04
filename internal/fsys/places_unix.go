//go:build unix

package fsys

import (
	"os"
	"os/user"
	"path/filepath"
	"runtime"
)

// Places lists the "drives" reachable with the number keys.
// DOS-COMPAT: keys 1-9 selected drives A: to I:. On Unix they select
// 1 = root, 2 = home, then mounted volumes in the order found.
func Places() []Place {
	ps := []Place{{Label: "/", Path: "/"}}
	if h, err := os.UserHomeDir(); err == nil {
		ps = append(ps, Place{Label: "~ home", Path: h})
	}
	var roots []string
	if runtime.GOOS == "darwin" {
		roots = []string{"/Volumes"}
	} else {
		name := ""
		if u, err := user.Current(); err == nil {
			name = u.Username
		}
		roots = []string{"/media/" + name, "/run/media/" + name, "/mnt"}
	}
	for _, r := range roots {
		des, err := os.ReadDir(r)
		if err != nil {
			continue
		}
		for _, de := range des {
			p := filepath.Join(r, de.Name())
			if t, err := os.Readlink(p); err == nil && t == "/" {
				continue // macOS boot volume alias
			}
			if fi, err := os.Stat(p); err == nil && fi.IsDir() {
				ps = append(ps, Place{Label: de.Name(), Path: p})
			}
		}
	}
	return ps
}
