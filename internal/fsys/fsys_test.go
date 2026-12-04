package fsys

import (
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

func TestCopyMoveRemove(t *testing.T) {
	d := t.TempDir()
	src := filepath.Join(d, "src")
	write(t, filepath.Join(src, "a.txt"), "hello")
	write(t, filepath.Join(src, "deep", "b.txt"), "world")
	if err := Copy(src, filepath.Join(d, "copy")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(d, "copy", "deep", "b.txt")); string(b) != "world" {
		t.Errorf("tree copy failed: %q", b)
	}
	if err := Copy(src, filepath.Join(src, "inner")); err == nil {
		t.Error("copying a directory into itself should fail")
	}
	if err := Move(filepath.Join(d, "copy"), filepath.Join(d, "moved")); err != nil {
		t.Fatal(err)
	}
	if Exists(filepath.Join(d, "copy")) || !Exists(filepath.Join(d, "moved", "a.txt")) {
		t.Error("move failed")
	}
	if _, err := Rename(filepath.Join(d, "moved", "a.txt"), "z.txt"); err != nil || !Exists(filepath.Join(d, "moved", "z.txt")) {
		t.Errorf("rename failed: %v", err)
	}
	if _, err := Rename(filepath.Join(d, "moved", "z.txt"), "../x"); err == nil {
		t.Error("rename with a path separator should fail")
	}
	if err := Remove(filepath.Join(d, "moved")); err != nil || Exists(filepath.Join(d, "moved")) {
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
