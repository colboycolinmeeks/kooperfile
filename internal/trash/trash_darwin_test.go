//go:build darwin

package trash

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// setup points HOME at a temporary folder and keeps Finder out of it, so
// that no test touches the real Trash.
func setup(t *testing.T, finder func([]string) error) (dir, bin string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	bin = filepath.Join(home, ".Trash")
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	old := finderDelete
	finderDelete = finder
	t.Cleanup(func() { finderDelete = old })
	return t.TempDir(), bin
}

func TestSymlinkIsTrashedNotItsTarget(t *testing.T) {
	d, bin := setup(t, func([]string) error {
		t.Error("a symlink was handed to Finder")
		return nil
	})
	target := filepath.Join(d, "docs")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, to := range map[string]string{"link": target, "broken": filepath.Join(d, "nowhere")} {
		link := filepath.Join(d, name)
		if err := os.Symlink(to, link); err != nil {
			t.Fatal(err)
		}
		if err := Move(link); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(link); !os.IsNotExist(err) {
			t.Errorf("%s was not removed", name)
		}
		if got, _ := os.Readlink(filepath.Join(bin, name)); got != to {
			t.Errorf("trashed %s points to %q", name, got)
		}
	}
	if _, err := os.Stat(target); err != nil {
		t.Errorf("the target of the link is gone: %v", err)
	}
}

func TestFallbackNeverReplacesTrashedItems(t *testing.T) {
	d, bin := setup(t, func([]string) error { return errors.New("not permitted") })
	p := filepath.Join(d, "a.txt")
	for _, body := range []string{"one", "two", "three"} {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := Move(p); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{"a.txt": "one", "a 2.txt": "two", "a 3.txt": "three"} {
		if b, _ := os.ReadFile(filepath.Join(bin, name)); string(b) != want {
			t.Errorf("%s = %q, want %q", name, b, want)
		}
	}
}

func TestMoveAllBatches(t *testing.T) {
	var sizes []int
	d, bin := setup(t, func(paths []string) error {
		sizes = append(sizes, len(paths))
		for _, p := range paths {
			if filepath.Base(p) == "bad" { // like Finder, give up on the batch
				return errors.New("no")
			}
		}
		for _, p := range paths {
			_ = os.Remove(p)
		}
		return nil
	})
	var paths []string
	for i := 0; i < 250; i++ {
		paths = append(paths, filepath.Join(d, fmt.Sprint("f", i)))
	}
	paths[249] = filepath.Join(d, "bad")
	for _, p := range paths {
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(d, "ln")
	_ = os.Symlink(d, link)
	paths = append([]string{link, filepath.Join(d, "missing")}, paths...)
	errs := MoveAll(paths, func(int, string) bool { return true })
	for i, err := range errs {
		if (err != nil) != (i == 1) {
			t.Errorf("%s: %v", paths[i], err)
		}
	}
	if len(sizes) < 3 || sizes[0] != 98 || sizes[1] != 100 || sizes[2] != 52 {
		t.Errorf("batches: %v", sizes)
	}
	for _, n := range []string{"ln", "bad"} {
		if _, err := os.Lstat(filepath.Join(bin, n)); err != nil {
			t.Error(err)
		}
	}
	if des, _ := os.ReadDir(d); len(des) != 0 {
		t.Errorf("%d items left", len(des))
	}
}

func TestMoveAllWithoutFinder(t *testing.T) {
	calls := 0
	d, bin := setup(t, func([]string) error { calls++; return errDenied })
	var paths []string
	for i := 0; i < 150; i++ {
		p := filepath.Join(d, fmt.Sprint("f", i))
		_ = os.WriteFile(p, nil, 0o644)
		paths = append(paths, p)
	}
	errs := MoveAll(paths, func(done int, _ string) bool { return done < 120 })
	for i, err := range errs {
		if stop := i >= 120; errors.Is(err, ErrStopped) != stop || !stop && err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}
	if des, _ := os.ReadDir(bin); len(des) != 120 || calls != 1 {
		t.Errorf("%d in the trash, Finder asked %d times", len(des), calls)
	}
}
