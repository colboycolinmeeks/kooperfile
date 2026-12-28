// Package ui is the Kooper File terminal interface. Its screen is modelled
// on the 1993 DOS file manager Stereo Shell 4.10; its commands, menus and
// keyboard shortcuts follow FreeCommander XE.
package ui

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/colboycolinmeeks/kooperfile/internal/comments"
	"github.com/colboycolinmeeks/kooperfile/internal/config"
	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

// AppName is the product name shown on the screen. The version is in
// version.go.
const AppName = "Kooper File"

// focus says which window of the hooked side has the cursor.
type focus int

const (
	focusFiles focus = iota
	focusDirs
)

// view modes of the file windows (F9 cycles them).
const (
	viewDate = iota
	viewTime
	viewComment
	viewModes
)

// Options are the start-up settings that are not part of the saved setup.
type Options struct {
	Left, Right string // starting directories
	CwdFile     string // write the hooked directory here on exit
	Display     string // overrides config display mode when set
	Scheme      string // overrides config scheme when set
}

// layout is the geometry of the page within the terminal.
type layout struct {
	ox, oy int // page offset in the terminal
	w, h   int // page size
	side   int // width of a file window, borders included
	centre int // width of the centre window area
}

// App is the running program.
type App struct {
	scr   tcell.Screen
	cfg   *config.Config
	opt   Options
	th    *Theme
	notes *comments.Store
	lay   layout

	panels [2]*Panel
	hook   int // 0 = left, 1 = right
	foc    focus
	view   int

	overlays []func()
	message  string // one-shot message shown on the status line
	msgUntil time.Time

	findBuf  string    // quick search text
	findTime time.Time // last key of the quick search
	finding  bool      // quick search is open

	cmds    map[string]*command
	cmdList []*command
	bar     []barMenu

	single    bool // View > Dual/one panel: only the hooked side is shown
	quickView bool // View > Quick view panel: the other side previews
	qv        quickViewCache
	clip      fileClip // Edit > Cut/Copy file clipboard
	cmdHist   []string // command line history
	inputHist map[string][]string

	srch searchOpts // last search settings
	mren renameOpts // last multi-rename settings

	undo    []undoStep // renames and moves, the last one at the end
	lastArc *arcView   // the archive read last

	tasks       int          // background tasks running
	asking      int          // of those, how many wait for an answer
	pendingSync []*syncEvent // test syncs held back while a task runs

	lastBtn tcell.ButtonMask
	lastClk time.Time
	clkX    int
	clkY    int

	savedScheme, savedDisplay string // what the settings file has while an option overrides it

	loadDir string // directory kf was started in

	quit     bool
	stop     chan struct{}
	stopOnce sync.Once
	exited   chan struct{} // closed when Run returns
	running  bool          // false in tests that drive the UI without a tty
}

type syncEvent struct {
	tcell.EventTime
	done chan struct{}
}

// New prepares an App on an initialised screen.
func New(scr tcell.Screen, cfg *config.Config, opt Options) *App {
	a := &App{scr: scr, cfg: cfg, opt: opt, stop: make(chan struct{}), exited: make(chan struct{})}
	a.applyOptions()
	a.th = NewTheme(cfg.Scheme)
	var notesErr error
	a.notes, notesErr = comments.Open(a.commentsFile())
	cwd, _ := os.Getwd()
	a.loadDir = cwd
	a.inputHist = map[string][]string{}
	a.srch = defaultSearch()
	a.mren = defaultRename()
	a.buildCommands()
	left, right := opt.Left, opt.Right
	if cfg.RestoreDirs {
		if left == "" {
			left = cfg.LeftDir
		}
		if right == "" {
			right = cfg.RightDir
		}
	}
	if left == "" {
		left = cwd
	}
	if right == "" {
		right = cwd
	}
	a.panels[0] = newPanel("", fsys.ParseSort(cfg.LeftSort))
	a.panels[1] = newPanel("", fsys.ParseSort(cfg.RightSort))
	histErr := a.loadHistory()
	for i, d := range []string{left, right} {
		if err := a.panels[i].load(d, cfg.ShowHidden); err != nil {
			a.flash(err.Error())
			_ = a.panels[i].load(cwd, cfg.ShowHidden)
		}
		a.panels[i].visit(a.panels[i].Dir)
	}
	for _, p := range a.panels {
		p.openArc = a.readArc
	}
	if histErr != nil {
		a.flash("The history cannot be read: " + histErr.Error())
	}
	if notesErr != nil {
		a.flash(notesErr.Error())
	}
	scr.EnableMouse()
	scr.SetStyle(a.th.Screen)
	a.relayout()
	return a
}

// Run is the main loop. It returns when the user quits.
func (a *App) Run() error {
	a.running = true
	go a.ticker()
	defer a.stopTicker()
	defer close(a.exited)
	for !a.quit {
		a.redraw()
		a.handleMain(a.next())
	}
	a.saveHistory()
	a.writeCwd()
	return nil
}

func (a *App) stopTicker() { a.stopOnce.Do(func() { close(a.stop) }) }

// ticker wakes the loop once a second for the clock and auto-refresh.
func (a *App) ticker() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-a.stop:
			return
		case <-t.C:
			_ = a.scr.PostEvent(tcell.NewEventInterrupt(nil))
		}
	}
}

// Sync waits until every event posted before it has been handled and the
// screen redrawn. Tests use it to drive the UI deterministically.
func (a *App) Sync() {
	ev := &syncEvent{done: make(chan struct{})}
	ev.SetEventNow()
	select {
	case <-a.exited:
		return
	default:
	}
	_ = a.scr.PostEvent(ev)
	select {
	case <-ev.done:
	case <-a.exited:
	}
}

// quitEvent asks the program to end (used by tests).
type quitEvent struct{ tcell.EventTime }

// Quit asks a running App to end, closing any open dialogs.
func (a *App) Quit() {
	ev := &quitEvent{}
	ev.SetEventNow()
	_ = a.scr.PostEvent(ev)
}

// next returns the next key or mouse event, dealing with resizes, clock
// ticks and sync requests itself. Once the program is quitting it returns
// Esc at once, so every open dialog closes. Wake-ups from a background
// task are returned too (as interrupt events) so its loop can look at it.
func (a *App) next() tcell.Event {
	esc := tcell.NewEventKey(tcell.KeyEscape, 0, 0)
	if a.quit {
		return esc
	}
	if a.tasks <= a.asking && len(a.pendingSync) > 0 {
		a.redraw()
		for _, s := range a.pendingSync {
			close(s.done)
		}
		a.pendingSync = nil
	}
	for {
		ev := a.scr.PollEvent()
		switch ev := ev.(type) {
		case nil, *quitEvent:
			a.quit = true
			return esc
		case *tcell.EventResize:
			a.relayout()
			a.scr.Sync()
			a.redraw()
		case *tcell.EventInterrupt:
			if _, ok := ev.Data().(taskWake); ok {
				return ev
			}
			if m, ok := ev.Data().(flashMsg); ok {
				a.flash(string(m))
				a.redraw()
				continue
			}
			if a.tasks == 0 {
				a.autoRefresh()
			}
			a.redraw()
		case *syncEvent:
			// While a task works the screen is not settled yet: hold
			// the sync until it ends or asks the user something.
			if a.tasks > a.asking {
				a.pendingSync = append(a.pendingSync, ev)
				continue
			}
			a.redraw()
			close(ev.done)
		case *tcell.EventKey:
			return ev
		case *tcell.EventMouse:
			return ev
		}
	}
}

// relayout recomputes the page geometry for the terminal size.
func (a *App) relayout() {
	tw, th := a.scr.Size()
	l := layout{w: tw, h: th}
	if a.cfg.Display == config.DisplayClassic {
		if tw > 80 {
			l.w = 80
		}
		if th > 25 {
			l.h = 25
		}
		l.ox = (tw - l.w) / 2
		l.oy = (th - l.h) / 2
	}
	l.centre = 12
	if l.w > 80 {
		l.centre = 12 + (l.w-80)/6
	}
	if (l.w-l.centre)%2 != 0 {
		l.centre++
	}
	l.side = (l.w - l.centre) / 2
	a.lay = l
}

// sideFrame returns the outer columns of file window s, or (-1, -1) when
// the side is hidden (one panel mode).
func (a *App) sideFrame(s int) (x0, x1 int) {
	l := a.lay
	if a.single {
		switch {
		case s != a.hook:
			return -1, -1
		case s == 0:
			return 0, l.w - l.centre - 1
		default:
			return l.centre, l.w - 1
		}
	}
	if s == 0 {
		return 0, l.side - 1
	}
	return l.side + l.centre, l.w - 1
}

// centreInner returns the inner columns of the centre (directory) window.
// The window is "hooked" onto whichever side is active, so it shifts by
// one column to share that side's border.
func (a *App) centreInner() (x0, x1 int) {
	if a.hook == 0 {
		_, fx1 := a.sideFrame(0)
		return fx1 + 1, fx1 + a.lay.centre - 1
	}
	fx0, _ := a.sideFrame(1)
	return fx0 - a.lay.centre + 2, fx0 - 1
}

// listRows is the number of lines in the file and directory windows.
func (a *App) listRows() int { return a.lay.h - 8 }

// redraw paints the main screen and every open overlay, then shows it.
func (a *App) redraw() {
	a.scr.SetStyle(a.th.Screen)
	a.scr.Clear()
	if a.lay.w < 60 || a.lay.h < 16 {
		a.text(0, 0, a.lay.w, "Terminal too small: Kooper File needs at least 60x16.", a.th.Screen)
		a.scr.Show()
		return
	}
	a.drawMain()
	for _, o := range a.overlays {
		o()
	}
	a.scr.Show()
}

// push adds an overlay; the returned func removes it.
func (a *App) push(draw func()) func() {
	a.overlays = append(a.overlays, draw)
	n := len(a.overlays)
	return func() {
		if len(a.overlays) >= n {
			a.overlays = a.overlays[:n-1]
		}
	}
}

// flash shows a message on the status line for a few seconds.
func (a *App) flash(msg string) {
	a.message = msg
	a.msgUntil = time.Now().Add(4 * time.Second)
}

// flashMsg is the payload of interrupt events that carry a flash message.
type flashMsg string

// postFlash is flash for other goroutines.
func (a *App) postFlash(msg string) {
	_ = a.scr.PostEvent(tcell.NewEventInterrupt(flashMsg(msg)))
}

func (a *App) cur() *Panel   { return a.panels[a.hook] }
func (a *App) other() *Panel { return a.panels[1-a.hook] }

// reload re-reads both sides.
func (a *App) reload() {
	for _, p := range a.panels {
		if err := p.load(p.Dir, a.cfg.ShowHidden); err != nil {
			// The directory vanished: climb until something exists.
			d := p.Dir
			if p.arc != nil && !errors.Is(err, fs.ErrNotExist) {
				d = p.arc.path // the archive cannot be read any more
			}
			for {
				parent := filepath.Dir(d)
				if parent == d || p.load(parent, a.cfg.ShowHidden) == nil {
					break
				}
				d = parent
			}
		}
	}
}

func (a *App) autoRefresh() {
	for _, p := range a.panels {
		if p.changed() {
			_ = p.load(p.Dir, a.cfg.ShowHidden)
		}
	}
}

// chdir changes the directory of side s and records it in the history.
func (a *App) chdir(s int, dir string) bool {
	p := a.panels[s]
	if err := p.load(dir, a.cfg.ShowHidden); err != nil {
		a.arcError("Cannot change directory", err)
		return false
	}
	p.visit(p.Dir)
	return true
}

// writeCwd leaves the active panel's folder for the kfcd shell function.
func (a *App) writeCwd() {
	if a.opt.CwdFile == "" {
		return
	}
	_ = os.WriteFile(a.opt.CwdFile, []byte(a.cur().realDir()+"\n"), 0o600)
}

// commentsFile is where the comments are kept.
func (a *App) commentsFile() string { return filepath.Join(a.cfg.Dir(), "comments.json") }

// applyOptions puts the display options of the command line over the
// settings, remembering the settings for saveConfig.
func (a *App) applyOptions() {
	a.savedScheme, a.savedDisplay = a.cfg.Scheme, a.cfg.Display
	if a.opt.Scheme != "" {
		a.cfg.Scheme = a.opt.Scheme
	}
	if a.opt.Display != "" {
		a.cfg.Display = a.opt.Display
	}
}

// saveConfig saves the settings. An option such as --mono is for this run
// only, so the saved setting stays, unless the user changed it meanwhile.
func (a *App) saveConfig() error {
	c := *a.cfg
	if a.opt.Scheme != "" {
		c.Scheme = a.savedScheme
	}
	if a.opt.Display != "" {
		c.Display = a.savedDisplay
	}
	return c.Save()
}

// setScheme switches the colour scheme at once.
func (a *App) setScheme(s string) {
	a.opt.Scheme = "" // the user's choice replaces --mono or --ansi
	a.cfg.Scheme = s
	a.th = NewTheme(s)
}

// quickFind is FreeCommander's quick search: typing letters moves to the
// first name starting with them. While it is open Up/Down go to the
// previous/next match and Backspace removes a letter.
func (a *App) quickFind(r rune) {
	if !a.finding || time.Since(a.findTime) > 4*time.Second {
		a.findBuf = ""
	}
	a.finding = true
	a.findTime = time.Now()
	a.findBuf += strings.ToLower(string(r))
	if !a.findMatch(0) {
		a.findBuf = a.findBuf[:len(a.findBuf)-len(strings.ToLower(string(r)))]
	}
}

// findMatch moves to a name matching the quick search, starting at the
// cursor (d = 0) or after/before it (d = 1 / -1).
func (a *App) findMatch(d int) bool {
	p := a.cur()
	list, cur := p.Files, &p.fcur
	if a.foc == focusDirs {
		list, cur = p.Dirs, &p.dcur
	}
	n := len(list)
	step := 1
	if d < 0 {
		step = -1
	}
	for i := 0; i < n; i++ {
		j := ((*cur+d+i*step)%n + n) % n
		if strings.HasPrefix(strings.ToLower(filepath.Base(list[j].Name)), a.findBuf) {
			*cur = j
			return true
		}
	}
	return false
}
