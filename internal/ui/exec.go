package ui

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"golang.org/x/term"
)

var execCommand = exec.Command

// shellCmd builds a command that runs line through the user's shell.
// DOS-COMPAT: COMMAND.COM becomes $SHELL (or cmd.exe on Windows).
func (a *App) shellCmd(line string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		sh := a.cfg.Shell
		if sh == "" {
			sh = os.Getenv("COMSPEC")
		}
		if sh == "" {
			sh = "cmd.exe"
		}
		return cmdExe(sh, line)
	}
	return exec.Command(a.shellPath(), "-c", line)
}

func (a *App) shellPath() string {
	if a.cfg.Shell != "" {
		return a.cfg.Shell
	}
	if s := os.Getenv("SHELL"); s != "" {
		return s
	}
	if runtime.GOOS == "windows" {
		if s := os.Getenv("COMSPEC"); s != "" {
			return s
		}
		return "cmd.exe"
	}
	return "/bin/sh"
}

// quote makes s safe to paste into a shell command line.
func quote(s string) string {
	if runtime.GOOS == "windows" {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// runForeground hands the terminal to cmd, then takes it back. With pause
// set it waits for Enter first so the output can be read.
func (a *App) runForeground(cmd *exec.Cmd, dir string, pause bool) error {
	return a.runForegroundMsg(cmd, dir, pause, "")
}

// runForegroundMsg is runForeground with a line printed before cmd starts.
func (a *App) runForegroundMsg(cmd *exec.Cmd, dir string, pause bool, banner string) error {
	if !a.running {
		return fmt.Errorf("no terminal")
	}
	cmd.Dir = dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := a.scr.Suspend(); err != nil {
		return err
	}
	if banner != "" {
		fmt.Println(banner)
	}
	err := cmd.Run()
	if err != nil {
		fmt.Fprintf(os.Stderr, "\n%v\n", err)
	}
	if pause || err != nil {
		fmt.Print("\n>>> PRESS ANY KEY to return to " + AppName + ". <<<")
		waitKey()
	}
	if rerr := a.scr.Resume(); rerr != nil {
		return rerr
	}
	a.reload()
	return err
}

// waitKey waits for a single key press on the terminal.
func waitKey() {
	fd := int(os.Stdin.Fd())
	if old, err := term.MakeRaw(fd); err == nil {
		defer func() { _ = term.Restore(fd, old) }()
		var b [16]byte
		_, _ = os.Stdin.Read(b[:])
		return
	}
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
}

// editorCmd returns the editor command line, without the file.
func (a *App) editorCmd() string {
	for _, e := range []string{a.cfg.Editor, os.Getenv("VISUAL"), os.Getenv("EDITOR")} {
		if e != "" {
			return e
		}
	}
	if runtime.GOOS == "windows" {
		return "notepad"
	}
	return "vi"
}

// printFile sends files to the printer.
// DOS-COMPAT: StS wrote straight to PRN: with DOS function 40h. Kooper File
// hands the file to the system print spooler (lp, lpr, or the configured
// print command) instead.
func (a *App) printFile(paths ...string) error {
	pc := a.cfg.PrintCommand
	if pc == "" {
		switch {
		case runtime.GOOS == "windows":
			return fmt.Errorf("set a print command in setup (Alt-S)")
		case lookPath("lp"):
			pc = "lp"
		case lookPath("lpr"):
			pc = "lpr"
		default:
			return fmt.Errorf("no lp or lpr found; set a print command in setup")
		}
	}
	line := pc
	for _, p := range paths {
		line += " " + quote(p)
	}
	out, err := a.shellCmd(line).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func lookPath(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// isExecutable reports whether a file can be run directly.
func isExecutable(path string, mode os.FileMode) bool {
	if runtime.GOOS == "windows" {
		switch strings.ToLower(extOf(path)) {
		case "exe", "com", "bat", "cmd", "ps1":
			return true
		}
		return false
	}
	return mode.IsRegular() && mode.Perm()&0o111 != 0 && !isMedia(path)
}

// isMedia reports whether the name is that of a picture, sound, video or
// document. Shared, FAT and network drives often mark every file
// executable; these must still open in their application.
func isMedia(path string) bool {
	switch strings.ToLower(extOf(path)) {
	case "jpg", "jpeg", "png", "gif", "bmp", "webp", "tif", "tiff", "svg", "ico", "heic", "avif",
		"mp3", "wav", "flac", "ogg", "oga", "opus", "m4a", "aac", "wma", "aif", "aiff", "mid", "midi",
		"mp4", "m4v", "mkv", "webm", "avi", "mov", "wmv", "mpg", "mpeg", "ogv",
		"pdf", "epub", "doc", "docx", "xls", "xlsx", "ppt", "pptx", "odt", "ods", "odp", "rtf":
		return true
	}
	return false
}

func extOf(p string) string {
	i := strings.LastIndexByte(p, '.')
	if i < 0 {
		return ""
	}
	return p[i+1:]
}
