//go:build unix

package fsys

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestPipesAreRefusedNotWaitedFor(t *testing.T) {
	d := t.TempDir()
	src := filepath.Join(d, "src")
	write(t, filepath.Join(src, "a"), "a")
	write(t, filepath.Join(src, "z"), "z")
	pipe := filepath.Join(src, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skip(err)
	}
	dst := filepath.Join(d, "dst")
	res := make(chan []error, 1)
	go func() {
		_, herr := HashFile(pipe, "MD5", nil)
		res <- []error{Copy(src, dst, nil, nil), CopyFile(pipe, filepath.Join(d, "x"), nil, nil), herr}
	}()
	select {
	case errs := <-res:
		for i, err := range errs {
			if err == nil || !strings.Contains(err.Error(), "pipe") {
				t.Errorf("%d: err = %v", i, err)
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("hangs on a pipe")
	}
	// The rest of the folder is copied all the same.
	if !Exists(filepath.Join(dst, "a")) || !Exists(filepath.Join(dst, "z")) || Exists(filepath.Join(dst, "pipe")) {
		t.Error("wrong files copied")
	}
}
