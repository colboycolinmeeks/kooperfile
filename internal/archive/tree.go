package archive

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Clean turns a member name into a plain relative path: "./a//b/" becomes
// "a/b", and "" stands for the archive itself. It reports false for a name
// that would lead outside the folder it is unpacked to.
func Clean(name string) (string, bool) {
	c := path.Clean(strings.TrimLeft(name, "/"))
	if c == "." {
		return "", true
	}
	return c, filepath.IsLocal(filepath.FromSlash(c))
}

// Node is a file or folder of a Tree.
type Node struct {
	Item          // Name is the last element of Path
	Path string   // cleaned path within the archive, "" for the root
	Raw  []string // the names it has in the archive; none for a folder that is only implied
	Kids []*Node
}

// Tree shows the members of an archive as files and folders. It does not
// change once made, so goroutines can share it.
type Tree struct {
	nodes  map[string]*Node
	Unsafe int // members left out because of their names
}

// NewTree arranges the items of an archive.
func NewTree(items []Item) *Tree {
	t := &Tree{nodes: map[string]*Node{"": {Item: Item{IsDir: true}}}}
	for _, it := range items {
		c, ok := Clean(it.Name)
		if !ok {
			t.Unsafe++
			continue
		}
		if c == "" {
			continue
		}
		n := t.make(c)
		n.Raw = append(n.Raw, it.Name)
		dir := n.IsDir && len(n.Kids) > 0
		name := n.Name
		n.Item = it // of two members with one name the last counts
		n.Name = name
		n.IsDir = it.IsDir || dir
	}
	return t
}

// make returns the node at c, adding it and the folders above it.
func (t *Tree) make(c string) *Node {
	if n := t.nodes[c]; n != nil {
		return n
	}
	up := t.nodes[""]
	for i := 0; i <= len(c); i++ {
		if i < len(c) && c[i] != '/' {
			continue
		}
		n := t.nodes[c[:i]]
		if n == nil {
			n = &Node{Item: Item{Name: path.Base(c[:i]), IsDir: i < len(c)}, Path: c[:i]}
			t.nodes[c[:i]] = n
			up.Kids = append(up.Kids, n)
			up.IsDir = true
		}
		up = n
	}
	return up
}

// Get returns the file or folder at a cleaned path, or nil.
func (t *Tree) Get(p string) *Node { return t.nodes[p] }

// Walk calls fn for n and everything in it.
func (n *Node) Walk(fn func(*Node)) {
	fn(n)
	for _, k := range n.Kids {
		k.Walk(fn)
	}
}

// Sum counts the files in n and their unpacked bytes.
func (n *Node) Sum() (files int, bytes int64) {
	n.Walk(func(k *Node) {
		if !k.IsDir {
			files++
			bytes += k.Size
		}
	})
	return
}

// fits checks that srcs can go into the archive: no two of the same name,
// and no file where the archive has a folder or the other way round.
func (t *Tree) fits(srcs []Source) error {
	seen := map[string]bool{}
	for _, s := range srcs {
		c, ok := Clean(s.Name)
		if !ok || c == "" {
			return fmt.Errorf("%q is not a valid name in an archive", s.Name)
		}
		if seen[c] {
			return fmt.Errorf("two of the files would be called %s in the archive", c)
		}
		seen[c] = true
		if n := t.Get(c); n != nil && n.IsDir != strings.HasSuffix(s.Name, "/") {
			return fmt.Errorf("%s is a file in one place and a folder in the other", c)
		}
		for d := path.Dir(c); d != "."; d = path.Dir(d) {
			if n := t.Get(d); n != nil && !n.IsDir {
				return fmt.Errorf("%s is a file in the archive, not a folder", d)
			}
		}
	}
	return nil
}

// Add puts srcs into an existing archive, replacing members of the same
// names. m reports the bytes packed and can cancel, which leaves the archive
// as it was.
func Add(arc string, srcs []Source, m Monitor) error {
	k := Detect(arc)
	if !k.Writable() {
		return fmt.Errorf("cannot modify %s archives", strings.TrimPrefix(k.Ext(), "."))
	}
	items, err := ListUntil(arc, m.Cancel)
	if err != nil {
		return err
	}
	if err := NewTree(items).fits(srcs); err != nil {
		return err
	}
	_, err = rewrite(arc, arc, k, replacing(srcs), srcs, m)
	return err
}

// replacing returns a test for the members that srcs take the place of.
func replacing(srcs []Source) func(string) bool {
	names := map[string]bool{}
	for _, s := range srcs {
		if c, ok := Clean(s.Name); ok {
			names[c] = true
		}
	}
	return func(raw string) bool {
		c, ok := Clean(raw)
		return ok && names[c]
	}
}

// ArchivePath splits a path that leads into an archive, such as
// /home/me/a.zip/docs, into the archive and the cleaned path within it. ok
// is false for any other path.
func ArchivePath(p string) (arc, inner string, ok bool) {
	for d := p; ; d = filepath.Dir(d) {
		if fi, err := os.Stat(d); err == nil {
			if !fi.Mode().IsRegular() || !Detect(d).IsArchive() {
				return "", "", false
			}
			rel, err := filepath.Rel(d, p)
			if err != nil {
				return "", "", false
			}
			inner, ok = Clean(filepath.ToSlash(rel))
			return d, inner, ok
		}
		if filepath.Dir(d) == d {
			return "", "", false
		}
	}
}
