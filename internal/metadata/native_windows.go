//go:build windows

package metadata

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var kernel = syscall.NewLazyDLL(filepath.Join(os.Getenv("SystemRoot"), "System32", "kernel32.dll"))
var createEvent = kernel.NewProc("CreateEventW")
var overlappedResult = kernel.NewProc("GetOverlappedResult")

type nativeSession struct {
	handle, lock     syscall.Handle
	candidateAllowed bool
}

func openNative(ctx context.Context, path string) (*nativeSession, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if runtime.GOARCH != "amd64" {
		return nil, fmt.Errorf("inspected driver is Windows amd64 only")
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("SystemRoot"), "System32", "drivers", "MicroConverters_x64.sys"))
	if err != nil {
		return nil, fmt.Errorf("verify driver file: %w", err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != DriverSHA256 {
		return nil, fmt.Errorf("driver SHA-256 differs from statically inspected binary; refusing I/O")
	}
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	root, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	lock, err := acquireDeviceLock(ctx, filepath.Join(root, "LUTManager", "locks"), path)
	if err != nil {
		return nil, err
	}
	// Match the official client's flags, but don't rely on device share=0:
	// the filesystem lock above enforces exclusion among our processes.
	// READ|WRITE is handle access, not an instruction to write settings.
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		_ = syscall.CloseHandle(lock)
		if errors.Is(err, syscall.Errno(2)) || errors.Is(err, syscall.Errno(3)) {
			return nil, fmt.Errorf("CreateFileW: %w: %w", ErrOffline, err)
		}
		return nil, fmt.Errorf("CreateFileW: %w", err)
	}
	return &nativeSession{handle: h, lock: lock}, nil
}

func (s *nativeSession) Close() error {
	s.candidateAllowed = false
	deviceErr := syscall.CloseHandle(s.handle)
	lockErr := syscall.CloseHandle(s.lock)
	return errors.Join(deviceErr, lockErr)
}

func (s *nativeSession) APIVersion(ctx context.Context) ([]uint32, error) {
	b := make([]byte, 8)
	n, err := s.ioctl(ctx, apiVersionIOCTL, nil, b)
	if err != nil {
		return nil, err
	}
	if n != 8 {
		return nil, fmt.Errorf("invalid driver API response length: %d", n)
	}
	api := []uint32{binary.LittleEndian.Uint32(b), binary.LittleEndian.Uint32(b[4:])}
	if api[0] != 5 || api[1] != 0 {
		return api, fmt.Errorf("unexpected driver API range %v; refusing USB transfers", api)
	}
	return api, nil
}

func (s *nativeSession) Control(ctx context.Context, r Request) ([]byte, error) {
	b, err := encodePacket(r)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(os.Stderr, "USB metadata request: type=0x%02X request=%d value=%d length=%d\n", r.Type, r.Code, r.Value, r.Length)
	n, err := s.ioctl(ctx, controlIOCTL, b, b)
	if err != nil {
		return nil, err
	}
	return decodePacket(r, b, n)
}

// The driver control path ignores its packet's trailing fields and may wait
// inside the call. Use cancellation plus the CLI's isolated worker deadline.
// Never free pending I/O memory: cancellation is a request, not completion.
func (s *nativeSession) ioctl(ctx context.Context, code uint32, in, out []byte) (uint32, error) {
	return s.ioctlWithLimit(ctx, code, in, out, 3*time.Second)
}
func (s *nativeSession) ioctlWithLimit(ctx context.Context, code uint32, in, out []byte, limit time.Duration) (uint32, error) {
	if code != apiVersionIOCTL && code != controlIOCTL {
		return 0, fmt.Errorf("IOCTL rejected")
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	event, _, err := createEvent.Call(0, 1, 0, 0)
	if event == 0 {
		return 0, fmt.Errorf("CreateEventW: %w", err)
	}
	defer syscall.CloseHandle(syscall.Handle(event))
	ov := &syscall.Overlapped{HEvent: syscall.Handle(event)}
	var n uint32
	var pin runtime.Pinner
	pin.Pin(ov)
	pin.Pin(&n)
	pin.Pin(&out[0])
	defer pin.Unpin()
	var input *byte
	if len(in) > 0 {
		input = &in[0]
		pin.Pin(input)
	}
	done, monitorDone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(monitorDone)
		select {
		case <-done:
			return
		case <-ctx.Done():
		}
		// Retry cancellation only, never the USB request. This closes the race
		// between deadline expiration and entering DeviceIoControl.
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		for {
			_ = syscall.CancelIoEx(s.handle, ov)
			select {
			case <-done:
				return
			case <-ticker.C:
			}
		}
	}()
	defer func() { close(done); <-monitorDone }()
	callErr := syscall.DeviceIoControl(s.handle, code, input, uint32(len(in)), &out[0], uint32(len(out)), &n, ov)
	if callErr == nil || callErr == syscall.ERROR_IO_PENDING {
		ok, _, e := overlappedResult.Call(uintptr(s.handle), uintptr(unsafe.Pointer(ov)), uintptr(unsafe.Pointer(&n)), 1)
		if ok == 0 {
			callErr = e
		} else {
			callErr = nil
		}
	}
	if err := ctx.Err(); err != nil {
		return n, err
	}
	if callErr != nil {
		return n, fmt.Errorf("DeviceIoControl 0x%06X: %w", code, callErr)
	}
	return n, nil
}
