//go:build !windows

package ui

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

// openDefault opens path with the desktop's default application. The
// opener may run for as long as the application does, so it is waited for in
// the background; report is then called, from another goroutine, with
// anything the user should know.
func openDefault(path string, report func(msg string)) error {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	cmd := exec.Command(name, path)
	// Its own session: closing the terminal must not close the application,
	// and the application cannot write over the screen.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return fmt.Errorf("%s not found (on Linux, install xdg-utils)", name)
		}
		return err
	}
	go func() {
		// xdg-open reports success after handing a file nobody claims to
		// the web browser, so look for the missing association as well.
		mime := ""
		if name == "xdg-open" {
			mime = unassociated(path)
		}
		if mime != "" {
			report("No application is set for " + mime + "; trying the browser")
		}
		if err := cmd.Wait(); err != nil {
			if mime != "" {
				report("No application is set for " + mime)
			} else {
				report("Could not open " + filepath.Base(path) + ": " + name + ": " + err.Error())
			}
		}
	}()
	return nil
}

// unassociated returns the MIME type of path if the desktop has no default
// application for it, or "" if it has one or that cannot be found out.
func unassociated(path string) string {
	out, err := exec.Command("xdg-mime", "query", "filetype", path).Output()
	mime, _, _ := strings.Cut(strings.TrimSpace(string(out)), ";")
	if err != nil || mime == "" {
		return ""
	}
	// The exit status says little here: some versions fail when there is
	// no default, others succeed and print nothing.
	out, err = exec.Command("xdg-mime", "query", "default", mime).Output()
	var exit *exec.ExitError
	if (err != nil && !errors.As(err, &exit)) || strings.TrimSpace(string(out)) != "" {
		return ""
	}
	return mime
}

// cmdExe is only used on Windows.
func cmdExe(sh, line string) *exec.Cmd { return exec.Command(sh, "/c", line) }
