package ipc

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestProtocolRejectsUnknownWritesAndOversizedFrames(t *testing.T) {
	for _, cmd := range []string{"apply", "upload", "reset", "execute", ""} {
		if (Request{Version: 1, Command: cmd}).Validate() == nil {
			t.Fatal(cmd)
		}
	}
	for _, n := range []uint32{0, 4097, ^uint32(0)} {
		var b bytes.Buffer
		binary.Write(&b, binary.LittleEndian, n)
		if readFrame(&b, &Request{}, 4096) == nil {
			t.Fatal(n)
		}
	}
	var b bytes.Buffer
	want := Request{Version: 1, Command: "read", Name: "Monitor"}
	if err := writeFrame(&b, want, 4096); err != nil {
		t.Fatal(err)
	}
	var got Request
	if err := readFrame(&b, &got, 4096); err != nil || got != want {
		t.Fatalf("%+v %v", got, err)
	}
}
