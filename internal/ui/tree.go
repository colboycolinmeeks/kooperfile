package ui

import (
	"github.com/colboycolinmeeks/kooperfile/internal/fsys"

	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/gdamore/tcell/v2"
)

// treeNode is one directory in the tree display.
type treeNode struct {
	path   string
	name   string
	parent *treeNode
	kids   []*treeNode
	loaded bool
	open   bool
	last   bool // last child of its parent (for drawing └─)
}

func (n *treeNode) load(showHidden bool) {
	if n.loaded {
		return
	}
	n.loaded = true
	des, err := os.ReadDir(n.path)
	if err != nil {
		return
	}
	for _, de := range des {
		name := de.Name()
		if !showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		p := filepath.Join(n.path, name)
		if !de.IsDir() {
			// Follow symlinks to directories, but do not descend into them
			// automatically (they may loop).
			if de.Type()&os.ModeSymlink == 0 {
				continue
			}
			if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
				continue
			}
		}
		n.kids = append(n.kids, &treeNode{path: p, name: name, parent: n})
	}
	sort.Slice(n.kids, func(i, j int) bool { return lessFoldStr(n.kids[i].name, n.kids[j].name) })
	for i, k := range n.kids {
		k.last = i == len(n.kids)-1
	}
}

func lessFoldStr(a, b string) bool { return fsys.CompareNames(a, b) < 0 }

// flatten lists the visible nodes in display order.
func flatten(n *treeNode, out []*treeNode) []*treeNode {
	out = append(out, n)
	if n.open {
		for _, k := range n.kids {
			out = flatten(k, out)
		}
	}
	return out
}

// tree shows the directory tree of the hooked side's volume (Space in the
// centre window, or Alt-T there). Enter changes to the chosen directory.
// The tree is read lazily as branches are opened, because a modern disk is
// far too big to scan the way StS scanned a floppy or a 40 MB drive.
func (a *App) tree() {
	p := a.cur()
	rootPath := p.Vol.Mount
	if rootPath == "" || !strings.HasPrefix(p.Dir, rootPath) {
		rootPath = filepath.VolumeName(p.Dir) + string(filepath.Separator)
	}
	root := &treeNode{path: rootPath, name: rootPath, last: true}
	hidden := a.cfg.ShowHidden

	// Open the branches leading to the current directory.
	sel := root
	root.load(hidden)
	root.open = true
	if rel, err := filepath.Rel(rootPath, p.Dir); err == nil && rel != "." {
		n := root
		for _, part := range strings.Split(rel, string(filepath.Separator)) {
			n.load(hidden)
			n.open = true
			var next *treeNode
			for _, k := range n.kids {
				if k.name == part {
					next = k
				}
			}
			if next == nil {
				break
			}
			n = next
		}
		sel = n
	}

	var vis []*treeNode
	cur, top := 0, 0
	refresh := func() {
		vis = flatten(root, vis[:0])
		for i, n := range vis {
			if n == sel {
				cur = i
			}
		}
	}
	refresh()

	t := a.th.Side[a.hook]
	rows := a.lay.h - 4
	pop := a.push(func() {
		w, h := a.lay.w, a.lay.h
		a.fill(0, 0, w, h-2, ' ', t.Bg)
		a.box(0, 0, w, h-2, t.Border)
		a.centre(1, w-2, 0, " Directory tree of "+rootPath+" ", t.Title)
		a.centre(1, w-2, h-3, " Enter = change dir   → open   ← close   Esc = cancel ", t.Title)
		top = scroll(cur, top, rows)
		for i := 0; i < rows && top+i < len(vis); i++ {
			n := vis[top+i]
			st := t.Text
			if top+i == cur {
				st = t.Cursor
			}
			a.text(2, 1+i, w-4, treePrefix(n)+n.name+openMark(n), st)
		}
	})
	defer pop()

	var findBuf string
	var findAt time.Time
	for {
		a.redraw()
		sel = vis[cur]
		switch ev := a.next().(type) {
		case *tcell.EventKey:
			switch ev.Key() {
			case tcell.KeyEscape:
				return
			case tcell.KeyEnter:
				a.chdir(a.hook, sel.path)
				a.foc = focusDirs
				return
			case tcell.KeyUp:
				cur--
			case tcell.KeyDown:
				cur++
			case tcell.KeyPgUp:
				cur -= rows - 1
			case tcell.KeyPgDn:
				cur += rows - 1
			case tcell.KeyHome:
				cur = 0
			case tcell.KeyEnd:
				cur = len(vis) - 1
			case tcell.KeyRight:
				sel.load(hidden)
				if sel.open && len(sel.kids) > 0 {
					cur++
				}
				sel.open = true
				refresh()
			case tcell.KeyLeft:
				if sel.open && sel.parent != nil {
					sel.open = false
				} else if sel.parent != nil {
					sel = sel.parent
				}
				refresh()
			case tcell.KeyRune:
				r := ev.Rune()
				switch r {
				case '+':
					sel.load(hidden)
					sel.open = true
					refresh()
				case '-':
					sel.open = false
					refresh()
				default:
					if !unicode.IsPrint(r) {
						break
					}
					if time.Since(findAt) > time.Second {
						findBuf = ""
					}
					findAt = time.Now()
					findBuf += strings.ToLower(string(r))
					start := cur + 1
					if len(findBuf) > 1 {
						start = cur
					}
					for i := 0; i < len(vis); i++ {
						j := (start + i) % len(vis)
						if strings.HasPrefix(strings.ToLower(vis[j].name), findBuf) {
							cur = j
							break
						}
					}
				}
			}
		case *tcell.EventMouse:
			switch ev.Buttons() {
			case tcell.WheelUp:
				cur--
			case tcell.WheelDown:
				cur++
			default:
				b := a.mouseClick(ev)
				_, my := a.mousePos(ev)
				if b&tcell.Button2 != 0 {
					return
				}
				if b&tcell.Button1 != 0 && my >= 1 && my <= rows {
					i := top + my - 1
					if i < len(vis) {
						if i == cur {
							a.chdir(a.hook, vis[i].path)
							a.foc = focusDirs
							return
						}
						cur = i
					}
				}
			}
		}
		cur = clampInt(cur, 0, len(vis)-1)
	}
}

func openMark(n *treeNode) string {
	if !n.open && (!n.loaded || len(n.kids) > 0) && n.parent != nil {
		return " +"
	}
	return ""
}

// treePrefix draws the │ ├─ └─ guides in front of a node.
func treePrefix(n *treeNode) string {
	if n.parent == nil {
		return ""
	}
	var parts []string
	for p := n.parent; p != nil && p.parent != nil; p = p.parent {
		if p.last {
			parts = append(parts, "   ")
		} else {
			parts = append(parts, "│  ")
		}
	}
	var b strings.Builder
	for i := len(parts) - 1; i >= 0; i-- {
		b.WriteString(parts[i])
	}
	if n.last {
		b.WriteString("└─ ")
	} else {
		b.WriteString("├─ ")
	}
	return b.String()
}
