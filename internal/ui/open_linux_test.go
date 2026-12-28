package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

// Enter on a picture hands it to xdg-open, even when the drive marks every
// file executable, and says so when nothing is associated with it.
func TestEnterOpensDefaultApplication(t *testing.T) {
	for _, c := range []struct{ name, app, exit, want string }{
		{"associated", "viewer.desktop", "0", "Opening a b.jpg"},
		{"unassociated", "", "0", "No application is set for image/jpeg; trying the browser"},
		{"failed", "viewer.desktop", "4", "Could not open a b.jpg"},
	} {
		t.Run(c.name, func(t *testing.T) {
			bin, dir := t.TempDir(), t.TempDir()
			log := filepath.Join(bin, "log")
			script := func(name, body string) {
				if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			script("xdg-open", `printf '%s' "$1" > '`+log+`'; exit `+c.exit)
			script("xdg-mime", `case $2 in filetype) echo image/jpeg;; default) echo "`+c.app+`";; esac`)
			t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
			pic := filepath.Join(dir, "a b.jpg")
			if err := os.WriteFile(pic, []byte("x"), 0o755); err != nil {
				t.Fatal(err)
			}

			h := start(t, dir, dir, 80, 25)
			h.key(tcell.KeyEnter, 0, 0)
			var got, msg string
			for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
				b, _ := os.ReadFile(log)
				got = string(b)
				h.app.Sync()
				msg = h.app.message
				if got == pic && strings.Contains(msg, c.want) {
					return
				}
			}
			t.Errorf("opened %q, message %q; want %q, %q", got, msg, pic, c.want)
		})
	}
}
