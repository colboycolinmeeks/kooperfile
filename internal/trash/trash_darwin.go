//go:build darwin

// Package trash moves files to the desktop's trash / recycle bin.
package trash

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Move sends path to the macOS Trash. It asks Finder first (which supports
// "Put Back"); if that is not permitted it moves the item into ~/.Trash.
func Move(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(abs); err != nil {
		return err
	}
	esc := strings.ReplaceAll(strings.ReplaceAll(abs, `\`, `\\`), `"`, `\"`)
	script := fmt.Sprintf(`tell application "Finder" to delete (POSIX file "%s" as alias)`, esc)
	if err := exec.Command("osascript", "-e", script).Run(); err == nil {
		return nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".Trash")
	name := filepath.Base(abs)
	if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
		ext := filepath.Ext(name)
		name = fmt.Sprintf("%s %s%s", strings.TrimSuffix(name, ext), time.Now().Format("15.04.05"), ext)
	}
	return os.Rename(abs, filepath.Join(dir, name))
}
