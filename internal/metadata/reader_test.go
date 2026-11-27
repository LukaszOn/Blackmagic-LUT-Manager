package metadata

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"lutmanager/internal/probe"
)

type fakeTransport struct {
	requests []Request
	failAt   int
	response []byte
}

func (f *fakeTransport) Control(_ context.Context, r Request) ([]byte, error) {
	f.requests = append(f.requests, r)
	if f.failAt == len(f.requests) {
		return nil, errors.New("disconnected")
	}
	if r.Length == 2 {
		return []byte{0x34, 0x12}, nil
	}
	if r.Type&0x80 == 0 {
		return nil, nil
	}
	if f.response != nil {
		return f.response, nil
	}
	return []byte("MOCK value\x00"), nil
}

func TestReadSequenceAndAllowlist(t *testing.T) {
	f := &fakeTransport{}
	fields, trace, err := NewReader(f).ReadAll(context.Background())
	if err != nil || len(trace) != 9 || len(f.requests) != 9 {
		t.Fatalf("%v / %v", trace, err)
	}
	want := []Request{
		{Type: 0xa1, Code: 1, Length: 2}, {Type: 0x21, Code: 2, Value: 0x1234, Length: 10, Payload: []byte("DeviceName")}, {Type: 0xa1, Code: 3, Value: 0x1234, Length: 255},
		{Type: 0xa1, Code: 1, Length: 2}, {Type: 0x21, Code: 2, Value: 0x1234, Length: 14, Payload: []byte("ReleaseVersion")}, {Type: 0xa1, Code: 3, Value: 0x1234, Length: 255},
		{Type: 0xc0, Code: 10, Length: 2}, {Type: 0x40, Code: 11, Value: 0x1234, Length: 7, Payload: []byte("LutName")}, {Type: 0xc0, Code: 12, Value: 0x1234, Length: 255},
	}
	if !reflect.DeepEqual(f.requests, want) {
		t.Fatalf("sequence: %#v", f.requests)
	}
	for _, field := range fields {
		if field.Status != "read_from_device" || field.Value != "MOCK value" {
			t.Fatal(field)
		}
	}
	for _, r := range want {
		if err := validateRequest(r); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNeverRetryOrContinueAfterError(t *testing.T) {
	for failure := 1; failure <= 9; failure++ {
		f := &fakeTransport{failAt: failure}
		fields, trace, err := NewReader(f).ReadAll(context.Background())
		if err == nil || len(trace) != failure || len(f.requests) != failure {
			t.Fatalf("failure %d: trace=%v err=%v", failure, trace, err)
		}
		failedField := (failure - 1) / 3
		if fields[failedField].Status != "error" {
			t.Fatal(fields)
		}
		for _, field := range fields[failedField+1:] {
			if field.Status != "not_attempted" {
				t.Fatal(fields)
			}
		}
	}
}

func TestDangerousRequestsCannotReachDriver(t *testing.T) {
	for _, r := range []Request{
		{Type: 0x40, Code: 13, Length: 1, Payload: []byte{1}}, // vendor value write
		{Type: 0x21, Code: 4, Length: 1, Payload: []byte{1}},  // system value write
		{Type: 0x40, Code: 20},                                // reset
		{Type: 0, Code: 9, Value: 1},                          // set configuration
		{Type: 0x40, Code: 11, Length: 7, Payload: []byte("LutData")},
		{Type: 0x40, Code: 11, Length: 10, Payload: []byte("DeviceName")},
		{Type: 0x21, Code: 2, Length: 11, Payload: []byte("DeviceName\x00")},
		{Type: 0xa1, Code: 1, Value: 1, Length: 2},
		{Type: 0xa1, Code: 1, Length: 255},
		{Type: 0xc0, Code: 12, Length: 4096},
		{Type: 0xc1, Code: 12, Length: 255},
	} {
		if _, err := encodePacket(r); err == nil {
			t.Fatalf("accepted unsafe request: %+v", r)
		}
	}
}

func TestDriverPacketGoldenBytes(t *testing.T) {
	r := Request{Type: 0x40, Code: 11, Value: 0x1234, Length: 7, Payload: []byte("LutName")}
	b, err := encodePacket(r)
	want := []byte{0, 2, 0, 11, 0x34, 0x12, 0, 0, 7, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 'L', 'u', 't', 'N', 'a', 'm', 'e'}
	if err != nil || !bytes.Equal(b, want) {
		t.Fatalf("packet=%x err=%v", b, err)
	}
	r = Request{Type: 0xa1, Code: 1, Length: 2}
	b, err = encodePacket(r)
	want = []byte{1, 1, 1, 1, 0, 0, 0, 0, 2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	if err != nil || !bytes.Equal(b, want) {
		t.Fatalf("packet=%x err=%v", b, err)
	}
	b[20], b[21] = 0x34, 0x12
	got, err := decodePacket(r, b, 22)
	if err != nil || !bytes.Equal(got, []byte{0x34, 0x12}) {
		t.Fatalf("%x %v", got, err)
	}
	for _, n := range []uint32{0, 2, 20, 21, 23} {
		if _, err := decodePacket(r, b, n); err == nil {
			t.Fatalf("accepted size %d", n)
		}
	}
}

func TestValueValidation(t *testing.T) {
	for _, tc := range []struct {
		raw     []byte
		want    string
		invalid bool
	}{
		{[]byte("MOCK\x00padding"), "MOCK", false},
		{[]byte("żółć"), "żółć", false},
		{make([]byte, 255), "", false}, // an empty LUT name is not an error
		{nil, "", true}, {[]byte{0xff, 0}, "", true}, {[]byte("x\n"), "", true},
		{[]byte(strings.Repeat("x", 255)), "", true},
		{make([]byte, 256), "", true},
	} {
		value, err := decodeValue(tc.raw)
		if (err != nil) != tc.invalid || value != tc.want {
			t.Fatalf("%x: %q %v", tc.raw, value, err)
		}
	}
}

type blockingTransport struct {
	entered chan struct{}
	unblock chan struct{}
	once    sync.Once
}

func (b *blockingTransport) Control(_ context.Context, r Request) ([]byte, error) {
	b.once.Do(func() { close(b.entered); <-b.unblock })
	if r.Length == 2 {
		return []byte{1, 0}, nil
	}
	if r.Type&0x80 != 0 {
		return []byte("MOCK\x00"), nil
	}
	return nil, nil
}

func TestEmptyIdentityIsNotReportedAsSuccessfulRead(t *testing.T) {
	f := &fakeTransport{response: []byte{0}}
	fields, trace, err := NewReader(f).ReadAll(context.Background())
	if err == nil || len(trace) != 3 || fields[0].Status != "error" || fields[1].Status != "not_attempted" {
		t.Fatalf("fields=%v trace=%v err=%v", fields, trace, err)
	}
}

func TestQueueCancellationDoesNotInterleaveTransactions(t *testing.T) {
	b := &blockingTransport{entered: make(chan struct{}), unblock: make(chan struct{})}
	r := NewReader(b)
	done := make(chan error, 1)
	go func() { _, _, err := r.ReadAll(context.Background()); done <- err }()
	<-b.entered
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, trace, err := r.ReadAll(ctx)
	close(b.unblock)
	if !errors.Is(err, context.DeadlineExceeded) || len(trace) != 0 {
		t.Fatalf("queued operation sent requests: %v %v", trace, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func validDevice() probe.Device {
	id := `USB\VID_1EDB&PID_BE89&MI_00\MOCK`
	return probe.Device{InstanceID: id, Description: "Micro Converter BiDirectional SDI/HDMI 12G", Service: "MicroConverters.NTamd64", DriverProvider: "Blackmagic Design", DriverVersion: "12.2.1.0", Interfaces: []probe.Interface{{ClassGUID: interfaceGUID, Path: `\\?\` + strings.ReplaceAll(id, `\`, "#") + "#" + interfaceGUID}}}
}

func TestDeviceSelectionFailsClosed(t *testing.T) {
	d := validDevice()
	if _, _, err := selectDevice([]probe.Device{d}, ""); err != nil {
		t.Fatal(err)
	}
	for _, modify := range []func(*probe.Device){
		func(d *probe.Device) { d.InstanceID = `USB\VID_1EDB&PID_BE90&MI_00\MOCK` },
		func(d *probe.Device) { d.Description = "Different converter" },
		func(d *probe.Device) { d.Service = "WinUSB" },
		func(d *probe.Device) { d.DriverVersion = "12.3.0.0" },
		func(d *probe.Device) { d.DriverProvider = "Other" },
		func(d *probe.Device) { d.Interfaces = nil },
		func(d *probe.Device) { d.Interfaces[0].Path = `\\?\OTHER` },
	} {
		d := validDevice()
		modify(&d)
		if _, _, err := selectDevice([]probe.Device{d}, ""); err == nil {
			t.Fatal("unsafe device accepted", d)
		}
	}
	if _, _, err := selectDevice([]probe.Device{d, d}, ""); err == nil {
		t.Fatal("ambiguous devices accepted")
	}
	if _, _, err := selectDevice([]probe.Device{d}, "OTHER"); err == nil {
		t.Fatal("wrong selection accepted")
	}
	if _, _, err := selectDevice(nil, ""); err == nil {
		t.Fatal("no device accepted")
	}
}
