package fsys

// Attrs are the four DOS attribute bits edited by the attribute/date
// editor (StS "FILE ATTRIBUTE MODIFY").
type Attrs struct {
	Archive, System, Hidden, ReadOnly bool
}

// AttrNames are the attribute names in menu order.
var AttrNames = [4]string{"ARCHIVE", "SYSTEM", "HIDDEN", "READ-ONLY"}

// Get returns bit i (0 archive, 1 system, 2 hidden, 3 read-only).
func (a Attrs) Get(i int) bool {
	return [4]bool{a.Archive, a.System, a.Hidden, a.ReadOnly}[i]
}

// Toggle flips bit i.
func (a *Attrs) Toggle(i int) {
	switch i {
	case 0:
		a.Archive = !a.Archive
	case 1:
		a.System = !a.System
	case 2:
		a.Hidden = !a.Hidden
	case 3:
		a.ReadOnly = !a.ReadOnly
	}
}

// String shows the bits as StS did: upper case when set ("ASHR"/"ashr").
func (a Attrs) String() string {
	b := []byte("ashr")
	for i, on := range []bool{a.Archive, a.System, a.Hidden, a.ReadOnly} {
		if on {
			b[i] -= 'a' - 'A'
		}
	}
	return string(b)
}
