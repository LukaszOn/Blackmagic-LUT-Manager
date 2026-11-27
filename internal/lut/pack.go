package lut

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
)

const PackedBytes = PointCount * 4

// PackCandidate33 produces the candidate label-protocol payload documented in
// docs/protocol-notes.md, not a hardware-verified LUT. No title prefix is added.
// Protocol reference: https://gitlab.com/MartijnBraam/pyatem/-/raw/master/pyatem/converters/lut.py
// Own implementation of the documented layout; not a port of the Python loop.
func PackCandidate33(ctx context.Context, cube *Cube) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cube == nil || cube.Size != Size || len(cube.Points) != PointCount {
		return nil, fmt.Errorf("packing requires a complete 33x33x33 LUT (%d RGB rows)", PointCount)
	}
	data := make([]byte, PackedBytes)
	for index, point := range cube.Points {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for channel, value := range point {
			if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 1 {
				return nil, fmt.Errorf("point %d, channel %d: finite [0,1] value required", index+1, channel+1)
			}
		}
		r := uint32(math.Floor(point[0] * 1023))
		g := uint32(math.Floor(point[1] * 1023))
		b := uint32(math.Floor(point[2] * 1023))
		binary.LittleEndian.PutUint32(data[index*4:], r|g<<10|b<<20)
	}
	return data, nil
}
