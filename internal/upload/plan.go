// Package upload implements a candidate 12G LUT transaction, independently of
// USB. Native writes remain locked in this build. Protocol reference: Martijn Braam and
// OpenAtem contributors, PyATEM LabelProtoConverter (LGPL-3.0-only), described
// in docs/protocol-notes.md. This is an independent implementation.
package upload

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"lutmanager/internal/lut"
)

const ChunkBytes = 4096

// Private bytes cannot be changed by a caller after validation/packing.
type Plan struct {
	name string
	data []byte
}
type PlanInfo struct {
	Name             string `json:"name"`
	Size             int    `json:"size"`
	Points           int    `json:"points"`
	Bytes            int    `json:"bytes"`
	Chunks           int    `json:"chunks"`
	HardwareVerified bool   `json:"hardware_verified"`
}

func Prepare(ctx context.Context, cube *lut.Cube, name string) (Plan, error) {
	// 63 bytes is a conservative application policy for the candidate writer,
	// not a measured firmware limit. Never silently truncate or encode a path.
	if !utf8.ValidString(name) || strings.TrimSpace(name) != name || name == "" || len(name) > 63 || strings.ContainsAny(name, `/\:`) {
		return Plan{}, errors.New("Nazwa LUT-a musi być nazwą pliku UTF-8 o długości 1–63 bajtów, bez ścieżki")
	}
	for _, c := range name {
		if unicode.IsControl(c) {
			return Plan{}, errors.New("Nazwa LUT-a zawiera niedozwolony znak")
		}
	}
	data, err := lut.PackCandidate33(ctx, cube)
	if err != nil {
		return Plan{}, err
	}
	return Plan{name, data}, nil
}

func (p Plan) Info() PlanInfo {
	return PlanInfo{Name: p.name, Size: lut.Size, Points: lut.PointCount, Bytes: len(p.data), Chunks: (len(p.data) + ChunkBytes - 1) / ChunkBytes}
}
