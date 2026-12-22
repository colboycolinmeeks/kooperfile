package ui

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/colboycolinmeeks/kooperfile/internal/archive"
	"github.com/colboycolinmeeks/kooperfile/internal/config"
)

func (h *harness) undo() { h.key(tcell.KeyCtrlZ, 0, tcell.ModCtrl) }

func TestUndoRename(t *testing.T) {
	d := t.TempDir()
	put(t, filepath.Join(d, "a.txt"), "A")
	h := start(t, d, d, 80, 25)
	h.undo()
	h.want("Nothing to undo")
	h.key(tcell.KeyF2, 0, 0)
	h.typeText("b")
	h.key(tcell.KeyEnter, 0, 0)
	exists(t, filepath.Join(d, "b.txt"), true)
	h.undo()
	h.want("Undo the rename of a.txt?")
	h.key(tcell.KeyEnter, 0, 0)
	h.want("Undone: 1 items put back")
	if body(filepath.Join(d, "a.txt")) != "A" {
		t.Error("a.txt is not back")
	}
	exists(t, filepath.Join(d, "b.txt"), false)
}

func TestUndoNeverOverwrites(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"1", "2", "3"} {
		put(t, filepath.Join(d, n), n)
	}
	h := start(t, d, d, 80, 25)
	p := func(n string) string { return filepath.Join(d, n) }
	// A chain: 1 -> 2 -> 3 -> 4, and then someone makes a new 1.
	for _, r := range [][2]string{{"3", "4"}, {"2", "3"}, {"1", "2"}} {
		_ = os.Rename(p(r[0]), p(r[1]))
	}
	put(t, p("1"), "new")
	h.app.undo = []undoStep{{what: "test", rename: true, items: [][2]string{{p("1"), p("2")}, {p("2"), p("3")}, {p("3"), p("4")}}}}
	h.undo()
	h.key(tcell.KeyEnter, 0, 0)
	h.want("1 exists again")
	h.key(tcell.KeyEscape, 0, 0)
	got := ""
	for _, n := range []string{"1", "2", "3", "4"} {
		got += n + "=" + body(p(n)) + " "
	}
	if got != "1=new 2=1 3=2 4=3 " { // nothing could move without replacing a file
		t.Errorf("after undo: %s", got)
	}
}

func TestUndoMultiRenameSwap(t *testing.T) {
	d := t.TempDir()
	a, b := filepath.Join(d, "a"), filepath.Join(d, "b")
	put(t, a, "was b")
	put(t, b, "was a")
	h := start(t, d, d, 80, 25)
	h.app.undo = []undoStep{{what: "swap", rename: true, items: [][2]string{{a, b}, {b, a}}}}
	h.undo()
	h.key(tcell.KeyEnter, 0, 0)
	h.want("Undone: 2 items")
	if body(a) != "was a" || body(b) != "was b" {
		t.Errorf("a=%q b=%q", body(a), body(b))
	}
}

func TestUndoMoveIntoExistingFolder(t *testing.T) {
	root := t.TempDir()
	l, r := filepath.Join(root, "l"), filepath.Join(root, "r")
	put(t, filepath.Join(l, "d", "sub", "x"), "x")
	put(t, filepath.Join(l, "d", "same"), "mine")
	put(t, filepath.Join(r, "d", "same"), "theirs")
	put(t, filepath.Join(r, "d", "own"), "own")
	h := start(t, l, r, 80, 25)
	h.key(tcell.KeyCtrlA, 0, tcell.ModCtrl)
	h.key(tcell.KeyF6, 0, tcell.ModShift)
	h.want("Overwrite")
	h.key(tcell.KeyRune, 'y', 0)
	exists(t, filepath.Join(l, "d"), false)
	h.undo()
	h.want("Undo the move of d?")
	h.want("1 replaced files stay lost")
	h.key(tcell.KeyEnter, 0, 0)
	h.want("Undone: 2 items put back")
	if body(filepath.Join(l, "d", "sub", "x")) != "x" || body(filepath.Join(l, "d", "same")) != "mine" {
		t.Error("the files are not back")
	}
	exists(t, filepath.Join(r, "d", "sub"), false)
	if body(filepath.Join(r, "d", "own")) != "own" {
		t.Error("undo took a file that was there before")
	}
}

// arcFixture has l/a.zip with docs/deep/x.txt, docs/y.txt and top.txt.
func arcFixture(t *testing.T) (l, r, arc string) {
	root := t.TempDir()
	l, r = filepath.Join(root, "l"), filepath.Join(root, "r")
	src := filepath.Join(root, "src")
	put(t, filepath.Join(src, "docs", "deep", "x.txt"), "deep text")
	put(t, filepath.Join(src, "docs", "y.txt"), "why")
	put(t, filepath.Join(src, "top.txt"), "top")
	put(t, filepath.Join(r, "new.txt"), "new")
	_ = os.MkdirAll(l, 0o755)
	srcs, _, err := archive.Collect(src, []string{filepath.Join(src, "docs"), filepath.Join(src, "top.txt")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	arc = filepath.Join(l, "a.zip")
	if _, err := archive.Create(arc, archive.Zip, srcs, archive.Monitor{}); err != nil {
		t.Fatal(err)
	}
	return l, r, arc
}

func members(t *testing.T, arc string) string {
	t.Helper()
	items, err := archive.List(arc)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, it := range items {
		out = append(out, it.Name)
	}
	return strings.Join(out, " ")
}

func TestBrowseArchiveInPanel(t *testing.T) {
	l, r, arc := arcFixture(t)
	h := start(t, l, r, 80, 25)
	h.key(tcell.KeyEnter, 0, 0)
	if h.app.cur().Dir != arc {
		t.Fatalf("Dir = %s", h.app.cur().Dir)
	}
	h.want("top     .txt")
	h.want("docs")
	h.key(tcell.KeyF3, 0, 0)
	h.want("top")
	h.want("a.zip : top.txt")
	h.key(tcell.KeyEscape, 0, 0)

	for _, k := range []tcell.Key{tcell.KeyF2, tcell.KeyF4, tcell.KeyF7} { // need real files
		h.key(k, 0, 0)
		h.want("Not possible inside an archive")
		h.app.message = ""
	}

	h.key(tcell.KeyRight, 0, 0)
	h.key(tcell.KeyDown, 0, 0)
	h.key(tcell.KeyF5, 0, tcell.ModShift) // the folder docs
	h.want("2 files copied")
	if body(filepath.Join(r, "docs", "deep", "x.txt")) != "deep text" {
		t.Error("docs was not copied whole")
	}
	h.key(tcell.KeyEnter, 0, 0) // into docs
	h.key(tcell.KeyLeft, 0, 0)
	h.want("y       .txt")
	h.key(tcell.KeyF5, 0, tcell.ModShift) // y.txt goes to r, not r/docs
	h.want("1 files copied")
	exists(t, filepath.Join(r, "y.txt"), true)

	put(t, filepath.Join(r, "y.txt"), "keep")
	h.key(tcell.KeyF5, 0, tcell.ModShift)
	h.want("y.txt exists. Replace it?")
	h.key(tcell.KeyEnter, 0, 0)
	h.want("0 files copied")
	if body(filepath.Join(r, "y.txt")) != "keep" {
		t.Error("Enter replaced the file")
	}

	h.key(tcell.KeyF6, 0, tcell.ModShift)
	h.want("Not possible inside an archive")
	h.key(tcell.KeyBackspace2, 0, 0)
	h.key(tcell.KeyBackspace2, 0, 0)
	if p := h.app.cur(); p.Dir != l || p.arc != nil {
		t.Errorf("left the archive to %s", p.Dir)
	}
	if f, _ := h.app.cur().curFile(); f.Name != "a.zip" {
		t.Errorf("cursor on %q", f.Name)
	}
}

func TestCopyIntoAndDeleteFromArchive(t *testing.T) {
	l, r, arc := arcFixture(t)
	put(t, filepath.Join(r, "sub", "s.txt"), "s")
	h := start(t, l, r, 100, 25)
	h.key(tcell.KeyEnter, 0, 0)
	h.key(tcell.KeyRight, 0, 0)
	h.key(tcell.KeyDown, 0, 0)
	h.key(tcell.KeyEnter, 0, 0) // into docs
	h.key(tcell.KeyTab, 0, 0)
	h.key(tcell.KeyCtrlA, 0, tcell.ModCtrl)
	h.key(tcell.KeyF5, 0, 0) // with the dialog
	h.want("a.zip")
	h.key(tcell.KeyEnter, 0, 0)
	h.want("2 files copied")
	if got := members(t, arc); !strings.HasSuffix(got, "docs/sub/s.txt docs/new.txt") {
		t.Errorf("members: %s", got)
	}
	h.key(tcell.KeyF6, 0, tcell.ModShift)
	h.want("not moved")
	h.key(tcell.KeyEscape, 0, 0)
	exists(t, filepath.Join(r, "new.txt"), true)

	h.key(tcell.KeyTab, 0, 0)
	h.key(tcell.KeyCtrlA, 0, tcell.ModCtrl) // everything in docs
	h.key(tcell.KeyDelete, 0, 0)
	h.want("Delete 4 items from a.zip?")
	h.key(tcell.KeyEnter, 0, 0) // no
	if !strings.Contains(members(t, arc), "docs/y.txt") {
		t.Fatal("Enter deleted")
	}
	h.key(tcell.KeyDelete, 0, 0)
	h.key(tcell.KeyRune, 'y', 0)
	h.want("deleted from the archive")
	if got := members(t, arc); got != "top.txt" {
		t.Errorf("members: %s", got)
	}
	if h.app.cur().Dir != arc { // docs went with its last file
		t.Errorf("Dir = %s", h.app.cur().Dir)
	}
}

func TestTestAndUpdateArchive(t *testing.T) {
	l, r, arc := arcFixture(t)
	h := start(t, l, r, 100, 25)
	h.app.cmds["refresh"].run = h.app.testArchives
	h.key(tcell.KeyCtrlR, 0, tcell.ModCtrl)
	h.want("No errors: 3 files in 1 archive(s)")

	h.key(tcell.KeyTab, 0, 0)
	h.app.cmds["refresh"].run = h.app.updateArchive
	h.key(tcell.KeyCtrlR, 0, tcell.ModCtrl)
	h.want("Update archive")
	h.want("a.zip") // the archive under the other cursor
	h.key(tcell.KeyEnter, 0, 0)
	h.want("1 files updated in a.zip")
	h.key(tcell.KeyCtrlR, 0, tcell.ModCtrl)
	h.key(tcell.KeyEnter, 0, 0)
	h.want("up to date")
	if got := members(t, arc); !strings.HasSuffix(got, " new.txt") {
		t.Errorf("members: %s", got)
	}
}

func TestPermissionsDialog(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix permissions")
	}
	d := t.TempDir()
	put(t, filepath.Join(d, "a"), "")
	put(t, filepath.Join(d, "b"), "")
	_ = os.Chmod(filepath.Join(d, "b"), 0o600)
	perm := func(n string) os.FileMode { fi, _ := os.Stat(filepath.Join(d, n)); return fi.Mode().Perm() }
	h := start(t, d, d, 80, 25)
	h.key(tcell.KeyRune, 'p', tcell.ModAlt)
	h.want("rw-r--r-- → rw-r--r--")
	h.key(tcell.KeyDown, 0, 0)
	h.key(tcell.KeyRight, 0, 0) // owner rw- to rwx
	h.want("0744")
	h.key(tcell.KeyUp, 0, 0)
	h.key(tcell.KeyCtrlU, 0, tcell.ModCtrl)
	h.typeText("go=")
	h.want("rw-r--r-- → rw-------")
	h.key(tcell.KeyEnter, 0, 0)
	if perm("a") != 0o600 {
		t.Errorf("a = %o", perm("a"))
	}
	h.key(tcell.KeyCtrlA, 0, tcell.ModCtrl)
	h.key(tcell.KeyRune, 'p', tcell.ModAlt)
	h.want("(unchanged)")
	h.typeText("+x")
	h.key(tcell.KeyEnter, 0, 0)
	h.want("Permissions of 2 items changed")
	if perm("a") != 0o711 || perm("b") != 0o711 {
		t.Errorf("a = %o, b = %o", perm("a"), perm("b"))
	}
}

func TestHistoryIsKept(t *testing.T) {
	d := t.TempDir()
	sub := filepath.Join(d, "sub")
	put(t, filepath.Join(sub, "f"), "needle")
	cfgFile := filepath.Join(t.TempDir(), "kf.json")
	session := func(keep bool, use func(h *harness)) {
		scr := tcell.NewSimulationScreen("UTF-8")
		if err := scr.Init(); err != nil {
			t.Fatal(err)
		}
		scr.SetSize(80, 25)
		cfg := config.Default()
		cfg.SetPath(cfgFile)
		cfg.SaveHistory = keep
		h := &harness{t: t, scr: scr, cfg: cfg, err: make(chan error, 1)}
		h.app = New(scr, cfg, Options{Left: d, Right: d})
		go func() { h.err <- h.app.Run() }()
		h.app.Sync()
		use(h)
		h.app.Quit()
		<-h.err
		scr.Fini()
	}
	file := filepath.Join(filepath.Dir(cfgFile), "history.json")
	session(true, func(h *harness) {
		h.key(tcell.KeyCtrlSpace, 0, tcell.ModCtrl)
		h.typeText("cd sub")
		h.key(tcell.KeyEnter, 0, 0)
		if !strings.Contains(body(file), "cd sub") {
			t.Error("not saved at once") // closing the window kills kf
		}
		h.key(tcell.KeyCtrlF, 0, tcell.ModCtrl)
		for i := 0; i < 3; i++ {
			h.key(tcell.KeyDown, 0, 0)
		}
		h.typeText("needle")
		h.key(tcell.KeyEnter, 0, 0)
		h.key(tcell.KeyEscape, 0, 0)
	})
	if fi, err := os.Stat(file); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("history file: %v, %v", fi, err)
	}
	session(true, func(h *harness) {
		h.key(tcell.KeyCtrlSpace, 0, tcell.ModCtrl)
		h.key(tcell.KeyUp, 0, 0)
		h.want("cd sub")
		h.key(tcell.KeyEscape, 0, 0)
		h.key(tcell.KeyCtrlF, 0, tcell.ModCtrl)
		for i := 0; i < 3; i++ {
			h.key(tcell.KeyDown, 0, 0)
		}
		h.typeText("other")
		h.key(tcell.KeyCtrlP, 0, tcell.ModCtrl)
		h.want("needle")
		h.key(tcell.KeyCtrlN, 0, tcell.ModCtrl)
		h.want("other")
		h.key(tcell.KeyEscape, 0, 0)
		h.key(tcell.KeyLeft, 0, tcell.ModAlt)
		if h.app.cur().Dir != sub {
			t.Errorf("Alt+Left went to %s", h.app.cur().Dir)
		}
	})
	session(false, func(h *harness) {})
	exists(t, file, false)
}

func TestMergeHistory(t *testing.T) {
	got := strings.Join(mergeHistory([]string{"a", "b", "c"}, []string{"b", "d", "b"}, 3), " ")
	if got != "c d b" {
		t.Errorf("merged: %s", got)
	}
}
