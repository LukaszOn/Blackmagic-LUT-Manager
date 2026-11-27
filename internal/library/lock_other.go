//go:build !windows

package library

import (
	"context"
	"sync"
)

// In-process gate for the portable test backend. Production targets Windows.
var testLibraryLocks sync.Map

func lockLibrary(ctx context.Context, path string) (func(), error) {
	gate := make(chan struct{}, 1)
	v, _ := testLibraryLocks.LoadOrStore(path, gate)
	gate = v.(chan struct{})
	select {
	case gate <- struct{}{}:
		return func() { <-gate }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
