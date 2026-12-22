package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

// renameOpts are the settings of the Multi rename dialog.
type renameOpts struct {
	nameMask string
	extMask  string
	find     string
	replace  string
	regex    bool
	caseMode int // 0 unchanged, 1 lower, 2 UPPER, 3 First letter upper
	start    string
	step     string
	digits   string
}

func defaultRename() renameOpts {
	return renameOpts{nameMask: "[N]", extMask: "[E]", start: "1", step: "1", digits: "1"}
}

var caseNames = []string{"Unchanged", "lower case", "UPPER CASE", "First letter upper"}

// renameItem is one row of the plan.
type renameItem struct {
	from, to string // full paths
}

// multiRename is Alt+M (and F2 with several items selected):
// FreeCommander's Multi rename with name and extension masks, search and
// replace, case and a counter.
//
// Masks: [N] name, [N2-5] characters 2 to 5, [N3] from character 3,
// [E] extension, [C] counter, [D] date (yyyymmdd), [T] time (hhmmss),
// [P] parent folder.
// TERM-COMPAT: FreeCommander's shortcut is Ctrl+M, which a terminal
// cannot tell apart from Enter; Kooper File uses Alt+M.
func (a *App) multiRename() {
	sel := a.selection()
	if len(sel) == 0 {
		return
	}
	o := a.mren
	var plan []renameItem
	var planErr string
	compute := func() {
		plan, planErr = nil, ""
		p, err := a.renamePlan(sel, o)
		if err != nil {
			planErr = err.Error()
			return
		}
		plan = p
	}
	compute()
	preview := func(w int) []string {
		if planErr != "" {
			return []string{"! " + planErr}
		}
		var out []string
		half := (w - 3) / 2
		for _, it := range plan {
			mark := " → "
			if it.from == it.to {
				mark = " = "
			}
			out = append(out, pad(clip(filepath.Base(it.from), half), half)+mark+clip(filepath.Base(it.to), half))
		}
		return out
	}
	ok := a.form(fmt.Sprintf("Multi rename (%d items)", len(sel)), []field{
		fText("Name mask:", &o.nameMask),
		fText("Extension mask:", &o.extMask),
		fText("Search for:", &o.find),
		fText("Replace with:", &o.replace),
		fCheck("Regular expression", &o.regex),
		fChoice("Case:", &o.caseMode, caseNames...),
		fText("Counter start:", &o.start),
		fText("Counter step:", &o.step),
		fText("Counter digits:", &o.digits),
		fLabel("[N] name [N2-5] part [E] ext [C] counter [D] date [T] time [P] folder"),
	}, formOpts{ok: "Rename", width: 76, rows: min(len(sel), max(3, a.lay.h-20)), preview: preview,
		changed: compute,
		validate: func() string {
			compute()
			return planErr
		}})
	if !ok {
		return
	}
	a.mren = o
	renamed, errs := a.applyRenames(plan)
	a.pushUndo(undoStep{what: fmt.Sprintf("multi rename of %d items", len(renamed)), rename: true, items: renamed})
	a.reload()
	if len(errs) > 0 {
		a.errorBox("Multi rename", errs...)
		return
	}
	a.flash(fmt.Sprintf("%d items renamed", len(renamed)))
}

// renamePlan works out the new names and checks that they are valid and
// do not collide.
func (a *App) renamePlan(paths []string, o renameOpts) ([]renameItem, error) {
	start, err := strconv.Atoi(strings.TrimSpace(o.start))
	if err != nil {
		return nil, fmt.Errorf("counter start must be a number")
	}
	step, err := strconv.Atoi(strings.TrimSpace(o.step))
	if err != nil {
		return nil, fmt.Errorf("counter step must be a number")
	}
	digits, err := strconv.Atoi(strings.TrimSpace(o.digits))
	if err != nil || digits < 1 || digits > 10 {
		return nil, fmt.Errorf("counter digits must be 1 to 10")
	}
	var re *regexp.Regexp
	if o.find != "" && o.regex {
		if re, err = regexp.Compile(o.find); err != nil {
			return nil, fmt.Errorf("search: %v", err)
		}
	}
	var plan []renameItem
	seen := map[string]string{}
	from := map[string][]string{}
	for _, p := range paths {
		k := strings.ToLower(p)
		from[k] = append(from[k], p)
	}
	// makesWay: what has the new name now is itself being renamed (or is
	// the same file, on a file system that ignores case).
	makesWay := func(to, key string) bool {
		for _, p := range from[key] {
			if fsys.SameItem(p, to) {
				return true
			}
		}
		return false
	}
	for i, p := range paths {
		base := filepath.Base(p)
		name, ext := base, ""
		fi, statErr := os.Stat(p)
		isDir := statErr == nil && fi.IsDir()
		if e := fsys.Ext(base); e != "" && !isDir && !strings.HasPrefix(base, ".") {
			ext = e
			name = strings.TrimSuffix(base, "."+e)
		}
		var mod time.Time
		if statErr == nil {
			mod = fi.ModTime()
		}
		counter := fmt.Sprintf("%0*d", digits, start+i*step)
		parent := filepath.Base(filepath.Dir(p))
		newName := expandMask(o.nameMask, name, ext, counter, mod, parent)
		newExt := expandMask(o.extMask, name, ext, counter, mod, parent)
		full := newName
		if newExt != "" {
			full += "." + newExt
		}
		if o.find != "" {
			if re != nil {
				full = re.ReplaceAllString(full, o.replace)
			} else {
				full = strings.ReplaceAll(full, o.find, o.replace)
			}
		}
		full = applyCase(full, o.caseMode)
		if full == "" || full == "." || full == ".." || strings.ContainsAny(full, `/\`) {
			return nil, fmt.Errorf("%s: %q is not a valid name", base, full)
		}
		to := filepath.Join(filepath.Dir(p), full)
		key := strings.ToLower(to)
		if prev, ok := seen[key]; ok {
			return nil, fmt.Errorf("%s and %s would both become %s", filepath.Base(prev), base, full)
		}
		seen[key] = p
		if to != p && fsys.Exists(to) && !makesWay(to, key) {
			return nil, fmt.Errorf("%s already exists", full)
		}
		plan = append(plan, renameItem{from: p, to: to})
	}
	return plan, nil
}

// maskToken matches [N], [N2-5], [N3], [E], [E1-2], [C], [D], [T], [P].
var maskToken = regexp.MustCompile(`\[([NnEeCcDdTtPp])(\d+)?(?:-(\d+))?\]`)

func expandMask(mask, name, ext, counter string, mod time.Time, parent string) string {
	return maskToken.ReplaceAllStringFunc(mask, func(tok string) string {
		m := maskToken.FindStringSubmatch(tok)
		var src string
		switch unicode.ToUpper(rune(m[1][0])) {
		case 'N':
			src = name
		case 'E':
			src = ext
		case 'C':
			return counter
		case 'D':
			return mod.Format("20060102")
		case 'T':
			return mod.Format("150405")
		case 'P':
			return parent
		}
		if m[2] == "" {
			return src
		}
		r := []rune(src)
		from, _ := strconv.Atoi(m[2])
		to := len(r)
		if m[3] != "" {
			to, _ = strconv.Atoi(m[3])
		}
		from = clampInt(from, 1, len(r)+1)
		to = clampInt(to, from-1, len(r))
		return string(r[from-1 : to])
	})
}

func applyCase(s string, mode int) string {
	switch mode {
	case 1:
		return strings.ToLower(s)
	case 2:
		return strings.ToUpper(s)
	case 3:
		r := []rune(strings.ToLower(s))
		if len(r) > 0 {
			r[0] = unicode.ToUpper(r[0])
		}
		return string(r)
	}
	return s
}

// applyRenames renames in two steps (to temporary names first) so that
// swaps and chains such as a→b, b→c work. It returns the pairs it renamed.
func (a *App) applyRenames(plan []renameItem) ([][2]string, []string) {
	var errs []string
	type step struct{ from, tmp, to string }
	var steps []step
	for i, it := range plan {
		if it.from == it.to {
			continue
		}
		tmp := filepath.Join(filepath.Dir(it.from), fmt.Sprintf(".kf-rename-%d-%d", os.Getpid(), i))
		if err := os.Rename(it.from, tmp); err != nil {
			errs = append(errs, err.Error())
			continue
		}
		steps = append(steps, step{it.from, tmp, it.to})
	}
	var renamed [][2]string
	for _, s := range steps {
		if err := os.Rename(s.tmp, s.to); err != nil {
			errs = append(errs, err.Error())
			_ = os.Rename(s.tmp, s.from) // put it back
			continue
		}
		renamed = append(renamed, [2]string{s.from, s.to})
		a.unmark(s.from)
	}
	if err := a.notes.Move(renamed...); err != nil {
		errs = append(errs, err.Error())
	}
	return renamed, errs
}
