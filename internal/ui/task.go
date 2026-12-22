package ui

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gdamore/tcell/v2"
)

// taskWake is the payload of interrupt events that wake a task's UI loop.
type taskWake struct{}

// task is a long operation (copy, delete, search...) that runs on its own
// goroutine while the UI shows its progress and stays responsive. The
// worker must not draw; it reports through Status/Progress and asks the
// user questions through UI, which runs a function on the UI goroutine.
type task struct {
	a      *App
	title  string
	mu     sync.Mutex
	status string
	done   int64
	total  int64
	cancel atomic.Bool
	asks   chan func()
}

// Status sets the line under the title (usually the current file).
func (t *task) Status(s string) {
	t.mu.Lock()
	t.status = s
	t.mu.Unlock()
}

// Progress sets how far the work has got, in any unit (bytes, files).
func (t *task) Progress(done, total int64) {
	t.mu.Lock()
	t.done, t.total = done, total
	t.mu.Unlock()
}

// Canceled reports whether the user pressed Esc and confirmed.
func (t *task) Canceled() bool { return t.cancel.Load() }

// step returns a callback for work on total items: it shows the current
// one and how many are done, and is false once the user cancels.
func (t *task) step(total int) func(done int, item string) bool {
	return func(done int, item string) bool {
		t.Status(item)
		t.Progress(int64(done), int64(total))
		return !t.Canceled()
	}
}

// UI runs f on the UI goroutine and waits for it, so a worker can ask a
// question (overwrite? skip?) in the middle of its work.
func (t *task) UI(f func()) {
	done := make(chan struct{})
	t.asks <- func() { f(); close(done) }
	t.a.wake()
	<-done
}

func (a *App) wake() { _ = a.scr.PostEvent(tcell.NewEventInterrupt(taskWake{})) }

// runTask runs work in the background and shows its progress until it
// finishes. Esc (or the right mouse button) asks whether to cancel.
func (a *App) runTask(title string, work func(t *task) error) error {
	t := &task{a: a, title: title, asks: make(chan func(), 1)}
	res := make(chan error, 1)
	stop := make(chan struct{})
	a.tasks++
	defer func() { a.tasks-- }()
	go func() {
		err := work(t)
		res <- err
		a.wake()
	}()
	go func() { // repaint the progress a few times a second
		tk := time.NewTicker(150 * time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tk.C:
				a.wake()
			}
		}
	}()
	defer close(stop)
	started := time.Now()
	pop := a.push(func() {
		// Short tasks finish without a box flickering up.
		if time.Since(started) < 250*time.Millisecond {
			return
		}
		a.drawTask(t)
	})
	defer pop()
	for {
		select {
		case err := <-res:
			return err
		case f := <-t.asks:
			a.asking++
			f()
			a.asking--
			continue
		default:
		}
		a.redraw()
		switch ev := a.next().(type) {
		case *tcell.EventKey:
			if ev.Key() == tcell.KeyEscape && !t.Canceled() && !a.quit {
				a.askCancel(t)
			} else if a.quit {
				t.cancel.Store(true)
			}
		case *tcell.EventMouse:
			if a.mouseClick(ev)&tcell.Button2 != 0 {
				a.askCancel(t)
			}
		}
	}
}

// askCancel is "Do you really want to cancel the operation?". The worker
// keeps going while the question is shown.
func (a *App) askCancel(t *task) {
	if a.yes("Do you really want to cancel the operation?", t.title) {
		t.cancel.Store(true)
	}
}

func (a *App) drawTask(t *task) {
	t.mu.Lock()
	status, done, total := t.status, t.done, t.total
	t.mu.Unlock()
	w := min(64, a.lay.w-4)
	bar := ""
	if total > 0 {
		pct := int(done * 100 / max(total, 1))
		n := (w - 12) * pct / 100
		bar = fmt.Sprintf("%s%s %3d%%", repeat('█', n), repeat('░', w-12-n), pct)
	} else if done > 0 {
		bar = fmt.Sprintf("%d done", done)
	}
	lines := []string{clipLeft(status, w-4), bar, "", "Esc = cancel"}
	a.dialogBox(t.title, lines, w)
}

func repeat(r rune, n int) string {
	if n <= 0 {
		return ""
	}
	b := make([]rune, n)
	for i := range b {
		b[i] = r
	}
	return string(b)
}
