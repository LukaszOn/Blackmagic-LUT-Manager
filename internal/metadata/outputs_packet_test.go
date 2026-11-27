package metadata

import (
	"context"
	"encoding/binary"
	"errors"
	"testing"
)

func TestOutputPacketsRestrictLabelsValuesAndSequence(t *testing.T) {
	for _, bad := range []Request{{Type: 0x40, Code: 20}, {Type: 0x40, Code: 11, Length: 7, Payload: []byte("LutData")}, {Type: 0x40, Code: 13, Length: 1, Payload: []byte{0xff}}} {
		calls := 0
		p := outputPackets{call: func(context.Context, []byte) (uint32, error) { calls++; return 0, nil }}
		if _, err := p.Control(context.Background(), bad); err == nil || calls != 0 {
			t.Fatalf("unsafe request accepted: %+v", bad)
		}
	}
	for _, mode := range []string{"read", "write"} {
		calls := 0
		p := outputPackets{call: func(_ context.Context, b []byte) (uint32, error) {
			calls++
			if b[3] == 10 {
				binary.LittleEndian.PutUint16(b[20:], 42)
			}
			return uint32(len(b)), nil
		}}
		if mode == "write" {
			p.change = &OutputChange{Output: "sdi", Enabled: true}
		}
		for i := 0; i < 6; i++ {
			req, err := p.expected()
			if err != nil {
				t.Fatal(err)
			}
			if _, err = p.Control(context.Background(), req); err != nil {
				t.Fatal(err)
			}
		}
		if mode == "read" {
			if _, err := p.expected(); err == nil {
				t.Fatal("read allowed more requests")
			}
			continue
		}
		for i := 0; i < 2; i++ {
			req, _ := p.expected()
			if _, err := p.Control(context.Background(), req); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := p.expected(); err == nil {
			t.Fatal("unapproved value write allowed")
		}
		p.authorized = true
		req, err := p.expected()
		if err != nil || string(req.Payload) != "\x01" {
			t.Fatal("wrong write", req, err)
		}
		bad := req
		bad.Payload = []byte{0xff}
		before := calls
		if _, err = p.Control(context.Background(), bad); err == nil || calls != before {
			t.Fatal("invalid value reached driver")
		}
	}
}

func TestOutputPacketsStopAfterDriverFailure(t *testing.T) {
	calls := 0
	p := outputPackets{call: func(context.Context, []byte) (uint32, error) { calls++; return 0, errors.New("removed") }}
	r, _ := p.expected()
	_, _ = p.Control(context.Background(), r)
	if _, err := p.Control(context.Background(), r); err == nil || calls != 1 {
		t.Fatal("retried failed transfer")
	}
}
