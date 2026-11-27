package profiles

import (
	"context"

	"lutmanager/internal/availability"
	"lutmanager/internal/library"
	"lutmanager/internal/registry"
)

type Status struct {
	Binding     registry.ProfileBinding `json:"binding"`
	LUT         library.Entry           `json:"lut"`
	LocalStatus string                  `json:"local_status"`
	Connection  availability.Status     `json:"connection"`
	LUTOnDevice string                  `json:"lut_on_device"`
}

// Status validates local data first, then observes the bound serial. It never
// modifies a profile or assumes that a connected converter contains its LUT.
func (s Service) Status(ctx context.Context, name string, read availability.Reader) (Status, error) {
	c, err := s.Check(ctx, name)
	if err != nil {
		return Status{}, err
	}
	return Status{Binding: c.Binding, LUT: c.LUT, LocalStatus: "valid", Connection: availability.Check(ctx, c.Binding.Device, read), LUTOnDevice: "not_verified"}, nil
}
