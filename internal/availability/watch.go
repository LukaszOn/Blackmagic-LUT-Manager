package availability

import (
	"context"
	"errors"
	"reflect"
	"time"

	"lutmanager/internal/registry"
)

type Snapshot struct {
	Type       string    `json:"type"`
	Sequence   uint64    `json:"sequence"`
	ObservedAt time.Time `json:"observed_at"`
	Changed    bool      `json:"changed"`
	Devices    []Status  `json:"devices"`
	Error      string    `json:"error,omitempty"`
}

type Watcher struct {
	Load     func(context.Context) ([]registry.Device, error)
	Read     Reader
	Interval time.Duration
	Timeout  time.Duration
}

type watchDeviceKey struct {
	Device                                registry.Device
	State, ProbeStatus, Error, InstanceID string
}
type watchKey struct {
	Type, Error string
	Devices     []watchDeviceKey
}

// Run emits a complete replacement snapshot after each scan. Scans and readers
// never overlap. Interval is a pause AFTER completion, so slow scans do not queue.
// Load and Read must honor context; the native reader uses an isolated worker.
func (w Watcher) Run(ctx context.Context, emit func(Snapshot) error) error {
	if w.Load == nil || w.Read == nil || emit == nil || w.Interval <= 0 || w.Timeout <= 0 {
		return errors.New("invalid watcher options")
	}
	var previous *watchKey
	for sequence := uint64(1); ; sequence++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		scan, cancel := context.WithTimeout(ctx, w.Timeout)
		snapshot := Snapshot{Type: "device_status_snapshot", Sequence: sequence, Devices: []Status{}}
		devices, err := w.Load(scan)
		if err != nil {
			snapshot.Type, snapshot.Error = "registry_error", err.Error()
		} else {
			for _, device := range devices {
				snapshot.Devices = append(snapshot.Devices, Check(scan, device, w.Read))
			}
		}
		cancel()
		if err := ctx.Err(); err != nil {
			return err
		}
		snapshot.ObservedAt = time.Now().UTC()
		key := watchKey{Type: snapshot.Type, Error: snapshot.Error, Devices: []watchDeviceKey{}}
		for _, s := range snapshot.Devices {
			k := watchDeviceKey{Device: s.Device, State: s.State, ProbeStatus: s.ProbeStatus, Error: s.Error}
			if s.Diagnostic != nil && s.Diagnostic.Device != nil {
				k.InstanceID = s.Diagnostic.Device.InstanceID
			}
			key.Devices = append(key.Devices, k)
		}
		snapshot.Changed = previous == nil || !reflect.DeepEqual(*previous, key)
		if err := emit(snapshot); err != nil {
			return err
		}
		previous = &key
		timer := time.NewTimer(w.Interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
