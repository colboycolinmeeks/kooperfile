package archive

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
	"time"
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
	n, err := CreateZip(zp, d, []string{src})
	if err != nil || n != 2 {
		t.Fatalf("CreateZip = %d, %v", n, err)
	}
	items, err := List(zp)
	if err != nil || len(items) != 4 { // src/, src/a.txt, src/sub/, src/sub/b.txt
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
		srcs, _ := Collect(d, []string{a})
		if n, err := Create(arc, k, srcs); err != nil || n != 1 {
			t.Fatalf("%v create: %d %v", k, n, err)
		}
		// Update adds b; a is unchanged so it is not rewritten.
		srcs, _ = Collect(d, []string{a, b})
		if n, err := Update(arc, srcs, false); err != nil || n != 1 {
			t.Fatalf("%v update: %d %v", k, n, err)
		}
		// Freshen replaces a newer a, and never adds.
		future := time.Now().Add(time.Hour)
		_ = os.WriteFile(a, []byte("ONE!"), 0o644)
		_ = os.Chtimes(a, future, future)
		c := filepath.Join(d, "c.txt")
		_ = os.WriteFile(c, []byte("new"), 0o644)
		srcs, _ = Collect(d, []string{a, c})
		if n, err := Update(arc, srcs, true); err != nil || n != 1 {
			t.Fatalf("%v freshen: %d %v", k, n, err)
		}
		if data, _ := ReadMember(arc, "a.txt", 100); string(data) != "ONE!" {
			t.Errorf("%v freshened content = %q", k, data)
		}
		if n, err := Test(arc); err != nil || n != 2 {
			t.Errorf("%v test: %d %v", k, n, err)
		}
		if n, err := Delete(arc, map[string]bool{"b.txt": true}); err != nil || n != 1 {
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
