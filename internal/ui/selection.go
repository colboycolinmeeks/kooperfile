package ui

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

// mark sets or clears the selection mark of a listed name.
func (p *Panel) mark(name string, on bool) {
	if name == ".." {
		return
	}
	if on {
		p.Marked[name] = true
	} else {
		delete(p.Marked, name)
	}
}

// eachItem calls fn for every listed file and, with dirs, every folder.
func (p *Panel) eachItem(dirs bool, fn func(e fsys.Entry)) {
	for _, f := range p.Files {
		fn(f)
	}
	if dirs {
		for _, d := range p.Dirs {
			if d.Name != ".." {
				fn(d)
			}
		}
	}
}

// toggleMark is Ins / Space: (un)mark the item under the cursor and move
// down. Space on a folder also works out its size, as in FreeCommander.
func (a *App) toggleMark(size bool) {
	p := a.cur()
	var name string
	if a.foc == focusDirs {
		d, ok := p.curDir()
		if !ok || d.Name == ".." {
			a.moveCursor(1)
			return
		}
		name = d.Name
		if size && !p.Marked[name] {
			a.sizeOf([]string{p.path(name)})
		}
	} else {
		f, ok := p.curFile()
		if !ok {
			return
		}
		name = f.Name
	}
	p.mark(name, !p.Marked[name])
	a.moveCursor(1)
}

// selectAll is Ctrl+A (files and folders) and Select all files.
func (a *App) selectAll(dirs bool) {
	p := a.cur()
	p.eachItem(dirs, func(e fsys.Entry) { p.mark(e.Name, true) })
}

func (a *App) unselectAll() { a.cur().Marked = map[string]bool{} }

// invertSelection is '*'.
func (a *App) invertSelection(dirs bool) {
	p := a.cur()
	p.eachItem(dirs, func(e fsys.Entry) { p.mark(e.Name, !p.Marked[e.Name]) })
}

// selectGroup is '+' (select) and '-' (unselect): FreeCommander's
// "Select group" with a mask such as *.txt;*.doc or ~*.bak.
func (a *App) selectGroup(sel bool) {
	title := "Select group"
	if !sel {
		title = "Unselect group"
	}
	mask := "*.*"
	if h := a.inputHist["group"]; len(h) > 0 {
		mask = h[len(h)-1]
	}
	dirs := false
	var pat fsys.Pattern
	if !a.form(title, []field{
		fText("Mask:", &mask),
		fCheck("Folders too", &dirs),
		fLabel("*.txt;*.doc = either   ~*.bak = all but   re:^a.*z$ = regular expression"),
	}, formOpts{validate: func() string {
		var err error
		if pat, err = fsys.ParsePattern(mask, false); err != nil {
			return err.Error()
		}
		return ""
	}}) {
		return
	}
	a.remember("group", mask)
	p := a.cur()
	n := 0
	p.eachItem(dirs, func(e fsys.Entry) {
		if pat.Match(filepath.Base(e.Name)) {
			p.mark(e.Name, sel)
			n++
		}
	})
	a.flash(fmt.Sprintf("%d items match %s", n, mask))
}

// selectSameExt is Alt+'+' / Alt+'-'.
func (a *App) selectSameExt(sel bool) {
	_, e, ok := a.target()
	if !ok {
		return
	}
	ext := strings.ToLower(e.Ext())
	p := a.cur()
	p.eachItem(false, func(f fsys.Entry) {
		if strings.ToLower(f.Ext()) == ext {
			p.mark(f.Name, sel)
		}
	})
}

// selectSameName selects the files with the same name, any extension.
func (a *App) selectSameName(sel bool) {
	_, e, ok := a.target()
	if !ok {
		return
	}
	base := strings.ToLower(filepath.Base(e.Base()))
	p := a.cur()
	p.eachItem(false, func(f fsys.Entry) {
		if strings.ToLower(filepath.Base(f.Base())) == base {
			p.mark(f.Name, sel)
		}
	})
}

// filterSameExt shows only the files with the extension of the one under
// the cursor (Edit > Filter files with same extension).
func (a *App) filterSameExt() {
	_, e, ok := a.target()
	if !ok || e.IsDir {
		return
	}
	mask := "*." + e.Ext()
	if e.Ext() == "" {
		mask = "~*.*"
	}
	a.setQuick(mask)
}

// selectSameInOther selects in the other panel the names selected here.
func (a *App) selectSameInOther() {
	p, o := a.cur(), a.other()
	n := 0
	o.eachItem(true, func(e fsys.Entry) {
		if p.Marked[e.Name] {
			o.mark(e.Name, true)
			n++
		}
	})
	a.flash(fmt.Sprintf("%d items selected in the other panel", n))
}

// selectSameBoth selects the files that are in both panels.
func (a *App) selectSameBoth() {
	p, o := a.cur(), a.other()
	n := 0
	for _, f := range p.Files {
		if _, ok := o.entry(f.Name); ok {
			p.mark(f.Name, true)
			o.mark(f.Name, true)
			n++
		}
	}
	a.flash(fmt.Sprintf("%d files are in both panels", n))
}

func (a *App) saveSelection() {
	p := a.cur()
	p.saved = nil
	for n := range p.Marked {
		p.saved = append(p.saved, n)
	}
	a.flash(fmt.Sprintf("%d selected names saved", len(p.saved)))
}

func (a *App) restoreSelection() {
	p := a.cur()
	for _, n := range p.saved {
		if _, ok := p.entry(n); ok {
			p.mark(n, true)
		}
	}
}

// saveSelectionFile writes the selected names to a file, one per line.
func (a *App) saveSelectionFile() {
	p := a.cur()
	names := []string{}
	for _, path := range p.markedPaths() {
		names = append(names, filepath.Base(path))
	}
	if len(names) == 0 {
		a.flash("Nothing is selected")
		return
	}
	file, ok := a.input("Save the selection to file:", filepath.Join(a.cfg.Dir(), "selection.txt"), inputOpts{title: "Save selection", complete: pathComplete(p.Dir, false)})
	if !ok || file == "" {
		return
	}
	if !a.replaceOK(a.absFrom(file)) {
		return
	}
	if err := os.WriteFile(a.absFrom(file), []byte(strings.Join(names, "\n")+"\n"), 0o644); err != nil {
		a.errorBox("Save selection", err.Error())
		return
	}
	a.flash(fmt.Sprintf("%d names saved to %s", len(names), file))
}

// loadSelectionFile selects the names listed in a file.
func (a *App) loadSelectionFile() {
	p := a.cur()
	file, ok := a.input("Load the selection from file:", filepath.Join(a.cfg.Dir(), "selection.txt"), inputOpts{title: "Load selection", complete: pathComplete(p.Dir, false)})
	if !ok || file == "" {
		return
	}
	f, err := fsys.OpenRegular(a.absFrom(file))
	if err != nil {
		a.errorBox("Load selection", err.Error())
		return
	}
	defer f.Close()
	n := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		name := filepath.Base(strings.TrimSpace(sc.Text()))
		if _, ok := p.entry(name); ok {
			p.mark(name, true)
			n++
		}
	}
	a.flash(fmt.Sprintf("%d items selected", n))
}

// ---------------------------------------------------------------- clipboard text

const (
	clipPaths = iota
	clipNames
	clipDir
)

// copyText is Alt+Ins (full paths), Shift+Alt+Ins (names) and
// Ctrl+Alt+Ins (the folder).
func (a *App) copyText(kind int) {
	var lines []string
	switch kind {
	case clipDir:
		lines = []string{a.cur().Dir}
	case clipNames:
		for _, p := range a.selection() {
			lines = append(lines, filepath.Base(p))
		}
	default:
		lines = a.selection()
	}
	if len(lines) == 0 {
		return
	}
	if err := a.setClipboard(strings.Join(lines, "\n")); err != nil {
		a.errorBox("Clipboard", err.Error())
		return
	}
	if len(lines) == 1 {
		a.flash("Copied: " + lines[0])
	} else {
		a.flash(fmt.Sprintf("%d lines copied to the clipboard", len(lines)))
	}
}

// clipboardTools may be turned off (by tests) to use only OSC 52.
var clipboardTools = true

// setClipboard puts text on the system clipboard: through the desktop's
// own tool when there is one, otherwise with the terminal's OSC 52
// sequence (which works over ssh in most terminals).
func (a *App) setClipboard(text string) error {
	var tools [][]string
	switch runtime.GOOS {
	case "darwin":
		tools = [][]string{{"pbcopy"}}
	case "windows":
		tools = [][]string{{"clip"}}
	default:
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			tools = append(tools, []string{"wl-copy"})
		}
		if os.Getenv("DISPLAY") != "" {
			tools = append(tools, []string{"xclip", "-selection", "clipboard"}, []string{"xsel", "-b", "-i"})
		}
	}
	if clipboardTools && a.running && os.Getenv("SSH_TTY") == "" {
		for _, t := range tools {
			if _, err := exec.LookPath(t[0]); err != nil {
				continue
			}
			cmd := exec.Command(t[0], t[1:]...)
			cmd.Stdin = strings.NewReader(text)
			if err := cmd.Run(); err == nil {
				return nil
			}
		}
	}
	a.scr.SetClipboard([]byte(text))
	return nil
}
