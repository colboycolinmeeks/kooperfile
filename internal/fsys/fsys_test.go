package fsys

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadDirSplitsAndHides(t *testing.T) {
	d := t.TempDir()
	write(t, filepath.Join(d, "b.txt"), "x")
	write(t, filepath.Join(d, ".hidden"), "x")
	write(t, filepath.Join(d, "sub", "f"), "x")
	l, err := ReadDir(d, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Files) != 1 || l.Files[0].Name != "b.txt" {
		t.Errorf("files = %+v", l.Files)
	}
	if len(l.Dirs) != 2 || l.Dirs[0].Name != ".." || l.Dirs[1].Name != "sub" {
		t.Errorf("dirs = %+v", l.Dirs)
	}
	l, _ = ReadDir(d, true)
	if len(l.Files) != 2 {
		t.Errorf("hidden file not listed: %+v", l.Files)
	}
}

func TestSortModes(t *testing.T) {
	now := time.Now()
	es := []Entry{
		{Name: "b.txt", Size: 1, ModTime: now},
		{Name: "a.zip", Size: 3, ModTime: now.Add(-time.Hour)},
		{Name: "c.doc", Size: 2, ModTime: now.Add(time.Hour)},
	}
	names := func() string {
		s := ""
		for _, e := range es {
			s += e.Name + " "
		}
		return s
	}
	for _, c := range []struct {
		m    SortMode
		rev  bool
		want string
	}{
		{SortName, false, "a.zip b.txt c.doc "},
		{SortExt, false, "c.doc b.txt a.zip "},
		{SortSize, false, "a.zip c.doc b.txt "},
		{SortDate, false, "c.doc b.txt a.zip "},
		{SortName, true, "c.doc b.txt a.zip "},
	} {
		Sort(es, c.m, c.rev)
		if got := names(); got != c.want {
			t.Errorf("%s rev=%v: %s, want %s", c.m, c.rev, got, c.want)
		}
	}
}

func TestCopyRenameRemove(t *testing.T) {
	d := t.TempDir()
	src := filepath.Join(d, "src")
	write(t, filepath.Join(src, "a.txt"), "hello")
	write(t, filepath.Join(src, "deep", "b.txt"), "world")
	if err := Copy(src, filepath.Join(d, "copy"), nil, nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(d, "copy", "deep", "b.txt")); string(b) != "world" {
		t.Errorf("tree copy failed: %q", b)
	}
	if err := Copy(src, filepath.Join(src, "inner"), nil, nil); err == nil {
		t.Error("copying a directory into itself should fail")
	}
	if err := os.Rename(filepath.Join(d, "copy"), filepath.Join(d, "moved")); err != nil {
		t.Fatal(err)
	}
	if _, err := Rename(filepath.Join(d, "moved", "a.txt"), "z.txt"); err != nil || !Exists(filepath.Join(d, "moved", "z.txt")) {
		t.Errorf("rename failed: %v", err)
	}
	if _, err := Rename(filepath.Join(d, "moved", "z.txt"), "../x"); err == nil {
		t.Error("rename with a path separator should fail")
	}
	if err := Remove(filepath.Join(d, "moved"), nil); err != nil || Exists(filepath.Join(d, "moved")) {
		t.Errorf("remove failed: %v", err)
	}
}

func TestExt(t *testing.T) {
	for in, want := range map[string]string{"a.txt": "txt", ".profile": "", "noext": "", "x.tar.gz": "gz", "dot.": ""} {
		if got := Ext(in); got != want {
			t.Errorf("Ext(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestVolumeInfo(t *testing.T) {
	v := VolumeInfo(t.TempDir())
	if v.Mount == "" || v.Label == "" || v.Total == 0 {
		t.Errorf("volume = %+v", v)
	}
	if len(Places()) == 0 {
		t.Error("no places")
	}
}

func TestNaturalNameOrder(t *testing.T) {
	names := []string{"file10.txt", "File2.txt", "file1.txt", "a-b.txt", "a.txt", "B.txt", "b.TXT", "img007.png", "img7.png", "img08.png", "readme", "Readme.md"}
	var es []Entry
	for _, n := range names {
		es = append(es, Entry{Name: n})
	}
	Sort(es, SortName, false)
	var got []string
	for _, e := range es {
		got = append(got, e.Name)
	}
	want := []string{"a.txt", "a-b.txt", "B.txt", "b.TXT", "file1.txt", "File2.txt", "file10.txt", "img7.png", "img007.png", "img08.png", "readme", "Readme.md"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("name order:\n got %v\nwant %v", got, want)
	}
	Sort(es, SortName, true)
	if es[0].Name != "Readme.md" {
		t.Errorf("reverse starts with %s", es[0].Name)
	}
	Sort(es, SortExt, false)
	if es[0].Name != "readme" || es[1].Name != "Readme.md" || es[2].Name != "img7.png" {
		t.Errorf("ext order starts %s %s %s", es[0].Name, es[1].Name, es[2].Name)
	}
}

func TestCopyThroughLinkIntoItself(t *testing.T) {
	d := t.TempDir()
	a := filepath.Join(d, "a")
	write(t, filepath.Join(a, "sub", "f"), "x")
	link := filepath.Join(d, "link")
	if err := os.Symlink(a, link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	for _, dst := range []string{filepath.Join(link, "a"), filepath.Join(link, "sub", "new", "a"), link} {
		if !IntoItself(a, dst) {
			t.Errorf("IntoItself(a, %s) = false", dst)
		}
		if err := Copy(a, dst, nil, nil); err == nil {
			t.Errorf("copy to %s should fail", dst)
		}
	}
	if Exists(filepath.Join(a, "a")) {
		t.Error("the refused copy left something behind")
	}
	// The link itself may go into the folder it points to.
	if IntoItself(link, filepath.Join(a, "link")) {
		t.Error("a link was taken for its target")
	}
	if IntoItself(a, filepath.Join(d, "ab")) {
		t.Error("a sibling was taken for the folder itself")
	}
}

func TestRenameCaseOnly(t *testing.T) {
	d := t.TempDir()
	low, up := filepath.Join(d, "a.txt"), filepath.Join(d, "A.txt")
	write(t, low, "low")
	if Exists(up) { // the file system ignores case
		if _, err := Rename(low, "A.txt"); err != nil {
			t.Errorf("case-only rename: %v", err)
		}
		return
	}
	write(t, up, "up")
	if _, err := Rename(low, "A.txt"); err == nil {
		t.Error("renaming over another file should fail")
	}
	if b, _ := os.ReadFile(up); string(b) != "up" {
		t.Errorf("A.txt = %q", b)
	}
}

func TestCopyChunks(t *testing.T) {
	d := t.TempDir()
	data := bytes.Repeat([]byte("0123456789"), 3_400_000) // more than two chunks
	src := filepath.Join(d, "src")
	write(t, src, string(data))
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.Create(filepath.Join(d, "dst"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	var seen []int64
	if err := copyChunks(out, in, func(n int64) { seen = append(seen, n) }, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(out.Name()); !bytes.Equal(got, data) {
		t.Error("the copy differs")
	}
	if len(seen) != 3 || seen[2] != int64(len(data)) {
		t.Errorf("progress = %v", seen)
	}
	if err := copyChunks(out, in, nil, func() bool { return true }); !errors.Is(err, ErrCanceled) {
		t.Errorf("cancel: %v", err)
	}
}

func TestCancelStopsTreeWork(t *testing.T) {
	d := t.TempDir()
	src := filepath.Join(d, "src")
	for _, n := range []string{"a", "b", "c", "d"} {
		write(t, filepath.Join(src, n), "1234")
	}
	after := func(n int) func() bool {
		return func() bool { n--; return n < 0 }
	}
	if n, _ := TreeSize(src, after(3)); n >= 4 {
		t.Errorf("TreeSize counted %d files", n)
	}
	dst := filepath.Join(d, "dst")
	if err := Copy(src, dst, nil, after(5)); !errors.Is(err, ErrCanceled) || Exists(filepath.Join(dst, "d")) {
		t.Errorf("Copy: %v", err)
	}
	if err := Remove(src, after(3)); !errors.Is(err, ErrCanceled) || !Exists(filepath.Join(src, "d")) {
		t.Errorf("Remove: %v", err)
	}
	var last int64
	if err := Copy(src, filepath.Join(d, "all"), func(n int64) { last = n }, nil); err != nil || last == 0 || last%4 != 0 {
		t.Errorf("Copy: %v, %d bytes", err, last)
	}
	if err := Remove(src, func() bool { return false }); err != nil || Exists(src) {
		t.Errorf("Remove: %v", err)
	}
}

func TestRemoveDoesNotFollowLinks(t *testing.T) {
	d := t.TempDir()
	write(t, filepath.Join(d, "keep", "f"), "x")
	write(t, filepath.Join(d, "gone", "f"), "x")
	if err := os.Symlink(filepath.Join(d, "keep"), filepath.Join(d, "gone", "ln")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	if err := Remove(filepath.Join(d, "gone"), func() bool { return false }); err != nil {
		t.Fatal(err)
	}
	if !Exists(filepath.Join(d, "keep", "f")) || Exists(filepath.Join(d, "gone")) {
		t.Error("wrong files removed")
	}
}
