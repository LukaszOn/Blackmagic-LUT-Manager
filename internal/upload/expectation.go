package upload

import (
	"context"
	"errors"
	"time"
)

// Expectation binds an explicitly confirmed manual operation. It is not
// itself user authorization and cannot arm the native driver's build gate.
type Expectation struct {
	Serial       string    `json:"serial"`
	PackedSHA256 string    `json:"packed_sha256"`
	Firmware     string    `json:"firmware"`
	PreviousLUT  string    `json:"previous_lut"`
	ExpiresAt    time.Time `json:"expires_at"`
}

func (e Expectation) Validate(ctx context.Context, serial string, p Plan) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	now := time.Now().UTC()
	if e.Serial == "" || e.Serial != serial || e.PackedSHA256 != p.Snapshot().SHA256 || e.Firmware == "" || !now.Before(e.ExpiresAt) || e.ExpiresAt.After(now.Add(3*time.Minute)) {
		return errors.New("The test confirmation expired or does not match the file or device serial number")
	}
	return nil
}
