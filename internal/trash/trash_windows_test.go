//go:build windows

package trash

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMove(t *testing.T) {
	p := filepath.Join(t.TempDir(), "kf-trash-test.txt")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Move(p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(p); !os.IsNotExist(err) {
		t.Error("source still exists")
	}
}
