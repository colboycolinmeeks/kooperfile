//go:build unix

package fsys

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParsePerms(t *testing.T) {
	for _, c := range []struct {
		in        string
		old, want uint32
		dir       bool
	}{
		{"644", 0o755, 0o644, false}, {"4755", 0, 0o4755, false}, {"0", 0o777, 0, false},
		{"u+x", 0o644, 0o744, false}, {"+x", 0o644, 0o755, false}, {"go-w", 0o666, 0o644, false},
		{"a=rX", 0o600, 0o444, false}, {"a=rX", 0o700, 0o555, false}, {"a=rX", 0o600, 0o555, true},
		{"u=rwx,g=rx,o=", 0o4666, 0o750, false}, {"u+s,g+s,+t", 0o755, 0o7755, false}, {"u-s", 0o4755, 0o755, false},
		{"u=rw+x", 0, 0o700, false},
	} {
		f, err := ParsePerms(c.in)
		if err != nil {
			t.Errorf("%s: %v", c.in, err)
			continue
		}
		if got := f(c.old, c.dir); got != c.want {
			t.Errorf("%s on %04o = %04o, want %04o", c.in, c.old, got, c.want)
		}
	}
	for _, bad := range []string{"", "888", "77777", "x", "u", "z+x", "u+q", "u+x;ls", "644,u+x"} {
		if _, err := ParsePerms(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	for u, want := range map[uint32]string{0o755: "rwxr-xr-x", 0o4644: "rwSr--r--", 0o7777: "rwsrwsrwt"} {
		if got := PermString(u); got != want || UnixMode(FileMode(u)) != u {
			t.Errorf("%04o shows %s, want %s", u, got, want)
		}
	}
}

func TestChangePermsInTree(t *testing.T) {
	d := t.TempDir()
	outside := filepath.Join(d, "outside")
	write(t, outside, "x")
	root := filepath.Join(d, "r")
	write(t, filepath.Join(root, "sub", "f"), "x")
	if err := os.Symlink(outside, filepath.Join(root, "ln")); err != nil {
		t.Fatal(err)
	}
	mode := func(p string) uint32 {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		return UnixMode(fi.Mode())
	}
	// Taking away the right to enter must not stop the work inside...
	lock, _ := ParsePerms("a-rwx")
	if n, errs := ChangePerms(root, lock, true, nil); n != 3 || len(errs) > 0 {
		t.Errorf("lock: %d, %v", n, errs)
	}
	if mode(root) != 0 {
		t.Errorf("root = %04o", mode(root))
	}
	// ...and giving it back must work from the outside in.
	open, _ := ParsePerms("u=rwX")
	if n, errs := ChangePerms(root, open, true, nil); n != 3 || len(errs) > 0 {
		t.Errorf("open: %d, %v", n, errs)
	}
	if mode(filepath.Join(root, "sub")) != 0o700 || mode(filepath.Join(root, "sub", "f")) != 0o600 {
		t.Error("wrong permissions inside")
	}
	if mode(outside) != 0o644 {
		t.Errorf("a link was followed: %04o", mode(outside))
	}
}
