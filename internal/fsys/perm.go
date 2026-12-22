package fsys

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// HasPerms reports whether this platform has Unix permissions.
// WIN-COMPAT: Windows only has the read-only attribute (Alt+A).
const HasPerms = runtime.GOOS != "windows"

// UnixMode returns the permission bits of m as chmod numbers them (07777).
func UnixMode(m os.FileMode) uint32 {
	u := uint32(m.Perm())
	for bit, f := range specialBits {
		if m&f != 0 {
			u |= bit
		}
	}
	return u
}

// FileMode is the opposite of UnixMode.
func FileMode(u uint32) os.FileMode {
	m := os.FileMode(u & 0o777)
	for bit, f := range specialBits {
		if u&bit != 0 {
			m |= f
		}
	}
	return m
}

var specialBits = map[uint32]os.FileMode{0o4000: os.ModeSetuid, 0o2000: os.ModeSetgid, 0o1000: os.ModeSticky}

// PermString shows permission bits as ls does: "rwxr-xr-x".
func PermString(u uint32) string {
	b := []byte(os.FileMode(u & 0o777).String()[1:])
	for i, s := range []struct {
		bit uint32
		c   byte
	}{{0o4000, 's'}, {0o2000, 's'}, {0o1000, 't'}} {
		if u&s.bit == 0 {
			continue
		}
		at := i*3 + 2
		if b[at] == '-' {
			b[at] = s.c - 'a' + 'A'
		} else {
			b[at] = s.c
		}
	}
	return string(b)
}

// PermChange works out new permission bits from the old ones.
type PermChange func(old uint32, dir bool) uint32

// ParsePerms reads what chmod accepts: an octal number such as 644, or
// changes such as u+x,go-w or a=rX. Without u, g or o a change is for all.
func ParsePerms(s string) (PermChange, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, errors.New("enter the permissions, such as 644 or u+x")
	}
	bad := fmt.Errorf("%q is not a permission: use a number such as 644, or changes such as u+x,go-w", s)
	if s[0] >= '0' && s[0] <= '9' {
		n, err := strconv.ParseUint(s, 8, 32)
		if err != nil || n > 0o7777 {
			return nil, bad
		}
		return func(uint32, bool) uint32 { return uint32(n) }, nil
	}
	var steps []PermChange
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		i := strings.IndexAny(part, "+-=")
		if i < 0 || strings.Trim(part[:i], "ugoa") != "" {
			return nil, bad
		}
		who := part[:i]
		if who == "" || strings.Contains(who, "a") {
			who = "ugo"
		}
		for rest := part[i:]; rest != ""; {
			op := rest[0]
			rest = rest[1:]
			end := strings.IndexAny(rest, "+-=")
			if end < 0 {
				end = len(rest)
			}
			what := rest[:end]
			rest = rest[end:]
			if strings.Trim(what, "rwxXst") != "" {
				return nil, bad
			}
			steps = append(steps, permStep(who, op, what))
		}
	}
	return func(old uint32, dir bool) uint32 {
		for _, f := range steps {
			old = f(old, dir)
		}
		return old
	}, nil
}

func permStep(who string, op byte, what string) PermChange {
	return func(old uint32, dir bool) uint32 {
		var bits, clear uint32
		for i, w := range "ugo" {
			if !strings.ContainsRune(who, w) {
				continue
			}
			shift := uint(6 - 3*i)
			clear |= 7 << shift
			if w != 'o' {
				clear |= 0o4000 >> uint(i)
			}
			for _, c := range what {
				switch {
				case c == 'r':
					bits |= 4 << shift
				case c == 'w':
					bits |= 2 << shift
				case c == 'x', c == 'X' && (dir || old&0o111 != 0):
					bits |= 1 << shift
				case c == 's' && w != 'o':
					bits |= 0o4000 >> uint(i)
				}
			}
		}
		if strings.ContainsRune(what, 't') {
			bits |= 0o1000
		}
		switch op {
		case '+':
			return old | bits
		case '-':
			return old &^ bits
		}
		if who == "ugo" {
			clear |= 0o1000
		}
		return old&^clear | bits
	}
}

// ChangePerms applies change to path and, with sub, to everything in it.
// Links inside are left alone, as chmod -R does. It returns how many items
// changed and what went wrong; cancel (may be nil) stops it.
func ChangePerms(path string, change PermChange, sub bool, cancel func() bool) (n int, errs []error) {
	fi, err := os.Stat(path)
	if err != nil {
		return 0, []error{err}
	}
	if cancel != nil && cancel() {
		return 0, []error{ErrCanceled}
	}
	old := UnixMode(fi.Mode())
	want := change(old, fi.IsDir())
	now := old
	set := func(u uint32) {
		if u == now {
			return
		}
		if err := os.Chmod(path, FileMode(u)); err != nil {
			errs = append(errs, err)
			return
		}
		now = u
	}
	if sub && fi.IsDir() {
		// What the change adds may be needed to get in, and what it takes
		// away must stay until the inside is done.
		set(old | want)
		des, err := os.ReadDir(path)
		if err != nil {
			errs = append(errs, err)
		}
		for _, de := range des {
			if de.Type()&os.ModeSymlink != 0 {
				continue
			}
			k, kerrs := ChangePerms(filepath.Join(path, de.Name()), change, true, cancel)
			n += k
			errs = append(errs, kerrs...)
			if len(kerrs) > 0 && errors.Is(kerrs[len(kerrs)-1], ErrCanceled) {
				if now != old {
					_ = os.Chmod(path, FileMode(old))
				}
				return n, errs
			}
		}
	}
	set(want)
	if now == want && want != old {
		n++
	}
	return n, errs
}
