package ui

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/colboycolinmeeks/kooperfile/internal/archive"
	"github.com/colboycolinmeeks/kooperfile/internal/config"
)

// put writes a file, making its folder.
func put(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func body(p string) string { b, _ := os.ReadFile(p); return string(b) }

// packAndMove selects everything on the left and packs it, moving the originals.
func packAndMove(h *harness) {
	h.key(tcell.KeyCtrlA, 0, tcell.ModCtrl)
	h.key(tcell.KeyF5, 0, tcell.ModAlt)
	h.want("Move to archive")
	for i := 0; i < 3; i++ {
		h.key(tcell.KeyDown, 0, 0)
	}
	h.key(tcell.KeyRune, ' ', 0)
	h.key(tcell.KeyEnter, 0, 0)
}

func TestMoveToArchiveStoresLinksAndEmptyFolders(t *testing.T) {
	root := t.TempDir()
	left, right := filepath.Join(root, "l"), filepath.Join(root, "r")
	put(t, filepath.Join(left, "d", "f"), "x")
	put(t, filepath.Join(right, "keep"), "")
	_ = os.Mkdir(filepath.Join(left, "d", "empty"), 0o755)
	if err := os.Symlink("f", filepath.Join(left, "d", "ln")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	h := start(t, left, right, 80, 25)
	packAndMove(h)
	exists(t, filepath.Join(left, "d"), false)
	zips, _ := filepath.Glob(filepath.Join(right, "*.zip"))
	if len(zips) != 1 {
		t.Fatalf("archives: %v\n%s", zips, h.dump())
	}
	out := filepath.Join(root, "out")
	if n, err := archive.Extract(zips[0], out); n != 2 || err != nil {
		t.Fatalf("unpack = %d, %v", n, err)
	}
	if to, _ := os.Readlink(filepath.Join(out, "d", "ln")); to != "f" {
		t.Errorf("link = %q", to)
	}
	exists(t, filepath.Join(out, "d", "empty"), true)
}

func TestPackNames(t *testing.T) {
	d := t.TempDir()
	var paths []string
	for _, n := range []string{"a.txt", "a.md", "A.txt.x", "b.c", ".rc"} {
		paths = append(paths, filepath.Join(d, n))
	}
	var got []string
	for _, p := range packNames(d, paths, "zip") {
		got = append(got, filepath.Base(p))
	}
	if s := strings.Join(got, " "); s != "a.txt.zip a.md.zip A.txt(2).zip b.zip .rc.zip" {
		t.Errorf("names: %s", s)
	}
}

func TestMirrorNeverDeletesWhatItCouldNotCompare(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder that cannot be read")
	}
	root := t.TempDir()
	l, r := filepath.Join(root, "l"), filepath.Join(root, "r")
	put(t, filepath.Join(l, "sub", "good"), "x")
	put(t, filepath.Join(r, "sub", "good"), "x")
	put(t, filepath.Join(l, "new"), "n")
	put(t, filepath.Join(r, "extra"), "e")
	locked := filepath.Join(l, "sub")
	_ = os.Chmod(locked, 0)
	defer func() { _ = os.Chmod(locked, 0o755) }()
	h := start(t, l, r, 80, 25)
	h.key(tcell.KeyRune, 's', tcell.ModAlt)
	h.key(tcell.KeyRight, 0, 0) // both ways -> left to right
	h.key(tcell.KeyDown, 0, 0)
	h.key(tcell.KeyDown, 0, 0)
	h.key(tcell.KeyRune, ' ', 0) // mirror
	h.want("[x] Delete what is not")
	h.want("< Left → Right >")
	h.key(tcell.KeyEnter, 0, 0)
	h.want("1 items could not be read")
	h.key(tcell.KeyRune, 'y', 0)
	h.want("1 of 1 steps ticked")
	h.key(tcell.KeyEnter, 0, 0)
	h.want("Synchronized: 1 steps done")
	exists(t, filepath.Join(r, "new"), true)
	exists(t, filepath.Join(r, "extra"), true)
	exists(t, filepath.Join(r, "sub", "good"), true)
}

func TestSyncConflictLetsTheUserChoose(t *testing.T) {
	root := t.TempDir()
	l, r := filepath.Join(root, "l"), filepath.Join(root, "r")
	put(t, filepath.Join(l, "f"), "left")
	put(t, filepath.Join(r, "f"), "right side")
	now := time.Now()
	for _, d := range []string{l, r} {
		_ = os.Chtimes(filepath.Join(d, "f"), now, now)
	}
	h := start(t, l, r, 100, 25)
	h.key(tcell.KeyRune, 's', tcell.ModAlt)
	h.key(tcell.KeyEnter, 0, 0)
	h.want("[ ] → f  (conflict")
	h.want("0 of 1 steps ticked")
	h.key(tcell.KeyLeft, 0, 0)
	h.want("[x] ← f  (conflict")
	h.key(tcell.KeyEnter, 0, 0)
	h.want("Synchronized: 1 steps done")
	if got := body(filepath.Join(l, "f")); got != "right side" {
		t.Errorf("left copy = %q", got)
	}
}

func TestCopyThroughLinkIntoItselfIsRefused(t *testing.T) {
	root := t.TempDir()
	put(t, filepath.Join(root, "l", "a", "f"), "x")
	if err := os.Symlink(filepath.Join(root, "l", "a"), filepath.Join(root, "r")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	h := start(t, filepath.Join(root, "l"), filepath.Join(root, "r"), 80, 25)
	for _, move := range []tcell.Key{tcell.KeyF5, tcell.KeyF6} {
		h.key(tcell.KeyCtrlA, 0, tcell.ModCtrl)
		h.key(move, 0, tcell.ModShift)
		h.want("into itself")
		h.key(tcell.KeyEnter, 0, 0)
	}
	exists(t, filepath.Join(root, "l", "a", "a"), false)
	exists(t, filepath.Join(root, "l", "a", "f"), true)
}

func TestMultiRenameCaseClash(t *testing.T) {
	d := t.TempDir()
	put(t, filepath.Join(d, "a.txt"), "low")
	_, err := os.Lstat(filepath.Join(d, "A.TXT"))
	ignoresCase := err == nil
	if !ignoresCase {
		put(t, filepath.Join(d, "A.TXT"), "up")
	}
	o := defaultRename()
	o.caseMode = 2
	_, err = (&App{}).renamePlan([]string{filepath.Join(d, "a.txt")}, o)
	if ignoresCase && err != nil {
		t.Errorf("case-only rename refused: %v", err)
	}
	if !ignoresCase && err == nil {
		t.Error("renaming over another file should be refused")
	}
}

func TestFileListAsksBeforeReplacing(t *testing.T) {
	left, right := fixture(t)
	list := filepath.Join(right, "filelist.txt")
	put(t, list, "mine")
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyEscape, 0, 0)
	h.key(tcell.KeyRight, 0, 0)
	h.key(tcell.KeyRight, 0, 0)
	h.typeText("m") // Folder > Make folder/file list
	h.want("Write the list to:")
	h.key(tcell.KeyEnter, 0, 0)
	h.want("filelist.txt exists. Replace it?")
	h.key(tcell.KeyRune, 'n', 0)
	if got := body(list); got != "mine" {
		t.Errorf("list = %q", got)
	}
}

func TestOptionsAreNotSaved(t *testing.T) {
	cfg := config.Default()
	cfg.SetPath(filepath.Join(t.TempDir(), "kf.json"))
	scr := tcell.NewSimulationScreen("UTF-8")
	if err := scr.Init(); err != nil {
		t.Fatal(err)
	}
	defer scr.Fini()
	d := t.TempDir()
	a := New(scr, cfg, Options{Left: d, Right: d, Scheme: config.SchemeMono, Display: config.DisplayClassic})
	saved := func() *config.Config {
		t.Helper()
		if err := a.saveConfig(); err != nil {
			t.Fatal(err)
		}
		c, err := config.Load(cfg.File())
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if c := saved(); !a.th.Mono || c.Scheme != config.SchemeClassic || c.Display != config.DisplayFull {
		t.Errorf("options leaked into the settings: %s %s", c.Scheme, c.Display)
	}
	a.setScheme(config.SchemeANSI) // a choice in the menus is saved
	if c := saved(); c.Scheme != config.SchemeANSI || c.Display != config.DisplayFull {
		t.Errorf("saved %s %s", c.Scheme, c.Display)
	}
}

func TestSizeWarning(t *testing.T) {
	const gb = 1 << 30
	for _, c := range []struct {
		total, size int64
		free        uint64
		want        string
	}{
		{5 * gb, 1 * gb, 10 * gb, ""},
		{5 * gb, 1 * gb, 0, ""},
		{gb / 2, 1000, 10 * gb, ""}, // packs well, but is small
		{5 * gb, 1 * gb, 2 * gb, "is free"},
		{5 * gb, 1 << 20, 10 * gb, "fill the disk"},
	} {
		if got := sizeWarning(c.total, c.size, c.free); (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("sizeWarning(%d, %d, %d) = %q", c.total, c.size, c.free, got)
		}
	}
}

func TestBombIsNotUnpackedByEnter(t *testing.T) {
	root := t.TempDir()
	left, right := filepath.Join(root, "l"), filepath.Join(root, "r")
	put(t, filepath.Join(right, "keep"), "")
	_ = os.Mkdir(left, 0o755)
	// A damaged tar.gz whose only member claims a petabyte.
	f, err := os.Create(filepath.Join(left, "bomb.tar.gz"))
	if err != nil {
		t.Fatal(err)
	}
	zw := gzip.NewWriter(f)
	_ = tar.NewWriter(zw).WriteHeader(&tar.Header{Name: "big", Mode: 0o644, Size: 1 << 50, Typeflag: tar.TypeReg})
	_, _ = io.WriteString(zw, "data")
	zw.Close()
	f.Close()
	h := start(t, left, right, 120, 25)
	h.key(tcell.KeyF6, 0, tcell.ModAlt)
	h.want("Unpack to:")
	h.key(tcell.KeyEnter, 0, 0)
	h.want("Unpack it anyway?")
	h.want("(Enter = no)")
	h.key(tcell.KeyEnter, 0, 0)
	h.want("Canceled after 0 files")
	exists(t, filepath.Join(right, "big"), false)
}
