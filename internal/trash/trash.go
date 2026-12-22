// Package trash moves files to the desktop's trash / recycle bin.
package trash

import "errors"

// ErrStopped marks the paths MoveAll did not get to.
var ErrStopped = errors.New("stopped")

func stopped(errs []error, from int) []error {
	for i := from; i < len(errs); i++ {
		errs[i] = ErrStopped
	}
	return errs
}
