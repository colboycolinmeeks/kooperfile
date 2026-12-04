//go:build !windows && !darwin

// Package trash moves files to the desktop's trash / recycle bin.
package trash

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Move sends path to the trash following the freedesktop.org Trash spec, so
// the item can be restored from the desktop's file manager.
func Move(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(abs); err != nil {
		return err
	}

	home, err := homeTrash()
	if err != nil {
		return err
	}
	if err := moveInto(home, abs, abs); err == nil {
		return nil
	} else if !errors.Is(err, syscall.EXDEV) {
		return err
	}

	// Different filesystem: use $topdir/.Trash-$uid.
	top := mountTop(abs)
	dir := filepath.Join(top, fmt.Sprintf(".Trash-%d", os.Getuid()))
	rel, rerr := filepath.Rel(top, abs)
	if rerr != nil {
		rel = abs
	}
	if err := moveInto(dir, abs, rel); err != nil {
		return fmt.Errorf("cannot move to trash: %w", err)
	}
	return nil
}

func homeTrash() (string, error) {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		data = filepath.Join(h, ".local", "share")
	}
	return filepath.Join(data, "Trash"), nil
}

func moveInto(trashDir, abs, recordedPath string) error {
	files := filepath.Join(trashDir, "files")
	info := filepath.Join(trashDir, "info")
	if err := os.MkdirAll(files, 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(info, 0o700); err != nil {
		return err
	}
	base := filepath.Base(abs)
	name := base
	var infoFile *os.File
	for i := 2; ; i++ {
		f, err := os.OpenFile(filepath.Join(info, name+".trashinfo"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			if _, serr := os.Lstat(filepath.Join(files, name)); serr != nil {
				infoFile = f
				break
			}
			f.Close()
			os.Remove(f.Name())
		} else if !os.IsExist(err) {
			return err
		}
		ext := filepath.Ext(base)
		name = fmt.Sprintf("%s.%d%s", strings.TrimSuffix(base, ext), i, ext)
	}
	u := (&url.URL{Path: recordedPath}).EscapedPath()
	fmt.Fprintf(infoFile, "[Trash Info]\nPath=%s\nDeletionDate=%s\n", u, time.Now().Format("2006-01-02T15:04:05"))
	infoFile.Close()

	if err := os.Rename(abs, filepath.Join(files, name)); err != nil {
		os.Remove(infoFile.Name())
		var le *os.LinkError
		if errors.As(err, &le) {
			return le.Err
		}
		return err
	}
	return nil
}

// mountTop finds the top directory of the filesystem containing path.
func mountTop(path string) string {
	var st syscall.Stat_t
	if syscall.Lstat(path, &st) != nil {
		return filepath.Dir(path)
	}
	dev := st.Dev
	cur := filepath.Dir(path)
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return cur
		}
		var ps syscall.Stat_t
		if syscall.Stat(parent, &ps) != nil || ps.Dev != dev {
			return cur
		}
		cur = parent
	}
}
