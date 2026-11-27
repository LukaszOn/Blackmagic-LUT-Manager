package metadata

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf16"

	"lutmanager/internal/probe"
)

type selectionSessionFake struct {
	serial                       string
	afterScanSerial              string
	apiError, closeError         error
	identityFailAt               int
	identityCalls, opens, closes int
	active                       bool
	metadata                     fakeTransport
}

func (s *selectionSessionFake) APIVersion(context.Context) ([]uint32, error) {
	return []uint32{5, 0}, s.apiError
}
func (s *selectionSessionFake) Close() error { s.closes++; s.active = false; return s.closeError }
func (s *selectionSessionFake) Control(ctx context.Context, r Request) ([]byte, error) {
	if !s.active {
		return nil, errors.New("used a closed handle")
	}
	return s.metadata.Control(ctx, r)
}
func (s *selectionSessionFake) identityControl(_ context.Context, r identityRequest) ([]byte, error) {
	if !s.active {
		return nil, errors.New("identity on a closed handle")
	}
	s.identityCalls++
	if s.identityCalls == s.identityFailAt {
		return nil, ErrOffline
	}
	serial := s.serial
	if s.identityCalls > 5 && s.afterScanSerial != "" {
		serial = s.afterScanSerial
	}
	var b []byte
	switch r.Value {
	case 0x0100:
		b = append([]byte(nil), identityFixture()[0]...)
		if serial == "" {
			b[16] = 0
		}
	case 0x0300:
		b = []byte{4, 3, 9, 4}
	case 0x0303:
		units := utf16.Encode([]rune(serial))
		b = []byte{byte(2 + 2*len(units)), 3}
		for _, u := range units {
			b = binary.LittleEndian.AppendUint16(b, u)
		}
	default:
		return nil, fmt.Errorf("unexpected request: %+v", r)
	}
	if int(r.Length) > len(b) {
		return nil, errors.New("fixture shorter than request")
	}
	return b[:r.Length], nil
}

type selectionBackendFake struct {
	snapshots    [][]probe.Device
	sessions     map[string]*selectionSessionFake
	openErrors   map[string]error
	enumerations int
	onEnumerate  func(int)
}

func (b *selectionBackendFake) Enumerate(context.Context) ([]probe.Device, error) {
	b.enumerations++
	if b.onEnumerate != nil {
		b.onEnumerate(b.enumerations)
	}
	i := b.enumerations - 1
	if i >= len(b.snapshots) {
		i = len(b.snapshots) - 1
	}
	return b.snapshots[i], nil
}
func (b *selectionBackendFake) Open(_ context.Context, path string) (deviceSession, error) {
	if err := b.openErrors[path]; err != nil {
		return nil, err
	}
	s := b.sessions[path]
	if s == nil {
		return nil, errors.New("unexpected path")
	}
	if s.active {
		return nil, errors.New("opened twice")
	}
	s.opens++
	s.active = true
	return s, nil
}
func selectionFixture(serials ...string) (*selectionBackendFake, []probe.Device, []*selectionSessionFake) {
	b := &selectionBackendFake{sessions: map[string]*selectionSessionFake{}, openErrors: map[string]error{}}
	var devices []probe.Device
	var sessions []*selectionSessionFake
	for i, serial := range serials {
		d := validDevice()
		d.InstanceID = fmt.Sprintf(`USB\VID_1EDB&PID_BE89&MI_00\PORT-%d`, i)
		d.Interfaces[0].Path = `\\?\` + strings.ReplaceAll(d.InstanceID, `\`, "#") + "#" + interfaceGUID
		s := &selectionSessionFake{serial: serial, metadata: fakeTransport{response: []byte(fmt.Sprintf("MOCK device %d\x00", i))}}
		devices = append(devices, d)
		sessions = append(sessions, s)
		b.sessions[d.Interfaces[0].Path] = s
	}
	b.snapshots = [][]probe.Device{devices}
	return b, devices, sessions
}

func TestSerialSelectionReadsOnlyMatchingHandle(t *testing.T) {
	b, devices, sessions := selectionFixture("SERIAL-A", "SERIAL-B", "SERIAL-C")
	// Lying cached hints must not influence selection.
	devices[0].SerialCandidate = "SERIAL-B"
	b.onEnumerate = func(n int) {
		if n == 2 && (!sessions[1].active || sessions[1].closes != 0) {
			t.Fatal("matching handle was released during scan")
		}
	}
	r, err := runSerialRead(context.Background(), "SERIAL-B", b)
	if err != nil {
		t.Fatal(err)
	}
	if r.Device.InstanceID != devices[1].InstanceID || r.Identity.USBSerial != "SERIAL-B" || r.Fields[0].Value != "MOCK device 1" || r.USBControlAttempts != 29 || !r.Selection.SnapshotChecked {
		t.Fatalf("%+v", r)
	}
	for i, s := range sessions {
		if s.opens != 1 || s.closes != 1 || s.active {
			t.Fatalf("session %d: %+v", i, s)
		}
		want := 0
		if i == 1 {
			want = 9
		}
		if len(s.metadata.requests) != want {
			t.Fatalf("metadata sent to wrong device %d", i)
		}
		if !r.Selection.Candidates[i].HandleClosed {
			t.Fatalf("unclosed candidate %d", i)
		}
	}
}

func TestSerialSelectionFollowsChangedPnPWithoutCache(t *testing.T) {
	b, devices, sessions := selectionFixture("SERIAL-A")
	r, err := runSerialRead(context.Background(), "SERIAL-A", b)
	if err != nil {
		t.Fatal(err)
	}
	oldID := r.Device.InstanceID
	newDevice := validDevice()
	newDevice.InstanceID = `USB\VID_1EDB&PID_BE89&MI_00\NEW-PORT`
	newDevice.Interfaces[0].Path = `\\?\` + strings.ReplaceAll(newDevice.InstanceID, `\`, "#") + "#" + interfaceGUID
	delete(b.sessions, devices[0].Interfaces[0].Path)
	b.sessions[newDevice.Interfaces[0].Path] = sessions[0]
	b.snapshots = [][]probe.Device{{newDevice}}
	r, err = runSerialRead(context.Background(), "SERIAL-A", b)
	if err != nil || r.Device.InstanceID == oldID || r.Device.InstanceID != newDevice.InstanceID || sessions[0].opens != 2 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestSerialSelectionFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		name           string
		mutate         func(*selectionBackendFake, []probe.Device, []*selectionSessionFake)
		serial, status string
	}{
		{"missing", func(*selectionBackendFake, []probe.Device, []*selectionSessionFake) {}, "MISSING", "offline"},
		{"case_sensitive", func(*selectionBackendFake, []probe.Device, []*selectionSessionFake) {}, "serial-a", "offline"},
		{"duplicate", func(_ *selectionBackendFake, _ []probe.Device, s []*selectionSessionFake) { s[1].serial = "SERIAL-A" }, "SERIAL-A", "ambiguous_device"},
		{"unreadable_peer", func(_ *selectionBackendFake, _ []probe.Device, s []*selectionSessionFake) { s[1].identityFailAt = 1 }, "SERIAL-A", "identity_unresolved"},
		{"no_serial_peer", func(_ *selectionBackendFake, _ []probe.Device, s []*selectionSessionFake) { s[1].serial = "" }, "SERIAL-A", "identity_unresolved"},
		{"busy_peer", func(b *selectionBackendFake, d []probe.Device, _ []*selectionSessionFake) {
			b.openErrors[d[1].Interfaces[0].Path] = ErrBusy
		}, "SERIAL-A", "identity_unresolved"},
		{"bad_driver_peer", func(_ *selectionBackendFake, d []probe.Device, _ []*selectionSessionFake) {
			d[1].DriverVersion = "unknown"
		}, "SERIAL-A", "identity_unresolved"},
		{"api_error", func(_ *selectionBackendFake, _ []probe.Device, s []*selectionSessionFake) {
			s[1].apiError = errors.New("wrong API")
		}, "SERIAL-A", "identity_unresolved"},
		{"close_peer", func(_ *selectionBackendFake, _ []probe.Device, s []*selectionSessionFake) {
			s[1].closeError = errors.New("close failed")
		}, "SERIAL-A", "identity_unresolved"},
		{"unplug_before_use", func(_ *selectionBackendFake, _ []probe.Device, s []*selectionSessionFake) { s[0].identityFailAt = 6 }, "SERIAL-A", "offline"},
		{"identity_changed", func(_ *selectionBackendFake, _ []probe.Device, s []*selectionSessionFake) {
			s[0].afterScanSerial = "SERIAL-X"
		}, "SERIAL-A", "device_set_changed"},
		{"new_device", func(b *selectionBackendFake, d []probe.Device, _ []*selectionSessionFake) {
			b.snapshots = [][]probe.Device{d, append(append([]probe.Device(nil), d...), validDevice())}
		}, "SERIAL-A", "device_set_changed"},
		{"removed_device", func(b *selectionBackendFake, d []probe.Device, _ []*selectionSessionFake) {
			b.snapshots = [][]probe.Device{d, d[1:]}
		}, "SERIAL-A", "device_set_changed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, d, sessions := selectionFixture("SERIAL-A", "SERIAL-B")
			tc.mutate(b, d, sessions)
			r, err := runSerialRead(context.Background(), tc.serial, b)
			if err == nil || r.Status != tc.status || r.Device != nil || len(r.Transfers) != 0 {
				t.Fatalf("report=%+v err=%v", r, err)
			}
			for _, s := range sessions {
				if s.active || s.opens != s.closes || len(s.metadata.requests) != 0 {
					t.Fatalf("leak or metadata after failed selection: %+v", s)
				}
			}
		})
	}
}

func TestSerialIdentityAndCloseFailure(t *testing.T) {
	b, _, sessions := selectionFixture("SERIAL-A")
	r, err := runSerialIdentity(context.Background(), "SERIAL-A", b)
	if err != nil || r.Status != "identity_read_from_device" || r.USBControlAttempts != 10 || !r.HandleClosed || len(sessions[0].metadata.requests) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	sessions[0].closeError = errors.New("close failed")
	r, err = runSerialIdentity(context.Background(), "SERIAL-A", b)
	if err == nil || r.HandleClosed || r.Status != "error" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestSerialSelectionCancellationAndEmptySet(t *testing.T) {
	b, _, sessions := selectionFixture("SERIAL-A")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, err := runSerialRead(ctx, "SERIAL-A", b)
	if !errors.Is(err, context.Canceled) || r.USBControlAttempts != 0 || b.enumerations != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	b.onEnumerate = func(n int) {
		if n == 2 {
			cancel()
		}
	}
	r, err = runSerialRead(ctx, "SERIAL-A", b)
	if !errors.Is(err, context.Canceled) || sessions[0].closes != 1 || len(sessions[0].metadata.requests) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	empty, _, _ := selectionFixture()
	r, err = runSerialRead(context.Background(), "SERIAL-A", empty)
	if !errors.Is(err, ErrOffline) || r.USBControlAttempts != 0 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestSerialSelectionRefusesUnidentifiedCompositeParent(t *testing.T) {
	parent := probe.Device{InstanceID: `USB\VID_1EDB&PID_BE89\UNIDENTIFIED`, Service: "usbccgp"}
	for _, hasChild := range []bool{false, true} {
		b, d, sessions := selectionFixture("SERIAL-A")
		if hasChild {
			b.snapshots = [][]probe.Device{append(d, parent)}
		} else {
			b.snapshots = [][]probe.Device{{parent}}
		}
		r, err := runSerialRead(context.Background(), "SERIAL-A", b)
		if !errors.Is(err, ErrIdentityUnresolved) || r.Status != "identity_unresolved" || r.USBControlAttempts != 0 || sessions[0].opens != 0 {
			t.Fatalf("%+v %v", r, err)
		}
	}
	b, d, _ := selectionFixture("SERIAL-A")
	d[0].ParentID = parent.InstanceID
	b.snapshots = [][]probe.Device{append(d, parent)}
	if _, err := runSerialRead(context.Background(), "SERIAL-A", b); err != nil {
		t.Fatal(err)
	}
}
