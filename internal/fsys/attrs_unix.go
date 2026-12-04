//go:build !windows

package fsys

import (
	"os"
	"strings"
)

// isHidden reports whether an entry is hidden. Unix has no hidden attribute,
// so the dot-file convention is used.
// DOS-COMPAT: the DOS "h" attribute maps to a leading dot.
func isHidden(_ string, name string, _ os.FileInfo) bool {
	return strings.HasPrefix(name, ".")
}

func fillAttrs(*Entry, os.FileInfo) {}

// AttrString describes an entry's attributes for the bottom border of the
// hooked window. DOS showed "Ashr" (archive, system, hidden, read-only);
// Unix shows the permission bits instead.
// DOS-COMPAT: Ashr attributes become rwx permission bits.
func AttrString(e Entry) string {
	return e.Mode.Perm().String()[1:]
}
