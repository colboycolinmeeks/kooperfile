package fsys

import (
	"bytes"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
)

func TestPattern(t *testing.T) {
	for _, c := range []struct {
		pat, name string
		sub, want bool
	}{
		{"*.txt", "a.TXT", false, true},
		{"*.txt;*.doc", "b.doc", false, true},
		{"*.txt;*.doc", "b.pdf", false, false},
		{"~*.bak", "x.bak", false, false},
		{"~*.bak", "x.go", false, true},
		{"*.go;~*_test.go", "a_test.go", false, false},
		{"*.go;~*_test.go", "a.go", false, true},
		{"pdf&inv", "invoice.pdf", true, true},
		{"pdf&inv", "report.pdf", true, false},
		{"re:^k.+\\.txt$", "Kf.TXT", false, true},
		{"<RegExp>:^a", "ba", false, false},
		{"*.*", "Makefile", false, true},
		{"read", "README.md", true, true},
		{"read", "README.md", false, false},
		{"", "anything", false, true},
	} {
		p, err := ParsePattern(c.pat, c.sub)
		if err != nil {
			t.Fatalf("%q: %v", c.pat, err)
		}
		got := p.Empty() || p.Match(c.name)
		if got != c.want {
			t.Errorf("ParsePattern(%q, %v).Match(%q) = %v, want %v", c.pat, c.sub, c.name, got, c.want)
		}
	}
	if _, err := ParsePattern("re:(", false); err == nil {
		t.Error("a bad regular expression should be an error")
	}
}

func TestUniqueName(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if got := UniqueName(p); got != p {
		t.Errorf("free name changed: %s", got)
	}
	_ = os.WriteFile(p, nil, 0o644)
	if got := UniqueName(p); got != filepath.Join(dir, "a(2).txt") {
		t.Errorf("got %s", got)
	}
}

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{"1440K": 1440 << 10, "100M": 100 << 20, "2g": 2 << 30, "512": 512, "1.5K": 1536} {
		if got, err := ParseSize(in); err != nil || got != want {
			t.Errorf("ParseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	if _, err := ParseSize("lots"); err == nil {
		t.Error("ParseSize(lots) should fail")
	}
}

func TestSplitAndCombine(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "big.bin")
	data := make([]byte, 10000)
	_, _ = rand.Read(data)
	if err := os.WriteFile(src, data, 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "parts")
	_ = os.Mkdir(out, 0o755)
	parts, err := SplitFile(src, out, 3000, nil, nil)
	if err != nil || len(parts) != 4 {
		t.Fatalf("split: %v, %d parts", err, len(parts))
	}
	for _, start := range []string{parts[2], filepath.Join(out, "big.bin.split")} {
		info, err := FindParts(start)
		if err != nil || len(info.Parts) != 4 || info.Name != "big.bin" {
			t.Fatalf("FindParts(%s) = %+v, %v", start, info, err)
		}
		dst := filepath.Join(dir, "joined.bin")
		if err := CombineFiles(info, dst, nil, nil); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(dst); !bytes.Equal(got, data) {
			t.Fatal("combined file differs")
		}
	}
	// A damaged part is caught by the checksum.
	_ = os.WriteFile(parts[1], make([]byte, 3000), 0o644)
	info, _ := FindParts(parts[0])
	if err := CombineFiles(info, filepath.Join(dir, "bad.bin"), nil, nil); err == nil {
		t.Error("a damaged part should be reported")
	}
}

func TestChecksums(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "hello.txt")
	_ = os.WriteFile(p, []byte("hello\n"), 0o644)
	sum, err := HashFile(p, "SHA256", nil)
	if err != nil || sum != "5891b5b522d5df086d0ff0b110fbd9d21bb4fc7163af34d08286a2e846f6be03" {
		t.Fatalf("sha256 = %s, %v", sum, err)
	}
	if md5, _ := HashFile(p, "MD5", nil); md5 != "b1946ac92492d2347c6235b4d2611184" {
		t.Errorf("md5 = %s", md5)
	}
	list := filepath.Join(dir, "x.sha256")
	_ = os.WriteFile(list, []byte("\uFEFF"+sum+" *hello.txt\n; comment\n"+sum+"  other name.txt\n"), 0o644)
	lines, err := ReadChecksums(list)
	if err != nil || len(lines) != 2 || lines[0].Name != "hello.txt" || lines[1].Name != "other name.txt" {
		t.Fatalf("ReadChecksums = %+v, %v", lines, err)
	}
	if m, ok := HashMethodFor("files.SHA1"); !ok || m != "SHA1" {
		t.Errorf("HashMethodFor = %s %v", m, ok)
	}
}

func TestWipeAndCopyFileCancel(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "secret")
	_ = os.WriteFile(p, []byte("top secret"), 0o644)
	if err := Wipe(p, 2, nil); err != nil {
		t.Fatal(err)
	}
	if Exists(p) {
		t.Error("wiped file still there")
	}
	if des, _ := os.ReadDir(dir); len(des) != 0 {
		t.Errorf("wipe left %d entries", len(des))
	}
	src := filepath.Join(dir, "src")
	_ = os.WriteFile(src, make([]byte, 1<<20), 0o644)
	dst := filepath.Join(dir, "dst")
	if err := CopyFile(src, dst, nil, func() bool { return true }); err != ErrCanceled {
		t.Errorf("canceled copy: %v", err)
	}
	if Exists(dst) || Exists(dst+".kf-partial") {
		t.Error("a canceled copy left a file behind")
	}
	var last int64
	if err := CopyFile(src, dst, func(n int64) { last = n }, nil); err != nil || last != 1<<20 {
		t.Errorf("copy: %v, progress %d", err, last)
	}
}

func TestWalkFiles(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "a", "b"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, ".hid"), 0o755)
	for _, f := range []string{"top", "a/one", "a/b/two", ".hid/no"} {
		_ = os.WriteFile(filepath.Join(dir, f), nil, 0o644)
	}
	es, err := WalkFiles(dir, false, 0)
	if err != nil || len(es) != 3 {
		t.Fatalf("WalkFiles = %d entries, %v", len(es), err)
	}
	if es, _ := WalkFiles(dir, true, 2); len(es) != 2 {
		t.Errorf("limit not kept: %d", len(es))
	}
}

func TestCanceledSplitReplacesNothing(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "big")
	_ = os.WriteFile(src, make([]byte, 1000), 0o644)
	old := filepath.Join(dir, "big.001")
	_ = os.WriteFile(old, []byte("old"), 0o644)
	calls := 0
	_, err := SplitFile(src, dir, 300, nil, func() bool { calls++; return calls > 2 })
	if err != ErrCanceled {
		t.Fatalf("err = %v", err)
	}
	if b, _ := os.ReadFile(old); string(b) != "old" {
		t.Errorf("big.001 = %q", b)
	}
	if des, _ := os.ReadDir(dir); len(des) != 2 {
		t.Errorf("%d entries left, want 2", len(des))
	}
}
