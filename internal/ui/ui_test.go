package ui

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/colboycolinmeeks/kooperfile/internal/config"
	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

// fixture builds a directory that looks like the original C:\STS.
func fixture(t *testing.T) (left, right string) {
	t.Helper()
	root := t.TempDir()
	left = filepath.Join(root, "sts")
	right = filepath.Join(root, "zdir")
	for _, d := range []string{left, right, filepath.Join(left, "zdir")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	when := time.Date(1993, 6, 24, 4, 10, 0, 0, time.Local)
	for name, size := range map[string]int{
		"ASP_NOTE.TXT": 1217, "CHANGES.TXT": 20457, "FILE_ID.DIZ": 417,
		"STS.EXE": 30732, "STS.HLP": 12325, "README.1ST": 5501,
	} {
		p := filepath.Join(left, name)
		if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(p, when, when)
	}
	return left, right
}

type harness struct {
	t   *testing.T
	scr tcell.SimulationScreen
	app *App
	cfg *config.Config
	err chan error
}

func start(t *testing.T, left, right string, w, h int) *harness {
	t.Helper()
	clipboardTools = false
	scr := tcell.NewSimulationScreen("UTF-8")
	if err := scr.Init(); err != nil {
		t.Fatal(err)
	}
	scr.SetSize(w, h)
	cfg := config.Default()
	cfg.SetPath(filepath.Join(t.TempDir(), "kf.json"))
	cfg.UseTrash = false // never touch the real trash from a test
	hs := &harness{t: t, scr: scr, cfg: cfg, err: make(chan error, 1)}
	hs.app = New(scr, cfg, Options{Left: left, Right: right})
	go func() { hs.err <- hs.app.Run() }()
	hs.app.Sync()
	t.Cleanup(func() {
		hs.app.Quit()
		select {
		case <-hs.err:
		case <-time.After(3 * time.Second):
			t.Error("app did not quit")
		}
		scr.Fini()
	})
	return hs
}

func (h *harness) key(k tcell.Key, r rune, m tcell.ModMask) {
	h.scr.InjectKey(k, r, m)
	h.app.Sync()
}

func (h *harness) typeText(s string) {
	for _, r := range s {
		h.key(tcell.KeyRune, r, 0)
	}
}

// screen returns the simulated terminal as text lines.
func (h *harness) screen() []string {
	cells, w, ht := h.scr.GetContents()
	lines := make([]string, ht)
	for y := 0; y < ht; y++ {
		var b strings.Builder
		for x := 0; x < w; x++ {
			r := cells[y*w+x].Runes
			if len(r) == 0 || r[0] == 0 {
				b.WriteByte(' ')
			} else {
				b.WriteString(string(r))
			}
		}
		lines[y] = b.String()
	}
	return lines
}

func (h *harness) contains(s string) bool {
	return strings.Contains(strings.Join(h.screen(), "\n"), s)
}

func (h *harness) dump() string { return strings.Join(h.screen(), "\n") }

func (h *harness) want(s string) {
	h.t.Helper()
	if !h.contains(s) {
		h.t.Fatalf("screen lacks %q:\n%s", s, h.dump())
	}
}

func exists(t *testing.T, p string, want bool) {
	t.Helper()
	if fsys.Exists(p) != want {
		t.Fatalf("exists(%s) = %v, want %v", p, !want, want)
	}
}

func TestMainScreenLayout(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	lines := h.screen()
	if os.Getenv("KF_DUMP") != "" {
		t.Log("\n" + h.dump())
	}
	if !strings.HasPrefix(lines[0], "╔") || !strings.Contains(lines[0], "Volume of") {
		t.Errorf("top border wrong: %q", lines[0])
	}
	// Left side hooked: its frame reaches the centre window (col 45).
	if r := []rune(lines[0]); r[33] != '╦' || r[45] != '╗' || r[46] != '╔' {
		t.Errorf("hook junctions wrong: %q", lines[0])
	}
	if !strings.Contains(lines[1], "Chg. Dir.") {
		t.Errorf("centre header missing: %q", lines[1])
	}
	if !strings.Contains(lines[3], "ASP_NOTE.TXT "+sizeField(1217, 8, false)+"· 06-24-93") {
		t.Errorf("first file line wrong: %q", lines[3])
	}
	if !strings.Contains(lines[4], "CHANGES .TXT "+sizeField(20457, 8, false)+"· 06-24-93") {
		t.Errorf("8.3 alignment wrong: %q", lines[4])
	}
	if !strings.Contains(lines[3], " ..") || !strings.Contains(lines[4], " zdir") {
		t.Errorf("directory window wrong:\n%s\n%s", lines[3], lines[4])
	}
	if strings.Count(lines[20], "sorted by: name/ext.") != 2 {
		t.Errorf("sort labels wrong: %q", lines[20])
	}
	if !strings.Contains(lines[21], "06 files") || !strings.Contains(lines[21], "00 files") {
		t.Errorf("count line wrong: %q", lines[21])
	}
	if !strings.Contains(lines[22], "1,217  04:10") || !strings.Contains(lines[22], "selected") {
		t.Errorf("bottom info wrong: %q", lines[22])
	}
	if !strings.HasPrefix(lines[23], "  File  Edit  Folder  Favorites  View  Tools  Help") {
		t.Errorf("menu bar wrong: %q", lines[23])
	}
	if !strings.HasPrefix(lines[24], "1 HELP  2RENAME 3 VIEW  4 EDIT  5 COPY  6 MOVE  7NEWDIR 8DELETE 9DETAIL 0PANELS") {
		t.Errorf("function keys wrong: %q", lines[24])
	}
}

func TestHookMovesCentre(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyTab, 0, 0)
	if r := []rune(h.screen()[0]); r[33] != '╗' || r[34] != '╔' || r[46] != '╦' {
		t.Errorf("right hook junctions wrong: %q", h.screen()[0])
	}
	h.key(tcell.KeyLeft, 0, 0) // into the centre window
	h.key(tcell.KeyLeft, 0, 0) // across to the left side
	if h.app.hook != 0 || h.app.foc != focusFiles {
		t.Errorf("hook=%d foc=%d, want left files", h.app.hook, h.app.foc)
	}
}

func TestSelectAndCopyWithDialog(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyRune, ' ', 0) // mark ASP_NOTE.TXT
	h.key(tcell.KeyInsert, 0, 0) // mark CHANGES.TXT
	h.want("√")
	h.want("2/7 sel. " + human(1217+20457))
	h.key(tcell.KeyF5, 0, 0)
	h.want("Copy 2 files and 0 folders to:")
	h.want("[ Copy ]")
	h.key(tcell.KeyEnter, 0, 0)
	exists(t, filepath.Join(right, "ASP_NOTE.TXT"), true)
	exists(t, filepath.Join(right, "CHANGES.TXT"), true)
	h.want("2 files copied")
	if len(h.app.cur().Marked) != 0 {
		t.Errorf("copied files should be unselected")
	}
}

func TestOverwriteQuestion(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	if err := os.WriteFile(filepath.Join(right, "ASP_NOTE.TXT"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.key(tcell.KeyF5, 0, tcell.ModShift) // copy without dialog
	h.want("Overwrite")
	h.want("[Y]es  [A]ll  [O]lder all  [N]o  [S]kip all  [R]ename")
	h.key(tcell.KeyRune, 'r', 0) // rename automatically
	exists(t, filepath.Join(right, "ASP_NOTE(2).TXT"), true)
	if b, _ := os.ReadFile(filepath.Join(right, "ASP_NOTE.TXT")); string(b) != "keep" {
		t.Errorf("original was overwritten")
	}
}

func TestDeleteFileAndFolder(t *testing.T) {
	left, right := fixture(t)
	if err := os.WriteFile(filepath.Join(left, "zdir", "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyDelete, 0, 0)
	h.want("Delete ASP_NOTE.TXT?")
	h.want("Delete permanently") // use_trash is off in tests
	h.key(tcell.KeyEnter, 0, 0)
	exists(t, filepath.Join(left, "ASP_NOTE.TXT"), false)
	h.key(tcell.KeyRight, 0, 0) // centre window
	h.key(tcell.KeyDown, 0, 0)  // zdir
	h.key(tcell.KeyDelete, 0, tcell.ModShift)
	h.want("Folders are deleted with everything in them.")
	h.key(tcell.KeyEnter, 0, 0)
	exists(t, filepath.Join(left, "zdir"), false)
}

func TestChangeDirAndHistory(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyRight, 0, 0) // into the centre window
	h.key(tcell.KeyDown, 0, 0)  // zdir
	h.key(tcell.KeyEnter, 0, 0)
	if got := h.app.cur().Dir; got != filepath.Join(left, "zdir") {
		t.Fatalf("dir = %s", got)
	}
	h.key(tcell.KeyBackspace2, 0, 0)
	if got := h.app.cur().Dir; got != left {
		t.Fatalf("after Backspace dir = %s", got)
	}
	h.key(tcell.KeyLeft, 0, tcell.ModAlt) // back
	if got := h.app.cur().Dir; got != filepath.Join(left, "zdir") {
		t.Errorf("Alt+Left should go back to zdir, got %s", got)
	}
	h.key(tcell.KeyRight, 0, tcell.ModAlt) // forward
	if got := h.app.cur().Dir; got != left {
		t.Errorf("Alt+Right should go forward, got %s", got)
	}
}

func TestRenameKeepsExtension(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyF2, 0, 0)
	h.want("Rename ASP_NOTE.TXT to:")
	h.key(tcell.KeyRight, 0, 0) // drop the selection, cursor before ".TXT"
	h.typeText("S")
	h.key(tcell.KeyEnter, 0, 0)
	exists(t, filepath.Join(left, "ASP_NOTES.TXT"), true)
}

func TestRenameSelectsName(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyF2, 0, 0)
	h.typeText("NEW") // replaces "ASP_NOTE", keeps ".TXT"
	h.key(tcell.KeyEnter, 0, 0)
	exists(t, filepath.Join(left, "NEW.TXT"), true)

	h.key(tcell.KeyF2, 0, 0)
	h.key(tcell.KeyLeft, 0, 0) // start of the name, selection dropped
	h.typeText("A")
	h.key(tcell.KeyEnter, 0, 0)
	exists(t, filepath.Join(left, "ANEW.TXT"), true)

	h.key(tcell.KeyF2, 0, 0)
	h.want("[ Cancel ]")
	h.typeText("X")
	h.key(tcell.KeyEscape, 0, 0)
	exists(t, filepath.Join(left, "ANEW.TXT"), true)
	if h.contains("[ Cancel ]") {
		t.Errorf("the dialog should be gone:\n%s", h.dump())
	}
}

func TestEditSelection(t *testing.T) {
	e := newEdit("/x/report.final.pdf", false)
	e.selectRange(nameSel("/x/report.final.pdf"))
	if e.selA != 3 || e.selB != 15 {
		t.Fatalf("selection = %d..%d", e.selA, e.selB)
	}
	e.key(tcell.NewEventKey(tcell.KeyBackspace2, 0, 0))
	if e.String() != "/x/.pdf" || e.pos != 3 {
		t.Errorf("Backspace should remove the selection: %q at %d", e.String(), e.pos)
	}
	if f, to := nameSel("/x/.bashrc"); f != 3 || to != 10 {
		t.Errorf("dot file should be selected whole: %d..%d", f, to)
	}
}

func TestMultiRename(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyRune, ' ', 0)
	h.key(tcell.KeyRune, ' ', 0)
	h.key(tcell.KeyRune, 'm', tcell.ModAlt)
	h.want("Multi rename (2 items)")
	h.want("ASP_NOTE.TXT")
	h.typeText("doc_[C]") // replaces the [N] mask
	h.want("doc_1.TXT")
	h.key(tcell.KeyEnter, 0, 0)
	exists(t, filepath.Join(left, "doc_1.TXT"), true)
	exists(t, filepath.Join(left, "doc_2.TXT"), true)
	exists(t, filepath.Join(left, "CHANGES.TXT"), false)
}

func TestViewerAndHelp(t *testing.T) {
	left, right := fixture(t)
	if err := os.WriteFile(filepath.Join(left, "AAA.TXT"), []byte("hello\nworld\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyCtrlR, 0, 0)
	h.key(tcell.KeyF3, 0, 0)
	h.want("world")
	h.key(tcell.KeyF1, 0, 0) // hex in the viewer
	h.want("00000000  68 65 6C 6C 6F")
	h.key(tcell.KeyEscape, 0, 0)
	h.key(tcell.KeyF1, 0, 0)
	h.want("KOOPER FILE")
	h.key(tcell.KeyEscape, 0, 0)
}

func TestMenuBar(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyEscape, 0, 0)
	h.want("Copy with dialog...")
	h.want("Shift+F5")
	h.key(tcell.KeyRight, 0, 0)
	h.want("Select group...")
	h.key(tcell.KeyLeft, 0, 0)
	h.key(tcell.KeyLeft, 0, 0) // wraps round to Help
	h.want("Keyboard shortcuts")
	h.typeText("k") // hot letter
	h.want("Copy with dialog")
	h.want("F5")
	h.key(tcell.KeyEscape, 0, 0)
	if h.contains("Keyboard shortcuts") {
		t.Errorf("Esc should close the list")
	}
}

func TestSortKeys(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyF6, 0, tcell.ModCtrl)
	if p := h.app.cur(); p.Sort != fsys.SortSize || p.Files[0].Name != "STS.EXE" {
		t.Errorf("Ctrl+F6 should sort by size, largest first: %v %s", p.Sort, p.Files[0].Name)
	}
	h.key(tcell.KeyF6, 0, tcell.ModCtrl)
	if p := h.app.cur(); !p.Reverse || p.Files[0].Name != "FILE_ID.DIZ" {
		t.Errorf("Ctrl+F6 again should reverse: %v %s", p.Reverse, p.Files[0].Name)
	}
	h.want("(rev)")
}

// Ctrl+O reaches the sort orders where macOS keeps Ctrl+F3..F6.
func TestSortMenu(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyCtrlO, 0, tcell.ModCtrl)
	h.want("Reverse order")
	h.typeText("e")
	if p := h.app.cur(); p.Sort != fsys.SortExt || p.Files[0].Name != "README.1ST" {
		t.Errorf("Ctrl+O, E should sort by extension: %v %s", p.Sort, p.Files[0].Name)
	}
	if h.contains("Reverse order") {
		t.Errorf("choosing an order should close the menu")
	}
}

// Selected items, the cursor and the two together each have a background
// of their own in every scheme.
func TestSelectionStandsOut(t *testing.T) {
	for _, scheme := range []string{config.SchemeClassic, config.SchemeANSI, config.SchemeMono} {
		for i, s := range NewTheme(scheme).Side {
			bg := func(st tcell.Style) tcell.Color { _, b, _ := st.Decompose(); return b }
			if bg(s.Marked) == bg(s.Text) || bg(s.Marked) == bg(s.Cursor) {
				t.Errorf("%s side %d: selected items need their own background", scheme, i)
			}
			if s.MarkedCursor == s.Cursor || s.MarkedCursor == s.Marked {
				t.Errorf("%s side %d: the cursor on a selected item looks like another state", scheme, i)
			}
			if scheme != config.SchemeMono && bg(s.MarkedCursor) == bg(s.Cursor) {
				t.Errorf("%s side %d: the cursor hides that an item is selected", scheme, i)
			}
		}
	}
}

// Space selects the file a quick search found, and ends the search.
func TestSpaceMarksDuringQuickSearch(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	h.typeText("ch")
	h.want("search: ch_")
	h.typeText(" ")
	p := h.app.cur()
	if !p.Marked["CHANGES.TXT"] || len(p.Marked) != 1 {
		t.Errorf("Space should mark CHANGES.TXT: %v", p.Marked)
	}
	if f, _ := p.curFile(); f.Name != "FILE_ID.DIZ" {
		t.Errorf("Space should move down, cursor on %s", f.Name)
	}
	if h.app.finding {
		t.Errorf("Space should end the quick search")
	}
	h.typeText(" ")
	if !p.Marked["FILE_ID.DIZ"] {
		t.Errorf("a second Space should mark the next file: %v", p.Marked)
	}
}

func TestQuickSearchAndFilter(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	h.typeText("re")
	if f, _ := h.app.cur().curFile(); f.Name != "README.1ST" {
		t.Errorf("quick search landed on %s", f.Name)
	}
	h.want("search: re_")
	h.key(tcell.KeyEscape, 0, 0) // closes the search, not a menu
	if h.contains("Copy with dialog") {
		t.Fatalf("Esc during quick search opened the menu")
	}
	h.key(tcell.KeyCtrlY, 0, 0)
	h.typeText("txt")
	h.want("02/06 files")
	h.key(tcell.KeyEnter, 0, 0)
	h.want("quick filter: txt")
	h.key(tcell.KeyCtrlY, 0, 0)
	h.key(tcell.KeyCtrlU, 0, 0) // clear the line
	h.key(tcell.KeyEnter, 0, 0)
	h.want("06 files")
}

func TestSelectGroupAndInvert(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyRune, '+', 0)
	h.want("Select group")
	h.typeText("*.txt;*.diz")
	h.key(tcell.KeyEnter, 0, 0)
	if n := len(h.app.cur().Marked); n != 3 {
		t.Fatalf("%d selected, want 3", n)
	}
	h.key(tcell.KeyRune, '*', 0)
	if n := len(h.app.cur().Marked); n != 4 {
		t.Errorf("after invert %d selected, want 4 (3 files + zdir)", n)
	}
}

func TestNewFolders(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyF7, 0, 0)
	h.typeText("a|b/c")
	h.key(tcell.KeyEnter, 0, 0)
	exists(t, filepath.Join(left, "a"), true)
	exists(t, filepath.Join(left, "b", "c"), true)
	if d, _ := h.app.cur().curDir(); d.Name != "a" || h.app.foc != focusDirs {
		t.Errorf("cursor should be on the new folder, is on %q", d.Name)
	}
}

func TestPackAndBrowse(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyRune, ' ', 0)
	h.key(tcell.KeyRune, ' ', 0)
	h.key(tcell.KeyF5, 0, tcell.ModAlt)
	h.want("Pack")
	h.key(tcell.KeyEnter, 0, 0)
	zip := filepath.Join(right, "sts.zip")
	exists(t, zip, true)
	h.key(tcell.KeyTab, 0, 0)
	h.key(tcell.KeyEnter, 0, 0) // Enter on an archive opens it
	h.want("02 files")
	h.want("CHANGES .TXT")
	h.want("1,217  04:10")
	h.key(tcell.KeyBackspace2, 0, 0) // back out, with the cursor on it
	h.key(tcell.KeyF3, 0, 0)         // F3 lists all its files
	h.want("2 files")
	h.want("CHANGES.TXT")
	h.key(tcell.KeyEscape, 0, 0)
	h.key(tcell.KeyF6, 0, tcell.ModAlt) // unpack to the other panel
	h.want("Unpack to:")
	h.key(tcell.KeyDown, 0, 0)
	h.typeText("asp*")
	h.key(tcell.KeyEnter, 0, 0)
	h.want("Files in")
	h.key(tcell.KeyRune, 'y', 0)
	h.want("1 files unpacked")
}

func TestChecksumsCreateAndVerify(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyCtrlK, 0, 0)
	h.want("Create checksums")
	h.key(tcell.KeyEnter, 0, 0)
	sum := filepath.Join(left, "ASP_NOTE.TXT.sha256")
	exists(t, sum, true)
	h.app.cur().fcur = indexOf(h.app.cur().Files, "ASP_NOTE.TXT.sha256", 0)
	h.key(tcell.KeyEnter, 0, 0)
	h.want("all 1 files OK")
	h.key(tcell.KeyEscape, 0, 0)
	if err := os.WriteFile(filepath.Join(left, "ASP_NOTE.TXT"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.key(tcell.KeyEnter, 0, 0)
	h.want("1 of 1 files failed")
	h.want("FAILED   ASP_NOTE.TXT")
}

func TestSearchAndGoTo(t *testing.T) {
	left, right := fixture(t)
	if err := os.WriteFile(filepath.Join(left, "zdir", "notes.md"), []byte("one\nneedle here\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyCtrlF, 0, 0)
	h.want("Containing text:")
	h.key(tcell.KeyTab, 0, 0) // search in
	h.key(tcell.KeyTab, 0, 0) // subfolders
	h.key(tcell.KeyTab, 0, 0) // text
	h.typeText("needle")
	h.key(tcell.KeyEnter, 0, 0)
	h.want("Search results")
	h.want("needle here")
	h.key(tcell.KeyEnter, 0, 0)
	p := h.app.cur()
	if f, _ := p.curFile(); p.Dir != filepath.Join(left, "zdir") || f.Name != "notes.md" {
		t.Errorf("go to: %s %s", p.Dir, f.Name)
	}
}

func TestCompareFoldersSelectsDifferences(t *testing.T) {
	left, right := fixture(t)
	if err := fsys.Copy(filepath.Join(left, "STS.EXE"), filepath.Join(right, "STS.EXE"), nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(right, "NEW.TXT"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyRune, 'v', tcell.ModAlt)
	h.key(tcell.KeyEnter, 0, 0)
	h.want("Selected: 5 on the left, 1 on the right; 1 files are the same")
	if !h.app.panels[1].Marked["NEW.TXT"] || h.app.panels[0].Marked["STS.EXE"] {
		t.Errorf("wrong selection: %v %v", h.app.panels[0].Marked, h.app.panels[1].Marked)
	}
}

func TestSynchronize(t *testing.T) {
	left, right := fixture(t)
	if err := os.WriteFile(filepath.Join(left, "zdir", "deep.txt"), []byte("d"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(right, "ONLY_RIGHT"), []byte("r"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyRune, 's', tcell.ModAlt)
	h.want("Both ways (newer wins)")
	h.key(tcell.KeyEnter, 0, 0)
	h.want("8 of 8 steps ticked")
	h.want("[x] ← ONLY_RIGHT")
	h.key(tcell.KeyEnter, 0, 0)
	exists(t, filepath.Join(right, "zdir", "deep.txt"), true)
	exists(t, filepath.Join(left, "ONLY_RIGHT"), true)
	h.want("Synchronized: 8 steps done")
}

func TestOnePanelAndQuickView(t *testing.T) {
	left, right := fixture(t)
	if err := os.WriteFile(filepath.Join(left, "AAA.TXT"), []byte("preview me\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyCtrlR, 0, 0)
	h.key(tcell.KeyF10, 0, 0)
	if r := []rune(h.screen()[0]); r[79] != '╗' || strings.Count(h.screen()[0], "Volume of") != 1 {
		t.Errorf("one panel should fill the width:\n%s", h.screen()[0])
	}
	h.key(tcell.KeyF10, 0, 0)
	h.key(tcell.KeyCtrlQ, 0, 0)
	h.want("preview me")
	h.want("quick view: AAA.TXT")
	h.key(tcell.KeyCtrlQ, 0, 0)
}

func TestMonoAndFullScreen(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 120, 40)
	h.app.setScheme(config.SchemeMono)
	h.key(tcell.KeyCtrlL, 0, 0)
	lines := h.screen()
	if !strings.HasPrefix(lines[0], "╔") || !strings.HasSuffix(lines[0], "╗") {
		t.Errorf("default should fill the whole width: %q", lines[0])
	}
	if !strings.Contains(lines[39], "0PANELS") {
		t.Errorf("fkey bar should be on the last line: %q", lines[39])
	}
	h.key(tcell.KeyF11, 0, 0) // classic 80x25 page
	lines = h.screen()
	if strings.HasPrefix(lines[0], "╔") || !strings.Contains(lines[7], "╔") {
		t.Errorf("F11 should centre an 80x25 page:\n%s", h.dump())
	}
}

func TestFavorites(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyTab, 0, 0)
	h.key(tcell.KeyEscape, 0, 0) // menu bar
	h.key(tcell.KeyRight, 0, 0)
	h.key(tcell.KeyRight, 0, 0)
	h.key(tcell.KeyRight, 0, 0) // Favorites
	h.typeText("a")             // add active panel folder
	h.want("Name of the favorite:")
	h.typeText("Target")
	h.key(tcell.KeyEnter, 0, 0)
	if len(h.cfg.Favorites) != 1 || h.cfg.Favorites[0].Path != right {
		t.Fatalf("favorites = %+v", h.cfg.Favorites)
	}
	h.key(tcell.KeyTab, 0, 0)
	h.key(tcell.KeyUp, 0, tcell.ModAlt)
	h.want("1 Target")
	h.typeText("1")
	if h.app.cur().Dir != right {
		t.Errorf("favorite not opened: %s", h.app.cur().Dir)
	}
}

func TestEveryKeyedCommandExists(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	src, err := os.ReadFile("keys.go")
	if err != nil {
		t.Fatal(err)
	}
	ids := regexp.MustCompile(`a\.do\("([a-z0-9-]+)"\)`).FindAllStringSubmatch(string(src), -1)
	if len(ids) < 50 {
		t.Fatalf("only %d commands found in keys.go", len(ids))
	}
	for _, m := range ids {
		if _, ok := h.app.cmds[m[1]]; !ok {
			t.Errorf("keys.go uses unknown command %q", m[1])
		}
	}
	// Every menu item can be built.
	for _, m := range h.app.bar {
		if len(m.items()) == 0 {
			t.Errorf("menu %s is empty", m.title)
		}
	}
}

func TestRenameMasks(t *testing.T) {
	mod := time.Date(2024, 2, 3, 4, 5, 6, 0, time.Local)
	for _, c := range []struct{ mask, want string }{
		{"[N]", "holiday"},
		{"[N1-3]", "hol"},
		{"[N4]", "iday"},
		{"[E]", "jpg"},
		{"x_[C]_[D]_[T]", "x_007_20240203_040506"},
		{"[P]-[N]", "pics-holiday"},
		{"[X]", "[X]"},
	} {
		if got := expandMask(c.mask, "holiday", "jpg", "007", mod, "pics"); got != c.want {
			t.Errorf("expandMask(%q) = %q, want %q", c.mask, got, c.want)
		}
	}
	if got := applyCase("hELLO wORLD.TXT", 3); got != "Hello world.txt" {
		t.Errorf("applyCase = %q", got)
	}
}

func TestSyncPlan(t *testing.T) {
	dir := t.TempDir()
	l := filepath.Join(dir, "l")
	r := filepath.Join(dir, "r")
	write := func(root, rel, body string, age time.Duration) {
		p := filepath.Join(root, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		tm := time.Now().Add(-age)
		_ = os.Chtimes(p, tm, tm)
	}
	write(l, "same.txt", "s", time.Hour)
	write(r, "same.txt", "s", time.Hour)
	write(l, "newer.txt", "new", time.Minute)
	write(r, "newer.txt", "old", time.Hour)
	write(l, "sub/a.txt", "a", time.Hour)
	write(l, "sub/b.txt", "b", time.Hour)
	write(r, "gone.txt", "g", time.Hour)
	scan := func(root string) map[string]os.FileInfo {
		m := map[string]os.FileInfo{}
		_ = filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
			if err == nil && p != root {
				rel, _ := filepath.Rel(root, p)
				m[rel] = fi
			}
			return nil
		})
		return m
	}
	lf, rf := scan(l), scan(r)
	got := func(plan []syncOp) []string {
		var out []string
		for _, op := range plan {
			out = append(out, op.String())
		}
		sort.Strings(out)
		return out
	}
	oneWay := got(syncPlan(lf, rf, 0, true))
	want := []string{"[x] → newer.txt  (newer)", "[x] → sub" + string(filepath.Separator) + "  (missing)", "[x] ✗ gone.txt  (not in the source)"}
	if strings.Join(oneWay, "|") != strings.Join(want, "|") {
		t.Errorf("mirror plan:\n got %q\nwant %q", oneWay, want)
	}
	both := got(syncPlan(lf, rf, 2, false))
	want = []string{"[x] ← gone.txt  (missing)", "[x] → newer.txt  (newer)", "[x] → sub" + string(filepath.Separator) + "  (missing)"}
	if strings.Join(both, "|") != strings.Join(want, "|") {
		t.Errorf("two-way plan:\n got %q\nwant %q", both, want)
	}
}

func TestFmtName(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"CHANGES.TXT", "CHANGES .TXT"},
		{"STS.EXE", "STS     .EXE"},
		{"Makefile", "Makefile    "},
		{"a_very_long_name.txt", "a_very_long~"},
		{"package.json", "package.json"},
	} {
		if got := fmtName(fsys.Entry{Name: c.in}, 12); got != c.want {
			t.Errorf("fmtName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSizes(t *testing.T) {
	old := sizeBase
	defer func() { sizeBase = old }()
	sizeBase = 1000 // Finder
	for n, want := range map[int64]string{
		0: "0 B", 417: "417 B", 999: "999 B", 1217: "1 KB", 20457: "20 KB",
		999_499: "999 KB", 999_500: "1.0 MB", 5_500_000: "5.5 MB",
		123_456_789: "123.5 MB", 1_300_000_000_000: "1.3 TB",
	} {
		if got := human(n); got != want {
			t.Errorf("Finder human(%d) = %q, want %q", n, got, want)
		}
	}
	sizeBase = 1024 // FreeCommander / Windows
	for n, want := range map[int64]string{1023: "1023 B", 1024: "1 KB", 20457: "20 KB", 5 << 20: "5.0 MB", 3 << 30: "3.0 GB"} {
		if got := human(n); got != want {
			t.Errorf("binary human(%d) = %q, want %q", n, got, want)
		}
	}
	if got := sizeField(20457, 8, true); got != "  20,457" {
		t.Errorf("exact = %q", got)
	}
	if got := sizeField(123456789, 8, true); got != "117.7 MB" {
		t.Errorf("exact too wide = %q", got)
	}
	if got := sizeField(20457, 8, false); got != "   20 KB" {
		t.Errorf("short = %q", got)
	}
}

func TestExpandForIsSinglePass(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	// A file name containing a placeholder must not be expanded again.
	path := filepath.Join(left, "x%f%m;y.zip")
	got := h.app.expandFor("tool %a %f", path, []string{path}, "%a", quote(path))
	want := "tool " + quote(path) + " " + quote(path)
	if got != want {
		t.Errorf("expandFor = %q, want %q", got, want)
	}
}

func TestNamesNeverLookLikeOptions(t *testing.T) {
	sep := string(filepath.Separator)
	got := relTo("/a", []string{"/a/-rf", "/a/sub/-x", "/a/ok"})
	want := []string{"." + sep + "-rf", "sub" + sep + "-x", "ok"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("relTo = %q, want %q", got, want)
	}
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	if got := h.app.expandFor("tool %n", filepath.Join(left, "-rf"), nil); got != "tool "+quote("."+sep+"-rf") {
		t.Errorf("expandFor %%n = %q", got)
	}
}

func TestUpFromRightPanel(t *testing.T) {
	left, right := fixture(t)
	sub := filepath.Join(right, "deeper")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	h := start(t, left, sub, 80, 25)
	h.key(tcell.KeyTab, 0, 0) // hook the right side
	h.key(tcell.KeyBackspace2, 0, 0)
	if got := h.app.panels[1].Dir; got != right {
		t.Fatalf("Backspace: right panel in %s, want %s", got, right)
	}
	h.key(tcell.KeyLeft, 0, 0) // into the centre (folder) window
	h.key(tcell.KeyHome, 0, 0) // ".."
	h.key(tcell.KeyEnter, 0, 0)
	if got := h.app.panels[1].Dir; got != filepath.Dir(right) {
		t.Errorf("Enter on ..: right panel in %s, want %s", got, filepath.Dir(right))
	}
}
