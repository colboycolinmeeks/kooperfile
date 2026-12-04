//go:build !windows

package ui

import (
	"os/exec"
	"runtime"
)

// openDefault opens path with the desktop's default application.
func openDefault(path string) error {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	cmd := exec.Command(name, path)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// cmdExe is only used on Windows.
func cmdExe(sh, line string) *exec.Cmd { return exec.Command(sh, "/c", line) }
