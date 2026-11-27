package metadata

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"reflect"
	"testing"
	"unicode/utf16"
)

type identityFake struct {
	requests  []identityRequest
	responses [][]byte
	failAt    int
}

func (f *identityFake) identityControl(_ context.Context, r identityRequest) ([]byte, error) {
	f.requests = append(f.requests, r)
	if len(f.requests) == f.failAt {
		return nil, ErrOffline
	}
	return f.responses[len(f.requests)-1], nil
}
func identityFixture() [][]byte {
	desc := []byte{18, 1, 0, 2, 0, 0, 0, 64, 0xdb, 0x1e, 0x89, 0xbe, 0, 2, 1, 2, 3, 1}
	serial := []byte{66, 3}
	for _, u := range utf16.Encode([]rune("0123456789ABCDEF0123456789ABCDEF")) {
		serial = binary.LittleEndian.AppendUint16(serial, u)
	}
	return [][]byte{desc, {4, 3}, {4, 3, 9, 4}, {66, 3}, serial}
}

func TestIdentityReadProtocol(t *testing.T) {
	f := &identityFake{responses: identityFixture()}
	id, trace, err := readIdentity(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	if id.USBSerialStatus != "read_from_usb_descriptor" || id.KeyCandidate != "bmd:1edb:be89:usb-serial:0123456789ABCDEF0123456789ABCDEF" {
		t.Fatalf("%+v", id)
	}
	want := []identityRequest{{0x80, 6, 0x0100, 0, 18}, {0x80, 6, 0x0300, 0, 2}, {0x80, 6, 0x0300, 0, 4}, {0x80, 6, 0x0303, 0x0409, 2}, {0x80, 6, 0x0303, 0x0409, 66}}
	if !reflect.DeepEqual(f.requests, want) || len(trace) != 5 {
		t.Fatalf("requests: %+v", f.requests)
	}
}

func TestIdentityStopsOnDisconnectAndCancellation(t *testing.T) {
	for failAt := 1; failAt <= 5; failAt++ {
		f := &identityFake{responses: identityFixture(), failAt: failAt}
		_, trace, err := readIdentity(context.Background(), f)
		if !errors.Is(err, ErrOffline) || len(trace) != failAt || len(f.requests) != failAt {
			t.Fatalf("failure at %d: %v", failAt, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := &identityFake{}
	_, trace, err := readIdentity(ctx, f)
	if !errors.Is(err, context.Canceled) || len(trace) != 0 || len(f.requests) != 0 {
		t.Fatal("cancelled read performed I/O")
	}
}

func TestIdentityAbsentAndMalformedDescriptors(t *testing.T) {
	f := &identityFake{responses: identityFixture()}
	f.responses[0][16] = 0
	id, trace, err := readIdentity(context.Background(), f)
	if err != nil || id.USBSerialStatus != "not_advertised" || len(trace) != 1 || id.KeyCandidate != "" {
		t.Fatalf("%+v %v", id, err)
	}
	for _, mutate := range []func([][]byte){
		func(b [][]byte) { clear(b[0]) },
		func(b [][]byte) { b[0] = b[0][:15] },
		func(b [][]byte) { b[0][8] = 0 },
		func(b [][]byte) { b[1][0] = 255 },
		func(b [][]byte) { b[2][0] = 6 },
		func(b [][]byte) { clear(b[2][2:]) },
		func(b [][]byte) { b[3][1] = 1 },
		func(b [][]byte) { clear(b[4][40:]) },
	} {
		f := &identityFake{responses: identityFixture()}
		mutate(f.responses)
		if _, _, err := readIdentity(context.Background(), f); err == nil {
			t.Fatal("accepted malformed response")
		}
	}
}

func TestIdentityAllowlistAndPacket(t *testing.T) {
	r := identityRequest{0x80, 6, 0x0303, 0x0409, 66}
	b, err := encodeIdentityPacket(r)
	if err != nil || len(b) != 86 || hex.EncodeToString(b[:20]) != "0100000603030904420000000000000000000000" {
		t.Fatalf("%x %v", b, err)
	}
	// No OUT, reset, SET_DESCRIPTOR, configuration, other vendor codes or
	// unbounded descriptor buffers can enter this diagnostic transport.
	for _, r := range []identityRequest{
		{0xc0, 16, 0, 0, 16},
		{0x40, 16, 0, 0, 16}, {0x40, 20, 0, 0, 0}, {0x00, 7, 0x0303, 0x409, 66}, {0x00, 9, 1, 0, 0},
		{0xc0, 17, 0, 0, 16}, {0xc0, 16, 1, 0, 16}, {0xc0, 16, 0, 1, 16}, {0xc0, 16, 0, 0, 255},
		{0x80, 6, 0x0200, 0, 18}, {0x80, 6, 0x0101, 0, 18}, {0x80, 6, 0x0300, 0x409, 4},
		{0x80, 6, 0x0303, 0, 66}, {0x80, 6, 0x0303, 0x409, 65534}, {0x80, 6, 0x0303, 0x409, 3},
	} {
		if _, err := encodeIdentityPacket(r); err == nil {
			t.Fatalf("accepted %+v", r)
		}
	}
	if err := validateRequest(Request{Type: 0xc0, Code: 16, Length: 16}); err == nil {
		t.Fatal("identity read leaked into metadata allowlist")
	}
}

func TestUSBSerialStrictUTF16(t *testing.T) {
	for _, b := range [][]byte{nil, {0}, {0, 0}, {0, 0xd8}, {0, 0xdc}, {0, 0xd8, 65, 0}, {65, 0, 0, 0}} {
		if _, err := decodeSerial(b); err == nil {
			t.Fatalf("accepted %x", b)
		}
	}
	if s, err := decodeSerial([]byte{65, 0, 66, 0}); err != nil || s != "AB" {
		t.Fatalf("%q %v", s, err)
	}
}
