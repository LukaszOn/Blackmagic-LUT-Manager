package upload

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"lutmanager/internal/lut"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Snapshot is bounded to one 33³ payload when decoded by the isolated worker.
// The hash protects the exact prepared bytes; it is not image verification.
type Snapshot struct {
	Name   string `json:"name"`
	SHA256 string `json:"packed_sha256"`
	Data   []byte `json:"data"`
}

func (p Plan) Snapshot() Snapshot {
	sum := sha256.Sum256(p.data)
	return Snapshot{p.name, hex.EncodeToString(sum[:]), append([]byte(nil), p.data...)}
}
func FromSnapshot(ctx context.Context, s Snapshot) (Plan, error) {
	if err := ctx.Err(); err != nil {
		return Plan{}, err
	}
	if len(s.Data) != lut.PackedBytes {
		return Plan{}, errors.New("Invalid size for a 33³ LUT payload")
	}
	if !utf8.ValidString(s.Name) || s.Name == "" || len(s.Name) > 63 || strings.TrimSpace(s.Name) != s.Name || strings.ContainsAny(s.Name, `/\:`) {
		return Plan{}, errors.New("Invalid LUT filename")
	}
	for _, c := range s.Name {
		if unicode.IsControl(c) {
			return Plan{}, errors.New("Invalid LUT filename")
		}
	}
	sum := sha256.Sum256(s.Data)
	if hex.EncodeToString(sum[:]) != s.SHA256 {
		return Plan{}, errors.New("The LUT payload does not match its checksum")
	}
	for i := 0; i < len(s.Data); i += 4 {
		if binary.LittleEndian.Uint32(s.Data[i:])>>30 != 0 {
			return Plan{}, errors.New("Data is outside the 10-bit RGB range")
		}
	}
	return Plan{name: s.Name, data: append([]byte(nil), s.Data...)}, nil
}
