package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/gdamore/tcell/v2"

	"github.com/colboycolinmeeks/kooperfile/internal/config"
)

// commandLine is Ctrl+Space (Tools > Run): FreeCommander's command line.
// Up/Down recall earlier commands, Ctrl+J (or Ctrl+Enter where the
// terminal sends it) inserts the name under the cursor, Ctrl+O its full
// path, Ctrl+Space the folder. "cd folder" changes the active panel.
// TERM-COMPAT: FreeCommander's Ctrl+P (insert path) is Ctrl+O here.
func (a *App) commandLine() {
	p := a.cur()
	insert := func(e *editLine, s string) {
		if e.pos > 0 && e.buf[e.pos-1] != ' ' {
			s = " " + s
		}
		e.insert(s + " ")
	}
	line, ok := a.input(clipLeft(p.Dir, a.lay.w-4)+">", "", inputOpts{
		history:  a.cmdHist,
		complete: func(s string) []string { return a.completeWord(s) },
		keys: func(ev *tcell.EventKey, e *editLine) bool {
			path, en, ok := a.target()
			key := ev.Key()
			if key == tcell.KeyEnter && ev.Modifiers()&tcell.ModCtrl != 0 {
				key = tcell.KeyCtrlJ // Ctrl+Enter, where the terminal sends it
			}
			switch key {
			case tcell.KeyCtrlJ:
				if ok {
					insert(e, quote(en.Name))
				}
			case tcell.KeyCtrlO:
				if ok {
					insert(e, quote(path))
				}
			case tcell.KeyCtrlSpace:
				insert(e, quote(p.Dir))
			default:
				return false
			}
			return true
		},
	})
	if !ok || line == "" {
		return
	}
	a.cmdHist = append(a.cmdHist, line)
	if len(a.cmdHist) > 100 {
		a.cmdHist = a.cmdHist[1:]
	}
	if f := strings.Fields(line); len(f) > 0 && (f[0] == "cd" || f[0] == "chdir") {
		dir := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, f[0]), " "))
		dir = strings.Trim(dir, `"'`)
		if dir == "" {
			dir = "~"
		}
		a.chdir(a.hook, a.absFrom(dir))
		return
	}
	if err := a.runForeground(a.shellCmd(line), p.Dir, true); err != nil {
		a.flash(err.Error())
	}
}

// completeWord completes the last word of a command line as a path.
func (a *App) completeWord(s string) []string {
	i := wordStart(s)
	var out []string
	for _, c := range completePath(a.cur().Dir, s[i:], false) {
		out = append(out, s[:i]+c)
	}
	return out
}

// shell is Ctrl+D: the user's shell in the active folder.
// WIN-COMPAT: FreeCommander opens a DOS box (cmd.exe); Kooper File runs
// $SHELL (cmd.exe on Windows) in the same terminal.
func (a *App) shell() {
	err := a.runForegroundMsg(execCommand(a.shellPath()), a.cur().Dir, false,
		"(( )) "+AppName+" shelled - type exit to return.")
	if err != nil {
		a.flash(err.Error())
	}
}

// about is Help > About.
func (a *App) about() {
	a.info("About "+AppName,
		AppName+" "+Version+" - a two-panel file manager for the terminal.",
		"",
		"The screen follows Stereo Shell 4.10 (1993) for DOS;",
		"the commands, menus and keys follow FreeCommander XE.",
		"",
		fmt.Sprintf("Built with %s for %s/%s.", runtime.Version(), runtime.GOOS, runtime.GOARCH),
		"Settings: "+a.cfg.File())
}

// backupSettings is Tools > Backup all settings: the settings and the
// comments, copied to a folder.
func (a *App) backupSettings() {
	home, _ := os.UserHomeDir()
	dir, ok := a.input("Back up the settings to folder:", filepath.Join(home, "kf-settings-backup"),
		inputOpts{complete: pathComplete(a.cur().Dir, true)})
	if !ok || dir == "" {
		return
	}
	dir = a.absFrom(dir)
	if err := a.cfg.Save(); err != nil {
		a.errorBox("Backup", err.Error())
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		a.errorBox("Backup", err.Error())
		return
	}
	n := 0
	for _, f := range []string{a.cfg.File(), filepath.Join(a.cfg.Dir(), "comments.json")} {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(f)), data, 0o600); err != nil {
			a.errorBox("Backup", err.Error())
			return
		}
		n++
	}
	a.reload()
	a.flash(fmt.Sprintf("%d settings files backed up to %s", n, dir))
}

// restoreSettings is Tools > Restore all settings.
func (a *App) restoreSettings() {
	home, _ := os.UserHomeDir()
	dir, ok := a.input("Restore the settings from folder:", filepath.Join(home, "kf-settings-backup"),
		inputOpts{complete: pathComplete(a.cur().Dir, true)})
	if !ok || dir == "" {
		return
	}
	dir = a.absFrom(dir)
	nc, err := config.Load(filepath.Join(dir, filepath.Base(a.cfg.File())))
	if err != nil {
		a.errorBox("Restore", err.Error())
		return
	}
	if !a.yes("Replace the current settings with the backup? [Y]/n", dir) {
		return
	}
	path := a.cfg.File()
	*a.cfg = *nc
	a.cfg.SetPath(path)
	if err := a.cfg.Save(); err != nil {
		a.errorBox("Restore", err.Error())
		return
	}
	if data, err := os.ReadFile(filepath.Join(dir, "comments.json")); err == nil {
		_ = os.WriteFile(filepath.Join(a.cfg.Dir(), "comments.json"), data, 0o600)
	}
	a.th = NewTheme(a.cfg.Scheme)
	a.relayout()
	a.reload()
	a.flash("Settings restored; restart to reload the comments")
}
