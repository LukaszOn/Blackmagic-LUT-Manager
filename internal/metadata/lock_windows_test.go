//go:build windows

package metadata

import (
	"context"
	"errors"
	"fmt"
	"syscall"
	"testing"
)

func TestDeviceLockPreventsSecondSessionAndReleases(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	h, err := acquireDeviceLock(ctx, root, "DEVICE-A")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if h != 0 {
			_ = syscall.CloseHandle(h)
		}
	}()
	if other, err := acquireDeviceLock(ctx, root, "device-a"); !errors.Is(err, ErrBusy) {
		if err == nil {
			_ = syscall.CloseHandle(other)
		}
		t.Fatalf("second lock: %v", err)
	}
	other, err := acquireDeviceLock(ctx, root, "DEVICE-B")
	if err != nil {
		t.Fatal("unrelated device blocked:", err)
	}
	_ = syscall.CloseHandle(other)
	if err := syscall.CloseHandle(h); err != nil {
		t.Fatal(err)
	}
	h = 0
	other, err = acquireDeviceLock(ctx, root, "DEVICE-A")
	if err != nil {
		t.Fatal("lock not released:", err)
	}
	_ = syscall.CloseHandle(other)
}

func TestDeviceLockCancelledBeforeOpen(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := acquireDeviceLock(ctx, t.TempDir(), "MOCK"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestErrorClassificationPreservesCause(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status string
		code   uint32
	}{
		{ErrBusy, "busy", 0}, {ErrOffline, "offline", 0}, {ErrAmbiguous, "ambiguous_device", 0},
		{context.DeadlineExceeded, "timeout", 0}, {context.Canceled, "cancelled", 0},
		{syscall.Errno(32), "busy", 32}, {syscall.Errno(1167), "offline", 1167},
		{syscall.Errno(433), "offline", 433}, // observed after physical unplug
		{syscall.Errno(5), "access_denied", 5}, {syscall.Errno(31), "error", 31},
		{syscall.Errno(2), "error", 2}, {syscall.Errno(995), "cancelled", 995},
	} {
		err := fmt.Errorf("wrapped: %w", tc.err)
		if ErrorStatus(err) != tc.status || errorCode(err) != tc.code {
			t.Fatalf("%v => %s/%d", err, ErrorStatus(err), errorCode(err))
		}
	}
}
