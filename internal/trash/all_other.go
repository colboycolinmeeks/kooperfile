//go:build !darwin

package trash

// MoveAll sends paths to the trash one by one. It returns an error for each
// path, nil when it went. step is called with the number of paths dealt
// with; when it returns false the rest is left alone, with ErrStopped.
func MoveAll(paths []string, step func(done int, path string) bool) []error {
	errs := make([]error, len(paths))
	for i, p := range paths {
		if !step(i, p) {
			return stopped(errs, i)
		}
		errs[i] = Move(p)
	}
	return errs
}
