//go:build darwin || linux

package fsys

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"golang.org/x/sys/unix"
)

func TestCopyKeepsXattrs(t *testing.T) {
	d := t.TempDir()
	attrs := map[string]string{"user.kf-test": "tag", "user.kf-empty": ""}
	if runtime.GOOS == "darwin" {
		attrs["com.apple.quarantine"] = "0081;00000000;kf;"
	}
	src := filepath.Join(d, "src")
	write(t, filepath.Join(src, "f"), "x")
	set := func(p string) {
		for k, v := range attrs {
			if err := unix.Setxattr(p, k, []byte(v), 0); err != nil {
				t.Skip("no extended attributes here:", err)
			}
		}
	}
	set(src)
	set(filepath.Join(src, "f"))
	_ = os.Chmod(filepath.Join(src, "f"), 0o444) // a read-only file too
	if err := Copy(src, filepath.Join(d, "dst"), nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := CopyFileSync(filepath.Join(src, "f"), filepath.Join(d, "one"), nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"dst", "dst/f", "one"} {
		for k, v := range attrs {
			buf := make([]byte, 100)
			n, err := unix.Getxattr(filepath.Join(d, p), k, buf)
			if err != nil || string(buf[:n]) != v {
				t.Errorf("%s: %s = %q, %v", p, k, buf[:max(n, 0)], err)
			}
		}
	}
}
