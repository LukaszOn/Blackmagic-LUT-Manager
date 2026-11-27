//go:build windows

package library

import (
	"context"
	"errors"
	"syscall"
	"time"
)

// All library reads/mutations share an OS lock, also across GUI/CLI processes.
// Windows releases the handle after a crash; the lock file must not be deleted.
func lockLibrary(ctx context.Context, path string) (func(), error) {
	p, err := extendedPath(path)
	if err != nil {
		return nil, err
	}
	u, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return nil, err
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		h, err := syscall.CreateFile(u, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
		if err == nil {
			return func() { _ = syscall.CloseHandle(h) }, nil
		}
		if !errors.Is(err, syscall.Errno(32)) && !errors.Is(err, syscall.Errno(33)) {
			return nil, err
		}
		timer := time.NewTimer(15 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}
