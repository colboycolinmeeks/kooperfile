package fsys

// Volume describes the file system a directory lives on: the equivalent of
// "Volume of C: = C_DRIVE" and "262111744 bytes free".
type Volume struct {
	Mount string // mount point (drive root on Windows)
	Label string // volume label or a readable stand-in
	Free  uint64 // bytes available to the user
	Total uint64
}

// Place is a "drive": somewhere the number keys jump to.
type Place struct {
	Label string
	Path  string
}
