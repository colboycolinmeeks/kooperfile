//go:build unix

package archive

import (
	"path/filepath"
	"syscall"
	"testing"
)

func TestCollectReportsWhatItCannotStore(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "pipe")
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Skip(err)
	}
	srcs, skipped, err := Collect(filepath.Dir(d), []string{d}, nil)
	if err != nil || len(srcs) != 0 || len(skipped) != 1 || skipped[0] != p {
		t.Errorf("Collect = %v, %v, %v", srcs, skipped, err)
	}
}
