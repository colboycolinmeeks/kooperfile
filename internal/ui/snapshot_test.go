package ui

import (
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/colboycolinmeeks/kooperfile/internal/config"
)

// toHTML renders the simulated screen as an HTML page, so the look can be
// checked in a browser without a terminal.
func (h *harness) toHTML(title string) string {
	cells, w, ht := h.scr.GetContents()
	var b strings.Builder
	fmt.Fprintf(&b, "<!DOCTYPE html><html><head><meta charset=\"utf-8\"><title>%s</title>", html.EscapeString(title))
	b.WriteString(`<style>body{background:#222;margin:16px}pre{font:20px/1.15 "Menlo","DejaVu Sans Mono","Consolas",monospace;margin:0;display:inline-block}span{white-space:pre}</style></head><body><pre>`)
	hex := func(c tcell.Color, def string) string {
		if c == tcell.ColorDefault || c == tcell.ColorReset {
			return def
		}
		return fmt.Sprintf("#%06x", c.Hex())
	}
	for y := 0; y < ht; y++ {
		for x := 0; x < w; x++ {
			c := cells[y*w+x]
			fg, bg, attr := c.Style.Decompose()
			if attr&tcell.AttrReverse != 0 {
				fg, bg = bg, fg
			}
			r := " "
			if len(c.Runes) > 0 && c.Runes[0] != 0 {
				r = string(c.Runes)
			}
			weight := ""
			if attr&tcell.AttrBold != 0 {
				weight = ";font-weight:bold"
			}
			if attr&tcell.AttrUnderline != 0 {
				weight += ";text-decoration:underline"
			}
			fmt.Fprintf(&b, `<span style="color:%s;background:%s%s">%s</span>`,
				hex(fg, "#aaaaaa"), hex(bg, "#000000"), weight, html.EscapeString(r))
		}
		b.WriteByte('\n')
	}
	b.WriteString("</pre></body></html>\n")
	return b.String()
}

// TestSnapshots writes HTML pictures of the main screens to $KF_SNAPSHOTS.
// Run it with `make snapshots`.
func TestSnapshots(t *testing.T) {
	dir := os.Getenv("KF_SNAPSHOTS")
	if dir == "" {
		t.Skip("set KF_SNAPSHOTS to a directory to write screen snapshots")
	}
	left, right := fixture(t)
	save := func(h *harness, name string) {
		if err := os.WriteFile(filepath.Join(dir, name+".html"), []byte(h.toHTML(name)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h := start(t, left, right, 80, 25)
	save(h, "1-main")
	h.key(tcell.KeyRune, ' ', 0)
	h.key(tcell.KeyRune, ' ', 0)
	h.key(tcell.KeyTab, 0, 0)
	save(h, "2-right-hooked")
	h.key(tcell.KeyTab, 0, 0)
	h.key(tcell.KeyEscape, 0, 0)
	save(h, "3-file-menu")
	h.key(tcell.KeyRight, 0, 0)
	h.key(tcell.KeyRight, 0, 0)
	save(h, "4-folder-menu")
	h.key(tcell.KeyEscape, 0, 0)
	h.key(tcell.KeyF5, 0, 0)
	save(h, "5-copy-dialog")
	h.key(tcell.KeyEscape, 0, 0)
	h.key(tcell.KeyCtrlF, 0, 0)
	save(h, "6-search")
	h.key(tcell.KeyEscape, 0, 0)
	h.key(tcell.KeyRune, 'm', tcell.ModAlt)
	save(h, "7-multi-rename")
	h.key(tcell.KeyEscape, 0, 0)
	h.key(tcell.KeyF10, 0, tcell.ModShift)
	save(h, "8-context-menu")
	h.key(tcell.KeyEscape, 0, 0)
	h.key(tcell.KeyCtrlQ, 0, 0)
	save(h, "9-quick-view")
	h.key(tcell.KeyCtrlQ, 0, 0)
	h.app.setScheme(config.SchemeMono)
	h.key(tcell.KeyCtrlL, 0, 0)
	save(h, "10-mono")
	h.key(tcell.KeyF12, 0, 0)
	save(h, "11-settings")
	h.key(tcell.KeyEscape, 0, 0)
}
