package availability

import (
	"context"
	"errors"
	"testing"
	"time"

	"lutmanager/internal/metadata"
	"lutmanager/internal/registry"
)

func TestWatchDetectsTransitionsWithoutTimestampNoise(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	states := []string{"online", "online", "offline", "unknown", "online"}
	reads, emits, active := 0, 0, false
	w := Watcher{Interval: time.Millisecond, Timeout: time.Second, Load: func(context.Context) ([]registry.Device, error) { return []registry.Device{{Serial: "A"}}, nil }, Read: func(context.Context, string) (metadata.IdentityReport, error) {
		if active {
			t.Fatal("overlapping reads")
		}
		active = true
		defer func() { active = false }()
		r := online("A")
		state := states[reads]
		reads++
		if state == "offline" {
			r.Status = "offline"
			r.Selection.Status = "offline"
			return r, metadata.ErrOffline
		}
		if state == "unknown" {
			r.Status = "identity_unresolved"
			r.Selection.Status = r.Status
			return r, errors.New("busy candidate")
		}
		return r, nil
	}}
	err := w.Run(ctx, func(s Snapshot) error {
		if active {
			t.Fatal("emitted before read completed")
		}
		wantChanged := emits != 1
		if s.Sequence != uint64(emits+1) || len(s.Devices) != 1 || s.Devices[0].State != states[emits] || s.Changed != wantChanged {
			t.Fatalf("%+v", s)
		}
		emits++
		if emits == len(states) {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) || reads != 5 || emits != 5 {
		t.Fatal(err, reads, emits)
	}
}

func TestWatchRegistryFailureInvalidatesSnapshotAndRecovers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	loads, reads, emits := 0, 0, 0
	w := Watcher{Interval: time.Millisecond, Timeout: time.Second, Load: func(context.Context) ([]registry.Device, error) {
		loads++
		if loads == 2 {
			return nil, errors.New("invalid config")
		}
		if loads == 3 {
			return []registry.Device{}, nil
		}
		return []registry.Device{{Serial: "A"}}, nil
	}, Read: func(context.Context, string) (metadata.IdentityReport, error) { reads++; return online("A"), nil }}
	err := w.Run(ctx, func(s Snapshot) error {
		emits++
		if !s.Changed {
			t.Fatal("missed transition")
		}
		if emits == 2 && (s.Type != "registry_error" || s.Error == "" || len(s.Devices) != 0) {
			t.Fatal(s)
		}
		if emits == 3 && (s.Type != "device_status_snapshot" || len(s.Devices) != 0) {
			t.Fatal(s)
		}
		if emits == 4 {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) || reads != 2 {
		t.Fatal(err, reads)
	}
}

func TestWatchCycleTimeoutRecoversWithoutOverlap(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	reads, emits := 0, 0
	w := Watcher{Interval: time.Millisecond, Timeout: 5 * time.Millisecond, Load: func(context.Context) ([]registry.Device, error) { return []registry.Device{{Serial: "A"}}, nil }, Read: func(ctx context.Context, _ string) (metadata.IdentityReport, error) {
		reads++
		if reads == 1 {
			<-ctx.Done()
			return metadata.IdentityReport{}, ctx.Err()
		}
		return online("A"), nil
	}}
	err := w.Run(ctx, func(s Snapshot) error {
		emits++
		if emits == 1 && (s.Devices[0].State != "unknown" || s.Devices[0].ProbeStatus != "timeout") {
			t.Fatal(s)
		}
		if emits == 2 {
			if s.Devices[0].State != "online" {
				t.Fatal(s)
			}
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) || reads != 2 {
		t.Fatal(err, reads)
	}
}

func TestWatchCancellationDuringReadAndOutputFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	w := Watcher{Interval: time.Hour, Timeout: time.Second, Load: func(context.Context) ([]registry.Device, error) { return []registry.Device{{Serial: "A"}}, nil }, Read: func(ctx context.Context, _ string) (metadata.IdentityReport, error) {
		cancel()
		<-ctx.Done()
		return metadata.IdentityReport{}, ctx.Err()
	}}
	if err := w.Run(ctx, func(Snapshot) error { t.Fatal("emitted cancelled scan"); return nil }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	sentinel := errors.New("output closed")
	reads := 0
	w.Read = func(context.Context, string) (metadata.IdentityReport, error) { reads++; return online("A"), nil }
	if err := w.Run(context.Background(), func(Snapshot) error { return sentinel }); !errors.Is(err, sentinel) || reads != 1 {
		t.Fatal(err, reads)
	}
}
