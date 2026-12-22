package ui

import (
	"github.com/gdamore/tcell/v2"

	"github.com/colboycolinmeeks/kooperfile/internal/config"
)

// The 16 CGA/EGA text-mode colours, in BIOS attribute order.
const (
	cBlack = iota
	cBlue
	cGreen
	cCyan
	cRed
	cMagenta
	cBrown
	cLightGray
	cDarkGray
	cLightBlue
	cLightGreen
	cLightCyan
	cLightRed
	cLightMagenta
	cYellow
	cWhite
)

// cgaRGB holds the exact colours of a VGA text screen, which is what the
// original screenshot shows.
var cgaRGB = [16]int32{
	0x000000, 0x0000AA, 0x00AA00, 0x00AAAA, 0xAA0000, 0xAA00AA, 0xAA5500, 0xAAAAAA,
	0x555555, 0x5555FF, 0x55FF55, 0x55FFFF, 0xFF5555, 0xFF55FF, 0xFFFF55, 0xFFFFFF,
}

// cgaANSI maps the same colours onto the terminal's own 16-colour palette,
// for terminals with a carefully chosen theme or no 256/true-colour support.
var cgaANSI = [16]tcell.Color{
	tcell.ColorBlack, tcell.ColorNavy, tcell.ColorGreen, tcell.ColorTeal,
	tcell.ColorMaroon, tcell.ColorPurple, tcell.ColorOlive, tcell.ColorSilver,
	tcell.ColorGray, tcell.ColorBlue, tcell.ColorLime, tcell.ColorAqua,
	tcell.ColorRed, tcell.ColorFuchsia, tcell.ColorYellow, tcell.ColorWhite,
}

// sideTheme is the colour set of one file window.
type sideTheme struct {
	Bg, Border, Title, Text, Cursor, Marked, MarkedCursor, Error tcell.Style
}

// Theme holds every style the UI draws with.
type Theme struct {
	Mono      bool
	Screen    tcell.Style // outside the 80x25 page
	Side      [2]sideTheme
	StatusKey tcell.Style
	StatusApp tcell.Style
	StatusClk tcell.Style
	FKeyNum   tcell.Style
	FKeyLabel tcell.Style
	Menu      tcell.Style
	MenuBor   tcell.Style
	MenuTitle tcell.Style
	MenuHot   tcell.Style
	MenuSel   tcell.Style
	MenuSelHt tcell.Style
	MenuOff   tcell.Style
	Input     tcell.Style
	InputSel  tcell.Style // selected text in an input field
	InputOff  tcell.Style // an input field of a dialog that does not have focus
	ViewText  tcell.Style
	ViewBar   tcell.Style
	ViewFound tcell.Style
}

// NewTheme builds the theme for a config scheme name.
func NewTheme(scheme string) *Theme {
	switch scheme {
	case config.SchemeMono:
		return monoTheme()
	case config.SchemeANSI:
		return colourTheme(func(i int) tcell.Color { return cgaANSI[i] })
	default:
		return colourTheme(func(i int) tcell.Color { return tcell.NewHexColor(cgaRGB[i]) })
	}
}

func colourTheme(c func(int) tcell.Color) *Theme {
	st := func(fg, bg int) tcell.Style {
		return tcell.StyleDefault.Foreground(c(fg)).Background(c(bg))
	}
	// Text needs a contrast of 4.5 to 1 with its background to be easy to
	// read (WCAG AA), which TestContrast checks. White on cyan or green and
	// light red on red, as DOS programs had them, fall short; so such text
	// is black, blue or white here. Frames keep the original colours.
	side := func(bg, border, title, cursorFg int) sideTheme {
		return sideTheme{
			Bg:     st(cWhite, bg),
			Border: st(border, bg),
			Title:  st(title, bg),
			Text:   st(cWhite, bg),
			Cursor: st(cursorFg, cLightGray),
			// Selected items are green bars, light green on black under the
			// cursor, so they stand out from the rest of the window.
			Marked:       st(cBlack, cGreen),
			MarkedCursor: st(cLightGreen, cBlack),
			Error:        st(cYellow, bg),
		}
	}
	return &Theme{
		Screen:    st(cLightGray, cBlack),
		Side:      [2]sideTheme{side(cBlue, cLightCyan, cLightCyan, cBlue), side(cRed, cLightRed, cWhite, cBlack)},
		StatusKey: st(cBlack, cCyan),
		StatusApp: st(cBlue, cCyan),
		StatusClk: st(cBlack, cCyan),
		FKeyNum:   st(cBlack, cLightGray),
		FKeyLabel: st(cLightGray, cBlack),
		Menu:      st(cBlack, cCyan),
		MenuBor:   st(cWhite, cCyan),
		MenuTitle: st(cYellow, cBlack),
		MenuHot:   st(cBlue, cCyan),
		MenuSel:   st(cLightCyan, cBlack),
		MenuSelHt: st(cYellow, cBlack),
		MenuOff:   st(cDarkGray, cCyan),
		Input:     st(cWhite, cBlue),
		InputSel:  st(cBlack, cLightGray),
		InputOff:  st(cLightGray, cBlue),
		ViewText:  st(cWhite, cBlue),
		ViewBar:   st(cBlack, cCyan),
		ViewFound: st(cBlack, cYellow),
	}
}

// monoTheme is the black and white scheme. It relies on bold and reverse
// video rather than colour, so it also suits monochrome terminals.
func monoTheme() *Theme {
	n := tcell.StyleDefault.Foreground(tcell.ColorSilver).Background(tcell.ColorBlack)
	b := n.Foreground(tcell.ColorWhite).Bold(true)
	r := tcell.StyleDefault.Foreground(tcell.ColorBlack).Background(tcell.ColorWhite)
	side := func(border tcell.Style) sideTheme {
		return sideTheme{
			Bg: n, Border: border, Title: b, Text: n,
			Cursor:       r,
			Marked:       b.Background(tcell.ColorGray).Underline(true),
			MarkedCursor: r.Bold(true).Underline(true),
			Error:        b,
		}
	}
	return &Theme{
		Mono:      true,
		Screen:    n,
		Side:      [2]sideTheme{side(b), side(b)},
		StatusKey: r,
		StatusApp: r,
		StatusClk: r,
		FKeyNum:   r,
		FKeyLabel: n,
		Menu:      n,
		MenuBor:   b,
		MenuTitle: b,
		MenuHot:   b.Underline(true),
		MenuSel:   r,
		MenuSelHt: r.Underline(true),
		MenuOff:   n.Dim(true),
		Input:     r,
		InputSel:  b.Underline(true),
		InputOff:  r,
		ViewText:  n,
		ViewBar:   r,
		ViewFound: r,
	}
}
