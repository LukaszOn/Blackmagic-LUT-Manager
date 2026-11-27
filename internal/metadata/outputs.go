package metadata

import (
	"context"
	"errors"
	"time"
)

type OutputState struct {
	HDMI bool `json:"hdmi"`
	SDI  bool `json:"sdi"`
}

type OutputChange struct {
	Output    string      `json:"output"`
	Enabled   bool        `json:"enabled"`
	Expected  OutputState `json:"expected"`
	Firmware  string      `json:"firmware"`
	ExpiresAt time.Time   `json:"expires_at"`
}

func (c OutputChange) Validate(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := outputField(c.Output); err != nil {
		return err
	}
	if c.Firmware != "9.0.1" || !time.Now().Before(c.ExpiresAt) || c.ExpiresAt.After(time.Now().Add(2*time.Minute)) {
		return errors.New("Could not confirm the firmware or the LUT output command expired")
	}
	return nil
}
