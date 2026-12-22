package ui

import (
	"fmt"

	"github.com/gdamore/tcell/v2"

	"github.com/colboycolinmeeks/kooperfile/internal/config"
)

// setting is one line of the setup screen.
type setting struct {
	label  string
	value  func() string
	change func() // Enter / Space
	help   string
}

func yesNo(b bool) string {
	if b {
		return "Yes"
	}
	return "No"
}

func cycle(cur string, opts ...string) string {
	for i, o := range opts {
		if o == cur {
			return opts[(i+1)%len(opts)]
		}
	}
	return opts[0]
}

func orDefault(s, def string) string {
	if s == "" {
		return "(" + def + ")"
	}
	return s
}

// setup is F12 (Tools > Settings). Changes apply at once; S saves them,
// together with both windows' sort types (and, if chosen, directories).
func (a *App) setup() {
	c := a.cfg
	str := func(title string, field *string) func() {
		return func() {
			if v, ok := a.lineInput(title+" (leave empty for the default):", *field); ok {
				*field = v
			}
		}
	}
	items := []setting{
		{"Colour scheme", func() string { return c.Scheme },
			func() { a.setScheme(cycle(c.Scheme, config.SchemeClassic, config.SchemeANSI, config.SchemeMono)) },
			"classic = exact VGA colours, ansi = terminal palette, mono = black & white"},
		{"Display", func() string {
			if c.Display == config.DisplayFull {
				return "fill terminal"
			}
			return "classic 80x25"
		}, a.toggleDisplay, "F11 switches this from the main screen too"},
		{"Date format", func() string {
			return map[string]string{"mdy": "mm-dd-yy", "dmy": "dd-mm-yy", "iso": "yyyy-mm-dd"}[c.DateFormat]
		},
			func() { c.DateFormat = cycle(c.DateFormat, config.DateMDY, config.DateDMY, config.DateISO) },
			"Two-digit years match the original; iso shows four"},
		{"File sizes", func() string {
			if c.SizeFormat == config.SizeBytes {
				return "exact bytes (20,457)"
			}
			return "short (20 KB, 5.5 MB)"
		}, func() { c.SizeFormat = cycle(c.SizeFormat, config.SizeShort, config.SizeBytes) },
			"Short sizes count in 1000s on macOS (as Finder does), 1024s elsewhere"},
		{"24 hour clock", func() string { return yesNo(c.Clock24) }, func() { c.Clock24 = !c.Clock24 }, ""},
		{"Show hidden files", func() string { return yesNo(c.ShowHidden) },
			func() { c.ShowHidden = !c.ShowHidden; a.reload() }, "Dot files on Unix, hidden attribute on Windows"},
		{"Delete to the trash (Del)", func() string { return yesNo(c.UseTrash) }, func() { c.UseTrash = !c.UseTrash }, "No = Del deletes permanently, like Shift+Del"},
		{"Confirm delete", func() string { return yesNo(c.ConfirmErase) }, func() { c.ConfirmErase = !c.ConfirmErase }, "Show the Delete dialog first (Wipe always asks)"},
		{"Confirm overwrite", func() string { return yesNo(c.ConfirmOver) }, func() { c.ConfirmOver = !c.ConfirmOver }, "Copy/move start in Ask mode; No = overwrite all"},
		{"Enter on a file", func() string {
			return map[string]string{config.EnterOpen: "open with its program", config.EnterView: "view (F3)", config.EnterEdit: "edit (F4)"}[c.EnterAction]
		}, func() { c.EnterAction = cycle(c.EnterAction, config.EnterOpen, config.EnterView, config.EnterEdit) },
			"Archives, checksum files and programs are always handled specially"},
		{"Start in saved directories", func() string { return yesNo(c.RestoreDirs) }, func() { c.RestoreDirs = !c.RestoreDirs }, "Save remembers both windows' directories"},
		{"Save the history", func() string { return yesNo(c.SaveHistory) }, func() { c.SaveHistory = !c.SaveHistory; a.saveHistory() }, "Commands, folders and searches; No deletes the file (Tools > Clear history too)"},
		{"Editor (F4)", func() string { return orDefault(c.Editor, a.editorCmdDefault()) }, str("Editor command", &c.Editor), "Empty uses $VISUAL, then $EDITOR"},
		{"Shell (Ctrl+D)", func() string { return orDefault(c.Shell, a.shellPath()) }, str("Shell", &c.Shell), "Empty uses $SHELL"},
		{"Print command", func() string { return orDefault(c.PrintCommand, "lp / lpr") }, str("Print command", &c.PrintCommand), "Files are appended to this command"},
		{"Compare command", func() string { return orDefault(c.CompareCommand, c.CompareCmd()) }, str("Compare command (%1 and %2 are the files)", &c.CompareCommand), "Used by File > Compare files"},
		{"Favorite tools (Alt+1..0)", func() string { return fmt.Sprintf("%d defined", len(c.UserFuncs)) }, a.editConfig, "Edits the settings file in your editor"},
		{"Favorites (Alt+Up)", func() string { return fmt.Sprintf("%d defined", len(c.Favorites)) }, a.editFavorites, "Enter opens the favorites list"},
	}
	sel := 0
	dirty := false
	pop := a.push(func() { a.drawSetup(items, sel) })
	defer pop()
	for {
		a.redraw()
		switch ev := a.next().(type) {
		case *tcell.EventKey:
			switch ev.Key() {
			case tcell.KeyEscape:
				if dirty && a.yes("Save the settings before leaving?", "") {
					a.saveSetup()
				}
				return
			case tcell.KeyUp:
				sel = (sel + len(items) - 1) % len(items)
			case tcell.KeyDown, tcell.KeyTab:
				sel = (sel + 1) % len(items)
			case tcell.KeyEnter:
				items[sel].change()
				dirty = true
			case tcell.KeyF10:
				a.saveSetup()
				return
			case tcell.KeyRune:
				switch ev.Rune() {
				case ' ':
					items[sel].change()
					dirty = true
				case 's', 'S':
					a.saveSetup()
					return
				}
			}
		case *tcell.EventMouse:
			b := a.mouseClick(ev)
			_, my := a.mousePos(ev)
			if b&tcell.Button2 != 0 {
				return
			}
			if b&tcell.Button1 != 0 {
				if i := my - 3; i >= 0 && i < len(items) {
					if i == sel {
						items[sel].change()
						dirty = true
					}
					sel = i
				}
			}
		}
	}
}

func (a *App) editorCmdDefault() string {
	c := a.cfg.Editor
	a.cfg.Editor = ""
	d := a.editorCmd()
	a.cfg.Editor = c
	return d
}

func (a *App) drawSetup(items []setting, sel int) {
	w, h := a.lay.w, a.lay.h
	t := a.th.Side[0]
	a.fill(0, 0, w, h, ' ', t.Bg)
	a.box(0, 0, w, h-1, t.Border)
	a.centre(1, w-2, 0, " "+AppName+" settings ", t.Title)
	a.text(2, 1, w-4, "Config file: "+clipLeft(a.cfg.File(), w-18), t.Text)
	lw := 30
	for i, it := range items {
		y := 3 + i
		st := t.Text
		if i == sel {
			st = t.Cursor
			a.hline(1, w-2, y, ' ', st)
		}
		a.text(3, y, lw, it.label, st)
		a.text(3+lw, y, w-lw-5, clip(it.value(), w-lw-5), st)
	}
	if sel < len(items) && items[sel].help != "" {
		a.text(3, 4+len(items), w-6, items[sel].help, t.Title)
	}
	a.hline(0, w-1, h-1, ' ', a.th.StatusKey)
	a.text(1, h-1, w-2, "Enter/Space = change   S or F10 = save   Esc = leave settings", a.th.StatusKey)
}

func (a *App) saveSetup() {
	c := a.cfg
	c.LeftSort = string(a.panels[0].Sort)
	c.RightSort = string(a.panels[1].Sort)
	if c.RestoreDirs {
		c.LeftDir, c.RightDir = a.panels[0].realDir(), a.panels[1].realDir()
	} else {
		c.LeftDir, c.RightDir = "", ""
	}
	if err := a.saveConfig(); err != nil {
		a.errorBox("Save setup", err.Error())
		return
	}
	a.flash("Setup saved to " + c.File())
}

// editConfig opens the setup file in the editor and reloads it after.
func (a *App) editConfig() {
	if err := a.saveConfig(); err != nil {
		a.errorBox("Setup", err.Error())
		return
	}
	line := a.editorCmd() + " " + quote(a.cfg.File())
	if err := a.runForeground(a.shellCmd(line), a.cfg.Dir(), false); err != nil {
		a.errorBox("Edit setup", err.Error())
		return
	}
	nc, err := config.Load(a.cfg.File())
	if err != nil {
		a.errorBox("Setup file has an error", err.Error())
		return
	}
	*a.cfg = *nc
	a.applyOptions()
	a.th = NewTheme(a.cfg.Scheme)
	a.relayout()
	a.reload()
}
