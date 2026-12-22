//go:build unix

package ui

import (
	"path/filepath"
	"syscall"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestPipesDoNotHangTheScreen(t *testing.T) {
	d := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(d, "a.tar"), 0o600); err != nil {
		t.Skip(err)
	}
	if err := syscall.Mkfifo(filepath.Join(d, "b"), 0o600); err != nil {
		t.Skip(err)
	}
	h := start(t, d, d, 80, 25)
	h.key(tcell.KeyCtrlQ, 0, tcell.ModCtrl)
	h.want("a.tar is a pipe")
	h.key(tcell.KeyDown, 0, 0)
	h.want("b is a pipe")
	h.key(tcell.KeyF3, 0, 0)
	h.want("ERROR: View: b is a pipe")
}
