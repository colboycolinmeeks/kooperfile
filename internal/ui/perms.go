package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

var permNames = []string{"---", "--x", "-w-", "-wx", "r--", "r-x", "rw-", "rwx"}

// permissions is Alt+P: the Unix permissions of the selection. The first
// field takes a number or changes, as chmod does; the fields under it say
// the same in words, and each follows the other.
func (a *App) permissions() {
	sel := a.selection()
	if len(sel) == 0 {
		return
	}
	var old uint32
	multi := len(sel) > 1
	folders := false
	for _, p := range sel {
		fi, err := os.Stat(p)
		if err != nil {
			a.errorBox("Permissions", err.Error())
			return
		}
		old = fsys.UnixMode(fi.Mode())
		folders = folders || fi.IsDir()
	}
	text := ""
	var who [3]int     // index in opts of owner, group, others
	var special [3]int // set user ID, set group ID, sticky; -1 = leave
	opts := permNames
	if multi {
		opts = append([]string{"(unchanged)"}, permNames...)
	}
	show := func(u uint32, known bool) { // sets the fields from bits
		for i := range who {
			who[i], special[i] = 0, -1
			if known {
				who[i] = int(u>>(6-3*i)&7) + boolInt(multi)
				special[i] = int(u >> (11 - i) & 1)
			}
		}
	}
	show(old, !multi)
	if !multi {
		text = fmt.Sprintf("%04o", old)
	}
	sub, keepX := false, true
	fields := []field{
		fText("Permissions:", &text),
		fChoice("Owner:", &who[0], opts...),
		fChoice("Group:", &who[1], opts...),
		fChoice("Others:", &who[2], opts...),
		fTri("Set user ID", &special[0]),
		fTri("Set group ID", &special[1]),
		fTri("Sticky (only owners delete in the folder)", &special[2]),
		fCheck("Include subfolders", &sub),
		fCheck("Folders that can be read can be opened too (x)", &keepX),
	}
	for i := 4; i < 7; i++ {
		fields[i].binary = !multi
	}
	fields[7].off = !folders
	var change fsys.PermChange
	parse := func() (err error) {
		change, err = fsys.ParsePerms(text)
		return err
	}
	last := text
	changed := func() {
		if text != last { // typed: the other fields follow
			last = text
			if parse() == nil {
				number := text[0] >= '0' && text[0] <= '9'
				show(change(old, folders), !multi || number)
			}
			return
		}
		if multi {
			var parts []string
			for i, w := range "ugo" {
				if who[i] > 0 {
					parts = append(parts, string(w)+"="+strings.ReplaceAll(permNames[who[i]-1], "-", ""))
				}
			}
			for i, s := range []string{"u%ss", "g%ss", "%st"} {
				if special[i] >= 0 {
					parts = append(parts, fmt.Sprintf(s, []string{"-", "+"}[special[i]]))
				}
			}
			text = strings.Join(parts, ",")
		} else {
			var u uint32
			for i := range who {
				u |= uint32(who[i])<<(6-3*i) | uint32(max(special[i], 0))<<(11-i)
			}
			text = fmt.Sprintf("%04o", u)
		}
		last = text
		fields[0].ed.set(text)
	}
	preview := func(int) []string {
		if err := parse(); err != nil {
			return []string{"e.g. 644, 755, u+x, go-w, a=rX"}
		}
		if multi {
			return []string{fmt.Sprintf("%d items selected", len(sel))}
		}
		return []string{fsys.PermString(old) + " → " + fsys.PermString(change(old, folders))}
	}
	if !a.form("Permissions of "+clip(filepath.Base(sel[0]), 30)+map[bool]string{true: " ..."}[multi], fields,
		formOpts{width: 62, changed: changed, preview: preview, rows: 1, validate: func() string {
			if err := parse(); err != nil {
				return err.Error()
			}
			return ""
		}}) {
		return
	}
	apply := change
	if sub && keepX {
		apply = func(old uint32, dir bool) uint32 {
			u := change(old, dir)
			if dir {
				u |= u & 0o444 >> 2
			}
			return u
		}
	}
	n := 0
	var errs []string
	err := a.runTask("Permissions", func(t *task) error {
		step := t.step(len(sel))
		for i, p := range sel {
			if !step(i, p) {
				return fsys.ErrCanceled
			}
			k, kerrs := fsys.ChangePerms(p, apply, sub, t.Canceled)
			n += k
			for _, e := range kerrs {
				if errors.Is(e, fsys.ErrCanceled) {
					return e
				}
				errs = append(errs, e.Error())
			}
		}
		return nil
	})
	a.reload()
	switch {
	case len(errs) > 0:
		a.errorBox("Permissions", errs...)
	case err != nil:
		a.flash(fmt.Sprintf("Canceled: %d items changed", n))
	default:
		a.flash(fmt.Sprintf("Permissions of %d items changed", n))
	}
}
