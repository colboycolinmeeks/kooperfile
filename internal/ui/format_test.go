package ui

import (
	"testing"

	"github.com/colboycolinmeeks/kooperfile/internal/config"
	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

// The free space on the bottom border is formatted like the file sizes,
// never as a raw byte count, however wide the panel is.
func TestCountLineFreeSpace(t *testing.T) {
	cfg := config.Default()
	a := &App{cfg: cfg}
	p := &Panel{Files: make([]fsys.Entry, 14), Total: 14, Vol: fsys.Volume{Free: 1_500_000_000_000}}
	want := "14 files " + human(1_500_000_000_000) + " free"
	if got := a.countLine(p, 200); got != want {
		t.Errorf("short format: got %q, want %q", got, want)
	}
	cfg.SizeFormat = config.SizeBytes
	if got := a.countLine(p, 200); got != "14 files 1,500,000,000,000 bytes free" {
		t.Errorf("bytes format: got %q", got)
	}
	if got := a.countLine(p, 30); got != want { // too narrow: falls back to short
		t.Errorf("bytes format, narrow: got %q, want %q", got, want)
	}
}
