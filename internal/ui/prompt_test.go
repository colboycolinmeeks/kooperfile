package ui

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/colboycolinmeeks/kooperfile/internal/archive"
	"github.com/colboycolinmeeks/kooperfile/internal/config"
)

// click presses and releases the left button.
func (h *harness) click(x, y int) {
	h.scr.InjectMouse(x, y, tcell.Button1, 0)
	h.scr.InjectMouse(x, y, tcell.ButtonNone, 0)
	h.app.Sync()
}

func TestOnlyAChoiceCanBeClicked(t *testing.T) {
	left, right := fixture(t)
	target := filepath.Join(right, "ASP_NOTE.TXT")
	put(t, target, "keep")
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyF5, 0, tcell.ModShift)
	h.want("Overwrite")
	for _, p := range [][2]int{{10, 10}, {3, 23}, {79, 24}, {6, 24}} { // panel, question, gaps
		h.click(p[0], p[1])
		h.want("Overwrite")
	}
	h.key(tcell.KeyEnter, 0, 0) // Enter keeps the file
	h.want("0 files copied")
	if body(target) != "keep" {
		t.Fatal("Enter replaced the file")
	}
	h.key(tcell.KeyF5, 0, tcell.ModShift)
	h.want("Overwrite")
	h.click(2, 24) // [Y]es
	h.want("1 files copied")
	if body(target) == "keep" {
		t.Error("[Y]es did not replace the file")
	}
}

func TestChoiceAt(t *testing.T) {
	const s = "[Y]es  [N]o  (Enter = no)"
	for x, want := range map[int]rune{-1: 0, 0: 'y', 4: 'y', 5: 0, 6: 0, 7: 'n', 10: 'n', 11: 0, 14: 0, 99: 0} {
		if got := choiceAt(s, x); got != want {
			t.Errorf("choiceAt(%d) = %q, want %q", x, got, want)
		}
	}
}

func TestLongErrorsCanBeRead(t *testing.T) {
	d := t.TempDir()
	h := start(t, d, d, 80, 25)
	var lines []string
	for i := 0; i < 40; i++ {
		lines = append(lines, fmt.Sprintf("open /%s/file%d: permission denied", strings.Repeat("deep/", 25), i))
	}
	h.app.cmds["refresh"].run = func() { h.app.errorBox("Copying", lines...) }
	h.key(tcell.KeyCtrlR, 0, tcell.ModCtrl)
	h.want("ERROR: Copying (40)")
	h.want("file0: permission")
	h.key(tcell.KeyEnd, 0, 0)
	h.want("file39:")
	h.want("permission denied")
	h.key(tcell.KeyEscape, 0, 0)
	if h.contains("ERROR") {
		t.Error("the list did not close")
	}
}

func TestWrapText(t *testing.T) {
	for in, want := range map[string]string{
		"one two three": "one two|three", "": "", "abcdefghijkl": "abcdefgh|ijkl", "a abcdefghij b": "a|abcdefgh|ij b", "日本語日本": "日本語日|本",
	} {
		if got := strings.Join(wrapText(in, 8), "|"); got != want {
			t.Errorf("wrapText(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestContrast holds all text in the classic colours to WCAG AA.
func TestContrast(t *testing.T) {
	lum := func(c tcell.Color) float64 {
		r, g, b := c.RGB()
		f := func(v int32) float64 {
			x := float64(v) / 255
			if x <= 0.04045 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return 0.2126*f(r) + 0.7152*f(g) + 0.0722*f(b)
	}
	check := func(name string, st tcell.Style) {
		fg, bg, _ := st.Decompose()
		l1, l2 := lum(fg), lum(bg)
		if r := (max(l1, l2) + 0.05) / (min(l1, l2) + 0.05); r < 4.5 {
			t.Errorf("%s: contrast %.1f to 1", name, r)
		}
	}
	th := NewTheme(config.SchemeClassic)
	skip := map[string]bool{"Border": true, "MenuBor": true, "MenuOff": true} // frames, and what cannot be used
	each := func(prefix string, v reflect.Value) {
		for i := 0; i < v.NumField(); i++ {
			if st, ok := v.Field(i).Interface().(tcell.Style); ok && !skip[v.Type().Field(i).Name] {
				check(prefix+v.Type().Field(i).Name, st)
			}
		}
	}
	each("", reflect.ValueOf(*th))
	each("left ", reflect.ValueOf(th.Side[0]))
	each("right ", reflect.ValueOf(th.Side[1]))
}

func TestQuickViewOfArchive(t *testing.T) {
	root := t.TempDir()
	left, right := filepath.Join(root, "l"), filepath.Join(root, "r")
	put(t, filepath.Join(root, "f"), "x")
	put(t, filepath.Join(right, "x"), "")
	_ = os.Mkdir(left, 0o755)
	var srcs []archive.Source
	for i := 0; i < 100; i++ {
		srcs = append(srcs, archive.Source{Name: fmt.Sprintf("member%03d", i), Path: filepath.Join(root, "f")})
	}
	if _, err := archive.Create(filepath.Join(left, "a.tar.gz"), archive.TarGz, srcs, archive.Monitor{}); err != nil {
		t.Fatal(err)
	}
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyCtrlQ, 0, tcell.ModCtrl)
	for i := 0; i < 100 && !h.contains("member000"); i++ {
		time.Sleep(10 * time.Millisecond)
		h.app.Sync()
	}
	h.want("Archive, the first entries")
	h.want("member000")
}
