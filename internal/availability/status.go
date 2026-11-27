// Package availability observes USB identity without persisting connection state.
package availability

import (
	"context"
	"errors"
	"time"

	"lutmanager/internal/metadata"
	"lutmanager/internal/registry"
)

type Reader func(context.Context, string) (metadata.IdentityReport, error)

type Status struct {
	Device      registry.Device          `json:"device"`
	State       string                   `json:"state"`
	ProbeStatus string                   `json:"probe_status"`
	CheckedAt   time.Time                `json:"checked_at"`
	Error       string                   `json:"error,omitempty"`
	Diagnostic  *metadata.IdentityReport `json:"diagnostic,omitempty"`
}

// Check never substitutes a cached online result when an observation fails.
// A complete diagnostic is retained even on failure, including candidate errors.
func Check(ctx context.Context, device registry.Device, read Reader) Status {
	s := Status{Device: device, State: "unknown", ProbeStatus: "error", CheckedAt: time.Now().UTC()}
	if err := ctx.Err(); err != nil {
		s.ProbeStatus = metadata.ErrorStatus(err)
		s.Error = err.Error()
		return s
	}
	if device.Serial == "" || read == nil {
		s.Error = "missing serial or identity reader"
		return s
	}
	r, err := read(ctx, device.Serial)
	s.CheckedAt = time.Now().UTC()
	if err != nil {
		s.Error = err.Error()
	}
	if ctx.Err() != nil {
		err = ctx.Err()
		s.Error = err.Error()
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		s.ProbeStatus = metadata.ErrorStatus(err)
		return s // a killed worker may have incomplete output: no fabricated counters
	}
	if r.SchemaVersion != 1 || r.Mode != "real" || !r.ReadOnly || r.SettingWrites != 0 || r.Selection == nil || r.Selection.RequestedSerial != device.Serial {
		if s.Error == "" {
			s.Error = "missing or inconsistent identity diagnostic"
		}
		return s
	}
	s.Diagnostic = &r
	s.ProbeStatus = r.Status
	if err == nil && r.Status == "identity_read_from_device" && r.Selection.Status == "selected_by_usb_serial" && r.Selection.SnapshotChecked && r.Identity.USBSerial == device.Serial && r.Identity.USBSerialStatus == "read_from_usb_descriptor" && r.HandleClosed && r.Device != nil && r.Device.Description == registry.Model && r.Device.SupportedModel {
		s.State = "online"
		return s
	}
	if r.Status == "offline" && r.Selection.Status == "offline" {
		s.State = "offline"
		return s
	}
	if s.Error == "" {
		s.Error = r.Error
	}
	if s.Error == "" {
		s.Error = "identity observation did not confirm availability"
	}
	return s
}

// ExitCode treats a confirmed absence as a successful status observation.
func (s Status) ExitCode() int {
	if s.ProbeStatus == "timeout" || s.ProbeStatus == "cancelled" {
		return 3
	}
	if s.State == "online" || s.State == "offline" {
		return 0
	}
	return 1
}
