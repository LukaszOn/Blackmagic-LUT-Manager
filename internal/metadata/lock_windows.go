//go:build windows

package metadata

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Use the filesystem's enforced sharing rules. The Blackmagic device driver
// accepts a second CreateFile even with share=0 (physically tested).
// This lock coordinates this user's cooperating LUT Manager processes only.
// Keep the zero-byte file: deleting a lock file after close could race a new owner.
func acquireDeviceLock(ctx context.Context, root, path string) (syscall.Handle, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return 0, fmt.Errorf("create device lock directory: %w", err)
	}
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.ToLower(path))))
	name, err := syscall.UTF16PtrFromString(filepath.Join(root, key+".lock"))
	if err != nil {
		return 0, err
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		if errors.Is(err, syscall.Errno(32)) || errors.Is(err, syscall.Errno(33)) {
			return 0, fmt.Errorf("%w: %w", ErrBusy, err)
		}
		return 0, fmt.Errorf("open device lock: %w", err)
	}
	if err := ctx.Err(); err != nil {
		_ = syscall.CloseHandle(h)
		return 0, err
	}
	return h, nil
}

func nativeErrorStatus(err error) string {
	switch errorCode(err) {
	case 32, 33, 170:
		return "busy" // sharing/lock violation, ERROR_BUSY
	case 55, 433, 1167:
		return "offline" // DEV_NOT_EXIST, NO_SUCH_DEVICE, DEVICE_NOT_CONNECTED
	case 5:
		return "access_denied"
	case 121, 1460:
		return "timeout"
	case 995:
		return "cancelled"
	default:
		return "error"
	}
}
