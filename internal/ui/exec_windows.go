//go:build windows

package ui

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// openDefault opens path with its associated application. It calls
// ShellExecute directly rather than "cmd /c start", so a name holding
// & | < > ^ or % is never read by cmd.exe as part of a command.
// ShellExecute itself reports a missing association, so report is not used.
func openDefault(path string, _ func(msg string)) error {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL)
}

// cmdExe runs line through cmd.exe exactly as written. Go's own argument
// quoting follows the C runtime's rules, which cmd.exe does not use, so the
// command line is built by hand: /s /c "line" makes cmd.exe strip only the
// outer quotes and keep those quote() put around each path.
func cmdExe(sh, line string) *exec.Cmd {
	cmd := exec.Command(sh)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: syscall.EscapeArg(sh) + ` /s /c "` + line + `"`,
	}
	return cmd
}
