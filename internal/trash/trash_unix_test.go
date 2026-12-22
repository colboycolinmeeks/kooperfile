//go:build !windows && !darwin

package trash

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMove(t *testing.T) {
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	src := filepath.Join(t.TempDir(), "doomed.txt")
	os.WriteFile(src, []byte("x"), 0o644)
	if err := Move(src); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("source still exists")
	}
	info, err := os.ReadFile(filepath.Join(data, "Trash", "info", "doomed.txt.trashinfo"))
	if err != nil || !strings.Contains(string(info), "Path="+src) {
		t.Fatalf("bad trashinfo: %s %v", info, err)
	}
}
