package availability

import (
	"context"
	"errors"
	"testing"

	"lutmanager/internal/metadata"
	"lutmanager/internal/probe"
	"lutmanager/internal/registry"
)

// This is a synthetic report shaped like the real worker output, not USB I/O.
func online(serial string) metadata.IdentityReport {
	return metadata.IdentityReport{SchemaVersion: 1, Mode: "real", ReadOnly: true, Status: "identity_read_from_device", HandleClosed: true, Device: &probe.Device{Description: registry.Model, SupportedModel: true}, Identity: metadata.Identity{USBSerial: serial, USBSerialStatus: "read_from_usb_descriptor"}, Selection: &metadata.SerialSelection{RequestedSerial: serial, Status: "selected_by_usb_serial", SnapshotChecked: true}}
}

func TestFreshObservationReplacesOnlineWithOfflineAndBack(t *testing.T) {
	d := registry.Device{Serial: "A"}
	for _, state := range []string{"online", "offline", "online"} {
		s := Check(context.Background(), d, func(_ context.Context, serial string) (metadata.IdentityReport, error) {
			r := online(serial)
			if state == "offline" {
				r.Status = "offline"
				r.Selection.Status = "offline"
				r.Identity = metadata.Identity{}
				r.Device = nil
				r.HandleClosed = false
				return r, metadata.ErrOffline
			}
			return r, nil
		})
		if s.State != state || s.ExitCode() != 0 || s.CheckedAt.IsZero() {
			t.Fatalf("%+v", s)
		}
	}
}

func TestFailedOrInconsistentIdentityNeverMeansOnlineOrOffline(t *testing.T) {
	for _, modify := range []func(*metadata.IdentityReport){
		func(r *metadata.IdentityReport) { r.Identity.USBSerial = "B" },
		func(r *metadata.IdentityReport) { r.HandleClosed = false },
		func(r *metadata.IdentityReport) { r.Selection.SnapshotChecked = false },
		func(r *metadata.IdentityReport) { r.Selection.RequestedSerial = "B" },
		func(r *metadata.IdentityReport) { r.Mode = "mock" },
		func(r *metadata.IdentityReport) { r.ReadOnly = false },
		func(r *metadata.IdentityReport) { r.SettingWrites = 1 },
		func(r *metadata.IdentityReport) { r.Status = "identity_unresolved"; r.Selection.Status = r.Status },
		func(r *metadata.IdentityReport) { r.Status = "busy"; r.Selection.Status = r.Status },
		func(r *metadata.IdentityReport) { r.Status = "ambiguous_device"; r.Selection.Status = r.Status },
		func(r *metadata.IdentityReport) { r.Status = "device_set_changed"; r.Selection.Status = r.Status },
		func(r *metadata.IdentityReport) { r.Status = "offline" }, // inconsistent selection
	} {
		s := Check(context.Background(), registry.Device{Serial: "A"}, func(context.Context, string) (metadata.IdentityReport, error) {
			r := online("A")
			modify(&r)
			return r, nil
		})
		if s.State != "unknown" || s.ExitCode() != 1 || s.Error == "" {
			t.Fatalf("%+v", s)
		}
	}
}

func TestCancellationAndMissingOutputAreUnknown(t *testing.T) {
	for _, err := range []error{context.Canceled, context.DeadlineExceeded, errors.New("worker failed")} {
		s := Check(context.Background(), registry.Device{Serial: "A"}, func(context.Context, string) (metadata.IdentityReport, error) { return metadata.IdentityReport{}, err })
		want := 1
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			want = 3
		}
		if s.State != "unknown" || s.ExitCode() != want || s.Diagnostic != nil {
			t.Fatalf("%+v", s)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := Check(ctx, registry.Device{Serial: "A"}, func(context.Context, string) (metadata.IdentityReport, error) {
		t.Fatal("I/O after cancellation")
		return metadata.IdentityReport{}, nil
	})
	if s.ExitCode() != 3 {
		t.Fatal(s)
	}
}
