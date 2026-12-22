package archive

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, p, body string) {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func names(t *testing.T, arc string) string {
	t.Helper()
	items, err := List(arc)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, it := range items {
		out = append(out, it.Name)
	}
	return strings.Join(out, " ")
}

func TestTree(t *testing.T) {
	tr := NewTree([]Item{
		{Name: "./"}, {Name: "./a/b/c.txt", Size: 3}, {Name: "a/", IsDir: true}, {Name: "/abs", Size: 1},
		{Name: "../evil", Size: 9}, {Name: "a/../../evil2"}, {Name: "a/b/c.txt", Size: 5},
	})
	if tr.Unsafe != 2 {
		t.Errorf("unsafe = %d", tr.Unsafe)
	}
	if f, b := tr.Get("").Sum(); f != 2 || b != 6 {
		t.Errorf("sum = %d files, %d bytes", f, b)
	}
	a := tr.Get("a")
	if a == nil || !a.IsDir || len(a.Kids) != 1 || a.Kids[0].Path != "a/b" || len(a.Raw) != 1 {
		t.Fatalf("a = %+v", a)
	}
	if c := tr.Get("a/b/c.txt"); c == nil || c.Name != "c.txt" || c.Size != 5 || len(c.Raw) != 2 {
		t.Errorf("c = %+v", c)
	}
}

func TestArchivePath(t *testing.T) {
	d := t.TempDir()
	arc := filepath.Join(d, "a.zip")
	write(t, arc, "")
	_ = os.Mkdir(filepath.Join(d, "dir.zip"), 0o755)
	for p, want := range map[string]string{
		arc: "|true", filepath.Join(arc, "x", "y"): "x/y|true",
		filepath.Join(d, "dir.zip", "x"): "|false", d: "|false", filepath.Join(d, "none", "x"): "|false",
	} {
		_, inner, ok := ArchivePath(p)
		if got := inner + "|" + map[bool]string{true: "true", false: "false"}[ok]; got != want {
			t.Errorf("%s: %s, want %s", p, got, want)
		}
	}
}

func TestAddReplacesAndRefusesClashes(t *testing.T) {
	d := t.TempDir()
	write(t, filepath.Join(d, "f"), "one")
	write(t, filepath.Join(d, "g"), "two!")
	for _, k := range []Kind{Zip, Tar, TarGz} {
		arc := filepath.Join(d, "x"+k.Ext())
		src := func(name, file string) []Source { return []Source{{Name: name, Path: filepath.Join(d, file)}} }
		if _, err := Create(arc, k, append(src("./a/f", "f"), src("top", "f")...), Monitor{}); err != nil {
			t.Fatal(err)
		}
		if err := Add(arc, src("a/f", "g"), Monitor{}); err != nil {
			t.Fatal(err)
		}
		if got := names(t, arc); got != "top a/f" {
			t.Errorf("%s: members %q", k.Ext(), got)
		}
		if b, _ := ReadMember(arc, "a/f", 100, nil); string(b) != "two!" {
			t.Errorf("%s: a/f = %q", k.Ext(), b)
		}
		before, _ := os.ReadFile(arc)
		for _, bad := range [][]Source{src("a", "f"), src("top/x", "f"), src("../x", "f"), append(src("n", "f"), src("n", "g")...)} {
			if Add(arc, bad, Monitor{}) == nil {
				t.Errorf("%s: %s was added", k.Ext(), bad[0].Name)
			}
		}
		if after, _ := os.ReadFile(arc); !bytes.Equal(before, after) {
			t.Errorf("%s: a refused add changed the archive", k.Ext())
		}
	}
}

func TestTestFindsDamage(t *testing.T) {
	d := t.TempDir()
	src := filepath.Join(d, "f")
	write(t, src, strings.Repeat("some text ", 5000))
	srcs := []Source{{Name: "f", Path: src}}
	for _, k := range []Kind{Zip, TarGz} {
		arc := filepath.Join(d, "x"+k.Ext())
		if _, err := Create(arc, k, srcs, Monitor{}); err != nil {
			t.Fatal(err)
		}
		if n, err := Test(arc, Monitor{}); n != 1 || err != nil {
			t.Errorf("good %s: %d, %v", k.Ext(), n, err)
		}
	}
	// The gzip checksum is in the last 8 bytes, after the end of the tar.
	data, _ := os.ReadFile(filepath.Join(d, "x.tar.gz"))
	data[len(data)-6] ^= 0xff
	for _, name := range []string{"x.tar.gz", "y.gz"} {
		arc := filepath.Join(d, name)
		if err := os.WriteFile(arc, data, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Test(arc, Monitor{}); err == nil {
			t.Errorf("%s: damage not found", name)
		}
	}
}

func TestZipTimeWithoutZone(t *testing.T) {
	arc := filepath.Join(t.TempDir(), "a.zip")
	f, _ := os.Create(arc)
	zw := zip.NewWriter(f)
	// 2020-05-06 07:08, as a DOS date and time only.
	//lint:ignore SA1019 Modified would store the zone as well
	h := &zip.FileHeader{Name: "a", ModifiedDate: 40<<9 | 5<<5 | 6, ModifiedTime: 7<<11 | 8<<5}
	if _, err := zw.CreateRaw(h); err != nil {
		t.Fatal(err)
	}
	_ = zw.Close()
	_ = f.Close()
	items, err := List(arc)
	if want := time.Date(2020, 5, 6, 7, 8, 0, 0, time.Local); err != nil || !items[0].ModTime.Equal(want) {
		t.Errorf("time = %v, want %v (%v)", items, want, err)
	}
}
