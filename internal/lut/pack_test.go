package lut

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"strings"
	"testing"

	"lutmanager/internal/testfixture"
)

func TestPackGoldenBytes(t *testing.T) {
	cube := &Cube{Size: 33, Points: make([]RGB, PointCount)}
	copy(cube.Points, []RGB{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}, {0, 0, 1}, {1, 1, 1}, {0.5, 0.5, 0.5}})
	data, err := PackCandidate33(context.Background(), cube)
	if err != nil {
		t.Fatal(err)
	}
	// Hand-calculated channel basis vectors, full white, and floor(0.5*1023)=511.
	want := []byte{0, 0, 0, 0, 0xff, 3, 0, 0, 0, 0xfc, 0x0f, 0, 0, 0, 0xf0, 0x3f, 0xff, 0xff, 0xff, 0x3f, 0xff, 0xfd, 0xf7, 0x1f}
	if len(data) != 143748 || !bytes.Equal(data[:len(want)], want) {
		t.Fatalf("size=%d golden=%x", len(data), data[:len(want)])
	}
	for _, b := range data[len(want):] {
		if b != 0 {
			t.Fatal("unexpected bytes after basis fixture")
		}
	}
}

func TestPackIdentityRoundTripQuantization(t *testing.T) {
	cube, err := Parse(context.Background(), strings.NewReader(testfixture.Identity33()))
	if err != nil {
		t.Fatal(err)
	}
	data, err := PackCandidate33(context.Background(), cube)
	if err != nil {
		t.Fatal(err)
	}
	for index := 0; index < PointCount; index++ {
		word := binary.LittleEndian.Uint32(data[index*4:])
		if word>>30 != 0 {
			t.Fatal("reserved bits set")
		}
		// Independent expected integer coordinates; no floating-point conversion.
		want := [3]uint32{uint32(index % 33 * 1023 / 32), uint32(index / 33 % 33 * 1023 / 32), uint32(index / (33 * 33) * 1023 / 32)}
		got := [3]uint32{word & 1023, (word >> 10) & 1023, (word >> 20) & 1023}
		if got != want {
			t.Fatalf("point %d: got %v want %v", index, got, want)
		}
	}
	second, err := PackCandidate33(context.Background(), cube)
	if err != nil || !bytes.Equal(data, second) {
		t.Fatal("nondeterministic output")
	}
}

func TestPackRejectsInvalidProgrammaticCube(t *testing.T) {
	for _, cube := range []*Cube{nil, {Size: 17, Points: make([]RGB, PointCount)}, {Size: 33, Points: make([]RGB, PointCount-1)}} {
		if data, err := PackCandidate33(context.Background(), cube); err == nil || data != nil {
			t.Fatal("accepted invalid dimensions")
		}
	}
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -0.0001, 1.0001} {
		cube := &Cube{Size: 33, Points: make([]RGB, PointCount)}
		cube.Points[100][1] = value
		if data, err := PackCandidate33(context.Background(), cube); err == nil || data != nil {
			t.Fatal("accepted invalid channel")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := PackCandidate33(ctx, &Cube{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
