package comments

import (
	"os"
	"path/filepath"
	"testing"
)

func open(t *testing.T, p string) *Store {
	t.Helper()
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestDamagedFileIsKept(t *testing.T) {
	p := filepath.Join(t.TempDir(), "comments.json")
	for i, bad := range []string{`{"a": "b`, `[1]`} {
		if err := os.WriteFile(p, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := Open(p)
		if err == nil {
			t.Fatal("damage not reported")
		}
		if err := s.Set("/x", "new"); err != nil {
			t.Fatal(err)
		}
		aside := p + ".damaged-" + string(rune('1'+i))
		if b, _ := os.ReadFile(aside); string(b) != bad {
			t.Errorf("%s = %q", aside, b)
		}
		if got := open(t, p).Get("/x"); got != "new" {
			t.Errorf("saved comment = %q", got)
		}
	}
}

func TestUnreadableFileIsNotReplaced(t *testing.T) {
	p := filepath.Join(t.TempDir(), "comments.json")
	if err := os.Mkdir(p, 0o755); err != nil { // reading a folder fails
		t.Fatal(err)
	}
	s, err := Open(p)
	if err == nil {
		t.Fatal("error not reported")
	}
	if s.Set("/x", "new") == nil {
		t.Error("saving should be refused")
	}
}

func TestMoveAndDeleteFolders(t *testing.T) {
	root := t.TempDir()
	at := func(s string) string { return filepath.Join(root, filepath.FromSlash(s)) }
	p := at("comments.json")
	s := open(t, p)
	for _, n := range []string{"dir", "dir/sub/f", "dir2/f", "a", "b"} {
		if err := s.Set(at(n), n); err != nil {
			t.Fatal(err)
		}
	}
	// A folder with its contents, and a swap, all at once.
	err := s.Move([2]string{at("dir"), at("new")}, [2]string{at("a"), at("b")}, [2]string{at("b"), at("a")})
	if err != nil {
		t.Fatal(err)
	}
	s = open(t, p)
	for n, want := range map[string]string{"new": "dir", "new/sub/f": "dir/sub/f", "dir2/f": "dir2/f", "a": "b", "b": "a", "dir": "", "dir/sub/f": ""} {
		if got := s.Get(at(n)); got != want {
			t.Errorf("%s: %q, want %q", n, got, want)
		}
	}
	if err := s.Delete(at("new")); err != nil {
		t.Fatal(err)
	}
	if s.Get(at("new")) != "" || s.Get(at("new/sub/f")) != "" || s.Get(at("dir2/f")) == "" {
		t.Error("wrong comments deleted")
	}
}

func TestReplace(t *testing.T) {
	p := filepath.Join(t.TempDir(), "comments.json")
	s := open(t, p)
	_ = s.Set("/old", "o")
	if s.Replace([]byte("nonsense")) == nil || s.Get("/old") != "o" {
		t.Error("a damaged backup should change nothing")
	}
	if err := s.Replace([]byte(`{"/new":"n"}`)); err != nil {
		t.Fatal(err)
	}
	_ = s.Set("/more", "m")
	if s = open(t, p); s.Get("/new") != "n" || s.Get("/old") != "" || s.Get("/more") != "m" {
		t.Error("restored comments lost")
	}
}
