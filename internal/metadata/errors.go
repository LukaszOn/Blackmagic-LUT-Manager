package metadata

import (
	"context"
	"errors"
	"syscall"
)

var ErrOffline = errors.New("selected converter is not connected")
var ErrBusy = errors.New("converter is busy in another LUT Manager process")
var ErrAmbiguous = errors.New("multiple converters require an explicit --device or --serial selection")
var ErrIdentityUnresolved = errors.New("cannot identify every candidate; serial selection refused")
var ErrDuplicateSerial = errors.New("multiple converters report the requested USB serial")
var ErrSelectionChanged = errors.New("device set or identity changed during serial selection; run a new command")

// ErrorStatus retains the underlying error; callers must not infer disconnect
// from generic I/O failure, access denied, or a malformed driver response.
func ErrorStatus(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, ErrIdentityUnresolved):
		return "identity_unresolved"
	case errors.Is(err, ErrDuplicateSerial):
		return "ambiguous_device"
	case errors.Is(err, ErrSelectionChanged):
		return "device_set_changed"
	case errors.Is(err, ErrOffline):
		return "offline"
	case errors.Is(err, ErrBusy), errors.Is(err, ErrOutputWriterConflict):
		return "busy"
	case errors.Is(err, ErrAmbiguous):
		return "ambiguous_device"
	}
	return nativeErrorStatus(err)
}

func errorCode(err error) uint32 {
	var code syscall.Errno
	if errors.As(err, &code) {
		return uint32(code)
	}
	return 0
}
