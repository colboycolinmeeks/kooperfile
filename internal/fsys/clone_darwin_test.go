//go:build darwin

package fsys

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestLockedFileCanBeCopied(t *testing.T) {
	d := t.TempDir()
	src, dst := filepath.Join(d, "src"), filepath.Join(d, "dst")
	write(t, src, "x")
	if err := unix.Chflags(src, unix.UF_IMMUTABLE); err != nil {
		t.Skip(err)
	}
	defer func() { _ = unix.Chflags(src, 0) }()
	for i := 0; i < 2; i++ { // the second copy replaces the first
		if err := CopyFile(src, dst, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if b, _ := os.ReadFile(dst); string(b) != "x" {
		t.Errorf("copy = %q", b)
	}
}

func TestCloneIsIndependent(t *testing.T) {
	d := t.TempDir()
	src, dst := filepath.Join(d, "src"), filepath.Join(d, "dst")
	write(t, src, "before")
	if !cloneFile(src, dst) {
		t.Skip("this disk has no clones")
	}
	write(t, src, "after!")
	if b, _ := os.ReadFile(dst); string(b) != "before" {
		t.Errorf("clone = %q", b)
	}
}
