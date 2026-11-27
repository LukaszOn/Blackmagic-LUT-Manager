package upload

import (
	"context"
	"errors"
	"fmt"
	"lutmanager/internal/lut"
	"strings"
	"sync"
	"time"
)

const Model = "Micro Converter BiDirectional SDI/HDMI 12G"

// A future native implementation must inspect the same retained handle, verify
// binding/driver and fresh descriptor serial, honor cancellation and close it.
// The native candidate is guarded separately; hardware uploads are unverified.
type Target struct {
	VID, PID                                    uint16
	Serial, Model, Firmware                     string
	IdentityVerified, DriverVerified, Simulated bool
}
type Request struct {
	Type, Code           byte
	Value, Index, Length uint16
	Payload              []byte
}
type Reply struct {
	Data        []byte
	Transferred int
	// Empty/exact means the adapter provides a transfer count. driver_buffer
	// means only the proprietary IOCTL buffer length is available.
	CountEvidence string
}

const DriverBufferCount = "driver_buffer"

type Session interface {
	Inspect(context.Context) (Target, error)
	Control(context.Context, Request) (Reply, error)
	Close() error
}
type OpenFunc func(context.Context, string) (Session, error)
type Options struct{ Timeout, TransferTimeout time.Duration }
type Progress struct {
	State   string `json:"state"`
	Sent    int    `json:"sent"`
	Total   int    `json:"total"`
	Percent int    `json:"percent"`
}
type Result struct {
	Mode               string `json:"mode"`
	Serial             string `json:"serial"`
	Name               string `json:"name"`
	State              string `json:"state"`
	BytesSent          int    `json:"bytes_sent"`
	BytesAcknowledged  int    `json:"bytes_acknowledged"`
	CountEvidence      string `json:"count_evidence"`
	TotalBytes         int    `json:"total_bytes"`
	ControlAttempts    int    `json:"control_attempts"`
	ValueWriteAttempts int    `json:"value_write_attempts"`
	NameConfirmed      bool   `json:"name_confirmed"`
	HardwareVerified   bool   `json:"hardware_verified"`
	HandleClosed       bool   `json:"handle_closed"`
	Error              string `json:"error,omitempty"`
}
type Engine struct {
	open   OpenFunc
	mu     sync.Mutex
	gates  map[string]chan struct{}
	unsafe map[string]bool
}

func NewEngine(open OpenFunc) *Engine {
	return &Engine{open: open, gates: map[string]chan struct{}{}, unsafe: map[string]bool{}}
}

// One gate for the whole session, not individual chunks. Different serials can
// run concurrently. Waiting is cancellable and never opens a USB handle.
func (e *Engine) gate(serial string) chan struct{} {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.gates[serial] == nil {
		e.gates[serial] = make(chan struct{}, 1)
	}
	return e.gates[serial]
}

// Run never retries and never skips an upload based on a matching name. Progress
// callbacks are synchronous, must return quickly, and must not call Run itself.
func (e *Engine) Run(parent context.Context, serial string, plan Plan, opts Options, progress func(Progress)) (result Result, err error) {
	result = Result{Mode: "unverified_transport", Serial: serial, Name: plan.name, State: "error", TotalBytes: len(plan.data), CountEvidence: "exact"}
	if e == nil || e.open == nil || serial == "" || strings.TrimSpace(serial) != serial || len(serial) > 256 || len(plan.data) != lut.PackedBytes || plan.name == "" || opts.Timeout < 0 || opts.TransferTimeout < 0 {
		err = errors.New("Invalid upload plan, converter or transport")
		result.Error = err.Error()
		return result, err
	}
	if opts.Timeout == 0 {
		opts.Timeout = 2 * time.Minute
	}
	if opts.TransferTimeout == 0 {
		opts.TransferTimeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, opts.Timeout)
	defer cancel()
	emit := func(state string, percent int) {
		result.State = state
		if progress != nil {
			progress(Progress{state, result.BytesAcknowledged, len(plan.data), percent})
		}
	}
	emit("queued", 0)
	if err := ctx.Err(); err != nil {
		result.Error = err.Error()
		emit("cancelled", 0)
		return result, err
	}
	gate := e.gate(serial)
	select {
	case gate <- struct{}{}:
		defer func() { <-gate }()
	case <-ctx.Done():
		result.State = "cancelled"
		result.Error = ctx.Err().Error()
		emit("cancelled", 0)
		return result, ctx.Err()
	}
	var session Session
	defer func() {
		if session != nil {
			closeErr := session.Close()
			result.HandleClosed = closeErr == nil
			if closeErr != nil {
				e.mu.Lock()
				e.unsafe[serial] = true
				e.mu.Unlock()
				err = errors.Join(err, fmt.Errorf("close session: %w", closeErr))
			}
		}
		if err != nil {
			state := "error"
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				state = "cancelled"
			}
			if result.ValueWriteAttempts > 0 {
				state = "unverified"
			}
			result.Error = err.Error()
			emit(state, result.BytesAcknowledged*90/len(plan.data))
		} else {
			emit("name_confirmed", 100)
		}
	}()
	if err = ctx.Err(); err != nil {
		return result, err
	}
	e.mu.Lock()
	quarantined := e.unsafe[serial]
	e.mu.Unlock()
	if quarantined {
		return result, errors.New("The previous session did not close. Further operations on this converter are blocked.")
	}
	emit("opening", 0)
	session, err = e.open(ctx, serial)
	if err != nil {
		return result, err
	}
	if session == nil {
		return result, errors.New("The transport did not open a session")
	}
	emit("checking", 0)
	one, done := context.WithTimeout(ctx, opts.TransferTimeout)
	target, inspectErr := session.Inspect(one)
	if inspectErr == nil {
		inspectErr = one.Err()
	}
	done()
	if target.Simulated {
		result.Mode = "simulation"
	} else {
		result.Mode = "real"
	}
	if inspectErr != nil {
		return result, inspectErr
	}
	if target.VID != 0x1edb || target.PID != 0xbe89 || target.Model != Model || target.Serial != serial || !target.IdentityVerified || !target.DriverVerified || target.Firmware == "" {
		return result, errors.New("Could not confirm the converter identity, model or driver")
	}
	call := func(req Request) (Reply, error) {
		if err := ctx.Err(); err != nil {
			return Reply{}, err
		}
		one, cancel := context.WithTimeout(ctx, opts.TransferTimeout)
		defer cancel()
		req.Payload = append([]byte(nil), req.Payload...)
		result.ControlAttempts++
		if req.Type == 0x40 && req.Code == 13 {
			result.ValueWriteAttempts++
		}
		reply, err := session.Control(one, req)
		if err == nil {
			err = one.Err()
		}
		if err != nil {
			return reply, err
		}
		if reply.CountEvidence == DriverBufferCount {
			result.CountEvidence = DriverBufferCount
		} else if reply.CountEvidence != "" && reply.CountEvidence != "exact" {
			return reply, errors.New("Unknown transfer length confirmation type")
		}
		if req.Type&0x80 == 0 {
			if reply.Transferred != int(req.Length) || len(reply.Data) != 0 {
				return reply, errors.New("The OUT transfer was incomplete. No retry was attempted.")
			}
		} else if reply.Transferred != len(reply.Data) || reply.Transferred < 1 || reply.Transferred > int(req.Length) {
			return reply, errors.New("Invalid IN transfer length")
		}
		return reply, nil
	}
	emit("uploading", 0)
	if err = sendField(call, "LutData", plan.data, func(n int, reply Reply) {
		result.BytesAcknowledged += n
		if reply.CountEvidence != DriverBufferCount {
			result.BytesSent += n
		}
		emit("uploading", result.BytesAcknowledged*90/len(plan.data))
	}); err != nil {
		return result, err
	}
	emit("naming", 92)
	if err = sendField(call, "LutName", []byte(plan.name), nil); err != nil {
		return result, err
	}
	emit("verifying", 96)
	var name string
	name, err = readName(call)
	if err != nil {
		return result, err
	}
	if name != plan.name {
		return result, fmt.Errorf("Unexpected LUT name after writing: %q", name)
	}
	result.NameConfirmed = true
	// Completion confirms only the protocol sequence and name readback. Unknown
	// USB lengths stay explicit in CountEvidence/BytesSent; they do not fabricate
	// a transfer failure or verify image/payload. Actual failures still stop above.
	return result, nil
}
