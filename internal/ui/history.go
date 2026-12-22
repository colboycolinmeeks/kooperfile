package ui

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// history is what is remembered between sessions.
type history struct {
	Commands []string            `json:"commands"`
	Inputs   map[string][]string `json:"inputs"`
	Left     []string            `json:"left_folders"`
	Right    []string            `json:"right_folders"`
}

const (
	maxCommands = 100
	maxInputs   = 30
	maxFolders  = 50
)

func (a *App) historyFile() string { return filepath.Join(a.cfg.Dir(), "history.json") }

func readHistory(path string) (h history, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
		return h, err
	}
	return h, json.Unmarshal(data, &h)
}

// loadHistory brings back the history of earlier sessions, before the
// panels open their first folders.
func (a *App) loadHistory() error {
	if !a.cfg.SaveHistory {
		return nil
	}
	h, err := readHistory(a.historyFile())
	if err != nil {
		return err
	}
	a.cmdHist = h.Commands
	for k, v := range h.Inputs {
		a.inputHist[k] = v
	}
	for i, dirs := range [][]string{h.Left, h.Right} {
		a.panels[i].hist = dirs
		a.panels[i].hpos = max(0, len(dirs)-1)
	}
	return nil
}

// saveHistory writes the history. It is called whenever something is added,
// since closing the terminal window ends kf at once. Another kf may have
// written meanwhile, so what is in the file is kept too. Only the user can
// read it: commands may hold passwords.
func (a *App) saveHistory() {
	path := a.historyFile()
	if !a.cfg.SaveHistory {
		_ = os.Remove(path)
		return
	}
	h, _ := readHistory(path) // a damaged file is replaced
	h.Commands = mergeHistory(h.Commands, a.cmdHist, maxCommands)
	h.Left = mergeHistory(h.Left, a.panels[0].hist, maxFolders)
	h.Right = mergeHistory(h.Right, a.panels[1].hist, maxFolders)
	if h.Inputs == nil {
		h.Inputs = map[string][]string{}
	}
	for k, v := range a.inputHist {
		h.Inputs[k] = mergeHistory(h.Inputs[k], v, maxInputs)
	}
	if err := writeHistory(path, h); err != nil {
		a.flash("History not saved: " + err.Error())
	}
}

func writeHistory(path string, h history) error {
	data, err := json.MarshalIndent(h, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "history-*.tmp") // mode 0600
	if err != nil {
		return err
	}
	_, err = f.Write(append(data, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// mergeHistory puts the entries of now after those of old. Each is kept
// once, where it was used last, and at most limit in all.
func mergeHistory(old, now []string, limit int) []string {
	all := append(append([]string{}, old...), now...)
	last := map[string]int{}
	for i, s := range all {
		last[s] = i
	}
	out := []string{}
	for i, s := range all {
		if last[s] == i {
			out = append(out, s)
		}
	}
	return out[max(0, len(out)-limit):]
}

// clearHistory is Tools > Clear history.
func (a *App) clearHistory() {
	if !a.confirm("Forget all commands, folders and searches?", "") {
		return
	}
	a.cmdHist = nil
	a.inputHist = map[string][]string{}
	for _, p := range a.panels {
		p.hist, p.hpos = []string{p.Dir}, 0
	}
	if err := os.Remove(a.historyFile()); err != nil && !errors.Is(err, os.ErrNotExist) {
		a.errorBox("Clear history", err.Error())
		return
	}
	a.flash("History cleared")
}
