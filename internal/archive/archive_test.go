package archive

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

func TestZipRoundTrip(t *testing.T) {
	d := t.TempDir()
	src := filepath.Join(d, "src")
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(src, "a.txt"), []byte("alpha"), 0o644)
	_ = os.WriteFile(filepath.Join(src, "sub", "b.txt"), []byte("beta"), 0o644)
	zp := filepath.Join(d, "out.zip")
	srcs, _, err := Collect(d, []string{src}, nil)
	if err != nil {
		t.Fatal(err)
	}
	n, err := Create(zp, Zip, srcs, Monitor{})
	if err != nil || n != 2 {
		t.Fatalf("Create = %d, %v", n, err)
	}
	items, err := List(zp)
	if err != nil || len(items) != 2 { // src/a.txt, src/sub/b.txt
		t.Fatalf("List = %d items, %v", len(items), err)
	}
	dest := filepath.Join(d, "x")
	if n, err := Extract(zp, dest); err != nil || n != 2 {
		t.Fatalf("Extract = %d, %v", n, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dest, "src", "sub", "b.txt")); string(b) != "beta" {
		t.Errorf("extracted %q", b)
	}
}

func TestTarGzRefusesSlip(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "evil.tar.gz")
	f, _ := os.Create(p)
	zw := gzip.NewWriter(f)
	tw := tar.NewWriter(zw)
	_ = tw.WriteHeader(&tar.Header{Name: "../escape.txt", Mode: 0o644, Size: 1, Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte("x"))
	tw.Close()
	zw.Close()
	f.Close()
	if _, err := Extract(p, filepath.Join(d, "out")); err == nil {
		t.Error("expected unsafe path error")
	}
	if _, err := os.Stat(filepath.Join(d, "escape.txt")); err == nil {
		t.Error("file escaped the destination")
	}
}

func TestDetect(t *testing.T) {
	for name, want := range map[string]Kind{"a.ZIP": Zip, "a.tgz": TarGz, "a.tar.bz2": TarBz2, "a.gz": Gzip, "a.txt": None} {
		if got := Detect(name); got != want {
			t.Errorf("Detect(%s) = %v, want %v", name, got, want)
		}
	}
}

func TestExtractSkipsSymlinksAndRefusesWritingThroughThem(t *testing.T) {
	d := t.TempDir()
	outside := filepath.Join(d, "outside")
	_ = os.MkdirAll(outside, 0o755)
	p := filepath.Join(d, "links.tar")
	f, _ := os.Create(p)
	tw := tar.NewWriter(f)
	_ = tw.WriteHeader(&tar.Header{Name: "l", Linkname: "../outside", Typeflag: tar.TypeSymlink})
	_ = tw.WriteHeader(&tar.Header{Name: "l/pwned.txt", Mode: 0o644, Size: 1, Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte("x"))
	tw.Close()
	f.Close()

	dest := filepath.Join(d, "dest")
	_ = os.MkdirAll(dest, 0o755)
	// A symlink already sitting in the destination must not be followed either.
	_ = os.Symlink(outside, filepath.Join(dest, "pre"))
	_, _ = Extract(p, dest)
	if _, err := os.Lstat(filepath.Join(dest, "l")); err == nil {
		if fi, _ := os.Lstat(filepath.Join(dest, "l")); fi.Mode()&os.ModeSymlink != 0 {
			t.Error("symlink entry was created")
		}
	}
	if _, err := os.Stat(filepath.Join(outside, "pwned.txt")); err == nil {
		t.Error("file written outside the destination")
	}

	p2 := filepath.Join(d, "pre.tar")
	f, _ = os.Create(p2)
	tw = tar.NewWriter(f)
	_ = tw.WriteHeader(&tar.Header{Name: "pre/evil.txt", Mode: 0o644, Size: 1, Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte("x"))
	tw.Close()
	f.Close()
	if _, err := Extract(p2, dest); err == nil {
		t.Error("expected refusal to write through an existing symlink")
	}
	if _, err := os.Stat(filepath.Join(outside, "evil.txt")); err == nil {
		t.Error("file written through a pre-existing symlink")
	}
}

func TestUpdateFreshenDeleteTest(t *testing.T) {
	for _, k := range []Kind{Zip, TarGz, Tar} {
		d := t.TempDir()
		a := filepath.Join(d, "a.txt")
		b := filepath.Join(d, "b.txt")
		_ = os.WriteFile(a, []byte("one"), 0o644)
		_ = os.WriteFile(b, []byte("two"), 0o644)
		arc := filepath.Join(d, "lib"+k.Ext())
		srcs, _, _ := Collect(d, []string{a}, nil)
		if n, err := Create(arc, k, srcs, Monitor{}); err != nil || n != 1 {
			t.Fatalf("%v create: %d %v", k, n, err)
		}
		// Update adds b; a is unchanged so it is not rewritten.
		srcs, _, _ = Collect(d, []string{a, b}, nil)
		if n, err := Update(arc, srcs, false, Monitor{}); err != nil || n != 1 {
			t.Fatalf("%v update: %d %v", k, n, err)
		}
		// Freshen replaces a newer a, and never adds.
		future := time.Now().Add(time.Hour)
		_ = os.WriteFile(a, []byte("ONE!"), 0o644)
		_ = os.Chtimes(a, future, future)
		c := filepath.Join(d, "c.txt")
		_ = os.WriteFile(c, []byte("new"), 0o644)
		srcs, _, _ = Collect(d, []string{a, c}, nil)
		if n, err := Update(arc, srcs, true, Monitor{}); err != nil || n != 1 {
			t.Fatalf("%v freshen: %d %v", k, n, err)
		}
		if data, _ := ReadMember(arc, "a.txt", 100, nil); string(data) != "ONE!" {
			t.Errorf("%v freshened content = %q", k, data)
		}
		if n, err := Test(arc, Monitor{}); err != nil || n != 2 {
			t.Errorf("%v test: %d %v", k, n, err)
		}
		if n, err := Delete(arc, map[string]bool{"b.txt": true}, Monitor{}); err != nil || n != 1 {
			t.Errorf("%v delete: %d %v", k, n, err)
		}
		items, _ := List(arc)
		if len(items) != 1 || items[0].Name != "a.txt" {
			t.Errorf("%v after delete: %+v", k, items)
		}
	}
}

func TestLocalPathRefusesEscapes(t *testing.T) {
	d := t.TempDir()
	out := t.TempDir()
	if err := os.Symlink(out, filepath.Join(d, "link")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	for _, bad := range []string{"../x", "a/../../x", "/etc/passwd", "link/secret"} {
		if p, err := LocalPath(d, bad); err == nil {
			t.Errorf("LocalPath(%q) = %q, want error", bad, p)
		}
	}
	if p, err := LocalPath(d, "sub/ok.txt"); err != nil || p != filepath.Join(d, "sub", "ok.txt") {
		t.Errorf("LocalPath(sub/ok.txt) = %q, %v", p, err)
	}
}

func TestLinksAndEmptyFoldersRoundTrip(t *testing.T) {
	for _, k := range []Kind{Zip, TarGz, Tar} {
		d := t.TempDir()
		src := filepath.Join(d, "src")
		_ = os.MkdirAll(filepath.Join(src, "empty"), 0o755)
		_ = os.MkdirAll(filepath.Join(src, "sub"), 0o755)
		_ = os.WriteFile(filepath.Join(src, "a.txt"), []byte("alpha"), 0o644)
		if err := os.Symlink("../a.txt", filepath.Join(src, "sub", "ln")); err != nil {
			t.Skip("symlinks unavailable:", err)
		}
		srcs, skipped, err := Collect(d, []string{src}, nil)
		if err != nil || len(srcs) != 3 || len(skipped) != 0 {
			t.Fatalf("Collect = %v, %v, %v", srcs, skipped, err)
		}
		arc := filepath.Join(d, "x"+k.Ext())
		if _, err := Create(arc, k, srcs, Monitor{}); err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join(d, "out")
		if n, err := Extract(arc, dest); err != nil || n != 2 {
			t.Fatalf("%v Extract = %d, %v", k, n, err)
		}
		if fi, err := os.Stat(filepath.Join(dest, "src", "empty")); err != nil || !fi.IsDir() {
			t.Errorf("%v: the empty folder is missing: %v", k, err)
		}
		ln := filepath.Join(dest, "src", "sub", "ln")
		if got, _ := os.Readlink(ln); filepath.ToSlash(got) != "../a.txt" {
			t.Errorf("%v: link points to %q", k, got)
		}
		if b, _ := os.ReadFile(ln); string(b) != "alpha" {
			t.Errorf("%v: through the link: %q", k, b)
		}
	}
}

func TestLinksOutOfTheFolderAreRefused(t *testing.T) {
	d := t.TempDir()
	arc := filepath.Join(d, "bad.tar")
	f, _ := os.Create(arc)
	tw := tar.NewWriter(f)
	// "climb" would leave dest by going up from where "a/b/up" leads.
	bad := map[string]string{"abs": "/etc/passwd", "out": "../x", "climb": "a/b/up/../..", "a/b/deep": "../../../x"}
	_ = tw.WriteHeader(&tar.Header{Name: "a/b/up", Linkname: "../..", Typeflag: tar.TypeSymlink})
	for name, to := range bad {
		_ = tw.WriteHeader(&tar.Header{Name: name, Linkname: to, Typeflag: tar.TypeSymlink})
	}
	tw.Close()
	f.Close()
	dest := filepath.Join(d, "dest")
	if _, err := Extract(arc, dest); err == nil || !strings.Contains(err.Error(), "4 links not unpacked") {
		t.Errorf("err = %v", err)
	}
	for name := range bad {
		if _, err := os.Lstat(filepath.Join(dest, filepath.FromSlash(name))); err == nil {
			t.Errorf("%s was created", name)
		}
	}
}

// leftovers fails the test unless dir holds just the named files.
func leftovers(t *testing.T, dir string, want ...string) {
	t.Helper()
	des, _ := os.ReadDir(dir)
	var got []string
	for _, d := range des {
		got = append(got, d.Name())
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("files in %s: %v, want %v", filepath.Base(dir), got, want)
	}
}

func TestZipThatLiesAboutItsSizeIsStopped(t *testing.T) {
	d := t.TempDir()
	arc := filepath.Join(d, "bomb.zip")
	var packed bytes.Buffer
	fw, _ := flate.NewWriter(&packed, flate.BestCompression)
	_, _ = fw.Write(make([]byte, 5<<20))
	fw.Close()
	f, _ := os.Create(arc)
	zw := zip.NewWriter(f)
	w, err := zw.CreateRaw(&zip.FileHeader{Name: "a", Method: zip.Deflate,
		CompressedSize64: uint64(packed.Len()), UncompressedSize64: 10})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write(packed.Bytes())
	zw.Close()
	f.Close()

	items, err := List(arc)
	if err != nil || Total(items, nil) != 10 {
		t.Fatalf("List = %+v, %v", items, err)
	}
	dest := filepath.Join(d, "out")
	var most int64
	n, err := ExtractSome(arc, dest, nil, Monitor{Max: 10, Progress: func(done int64) { most = done }})
	if err == nil || n != 0 || most > 10 {
		t.Errorf("ExtractSome = %d, %v after %d bytes", n, err, most)
	}
	leftovers(t, dest)
}

func TestExtractLimitAndCancelKeepExistingFiles(t *testing.T) {
	d := t.TempDir()
	src := filepath.Join(d, "f")
	_ = os.WriteFile(src, make([]byte, 1<<20), 0o644)
	for _, k := range []Kind{Zip, TarGz, Tar, Gzip} {
		arc := filepath.Join(d, "f"+k.Ext())
		if k == Gzip {
			f, _ := os.Create(arc)
			zw := gzip.NewWriter(f)
			_, _ = zw.Write(make([]byte, 1<<20))
			zw.Close()
			f.Close()
		} else if _, err := Create(arc, k, []Source{{Name: "f", Path: src}}, Monitor{}); err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join(d, "out"+k.Ext())
		_ = os.Mkdir(dest, 0o755)
		old := filepath.Join(dest, "f")
		_ = os.WriteFile(old, []byte("old"), 0o644)

		_, err := ExtractSome(arc, dest, nil, Monitor{Max: 1000})
		if !errors.Is(err, ErrTooBig) {
			t.Errorf("%s limit: %v", k.Ext(), err)
		}
		// Cancel once the data has started to flow.
		started := false
		_, err = ExtractSome(arc, dest, nil, Monitor{Max: -1,
			Progress: func(int64) { started = true }, Cancel: func() bool { return started }})
		if !errors.Is(err, fsys.ErrCanceled) || !started {
			t.Errorf("%s cancel: %v", k.Ext(), err)
		}
		if b, _ := os.ReadFile(old); string(b) != "old" {
			t.Errorf("%s replaced the existing file", k.Ext())
		}
		leftovers(t, dest, "f")

		items, err := List(arc)
		if err != nil {
			t.Fatal(err)
		}
		if n, err := ExtractSome(arc, dest, nil, Monitor{Max: Total(items, nil)}); n != 1 || err != nil {
			t.Errorf("%s at exactly the limit: %d, %v", k.Ext(), n, err)
		}
		if fi, _ := os.Stat(old); fi.Size() != 1<<20 {
			t.Errorf("%s unpacked %d bytes", k.Ext(), fi.Size())
		}
		if k != Zip { // a zip has a table of contents
			if _, err := ListUntil(arc, func() bool { return true }); !errors.Is(err, fsys.ErrCanceled) {
				t.Errorf("%s list cancel: %v", k.Ext(), err)
			}
		}
	}
}

func TestTotalDoesNotOverflow(t *testing.T) {
	huge := []Item{{Name: "a", Size: math.MaxInt64}, {Name: "b", Size: 5}}
	if got := Total(huge, nil); got != math.MaxInt64 {
		t.Errorf("Total = %d", got)
	}
	if got := Total([]Item{{Size: -1}}, nil); got != math.MaxInt64 {
		t.Errorf("Total of a negative size = %d", got)
	}
	if got := Total(huge, func(n string) bool { return n == "b" }); got != 5 {
		t.Errorf("Total of b = %d", got)
	}
}

func TestListSomeStopsEarly(t *testing.T) {
	d := t.TempDir()
	var srcs []Source
	for _, n := range []string{"a", "b", "c", "d"} {
		_ = os.WriteFile(filepath.Join(d, n), []byte(n), 0o644)
		srcs = append(srcs, Source{Name: n, Path: filepath.Join(d, n)})
	}
	arc := filepath.Join(d, "x.tar.gz")
	if _, err := Create(arc, TarGz, srcs, Monitor{}); err != nil {
		t.Fatal(err)
	}
	for limit, want := range map[int]int{0: 4, 2: 2, 4: 4, 9: 4} {
		items, more, err := ListSome(arc, limit, nil)
		if err != nil || len(items) != want || more != (want < 4) {
			t.Errorf("limit %d: %d items, more %v, %v", limit, len(items), more, err)
		}
	}
}

func TestCanceledPackAndDeleteChangeNothing(t *testing.T) {
	d := t.TempDir()
	src := filepath.Join(d, "f")
	_ = os.WriteFile(src, make([]byte, 1<<20), 0o644)
	srcs := []Source{{Name: "f", Path: src}, {Name: "g", Path: src}}
	for _, k := range []Kind{Zip, TarGz, Tar} {
		out := filepath.Join(d, "out"+k.Ext())
		_ = os.Mkdir(out, 0o755)
		arc := filepath.Join(out, "x"+k.Ext())
		var done int64
		if _, err := Create(arc, k, srcs, Monitor{Progress: func(n int64) { done = n }}); err != nil || done != 2<<20 {
			t.Fatalf("create: %v, %d bytes", err, done)
		}
		before, _ := os.ReadFile(arc)
		started := false
		_, err := Create(arc, k, srcs, Monitor{Progress: func(int64) { started = true }, Cancel: func() bool { return started }})
		if !errors.Is(err, fsys.ErrCanceled) || !started {
			t.Errorf("%s create: %v", k.Ext(), err)
		}
		_, err = Delete(arc, map[string]bool{"f": true}, Monitor{Cancel: func() bool { return true }})
		if !errors.Is(err, fsys.ErrCanceled) {
			t.Errorf("%s delete: %v", k.Ext(), err)
		}
		if after, _ := os.ReadFile(arc); !bytes.Equal(before, after) {
			t.Errorf("%s: a canceled job changed the archive", k.Ext())
		}
		leftovers(t, out, "x"+k.Ext())
	}
}
