// Package profiles manages local bindings only. There is no USB transport here.
package profiles

import (
	"context"

	"lutmanager/internal/library"
	"lutmanager/internal/registry"
)

type Service struct {
	Store   *registry.Store
	Library *library.Library
}
type Check struct {
	Status              string                  `json:"status"`
	Binding             registry.ProfileBinding `json:"binding"`
	LUT                 library.Entry           `json:"lut"`
	DeviceStatus        string                  `json:"device_status"`
	HardwareVerified    bool                    `json:"hardware_verified"`
	USBControlTransfers int                     `json:"usb_control_transfers"`
	SettingWrites       int                     `json:"setting_writes"`
}

func (s Service) Create(ctx context.Context, name, label, alias, id string) (registry.Profile, error) {
	if err := registry.ValidateProfileInput(name, label, id); err != nil {
		return registry.Profile{}, err
	}
	if _, err := s.Store.Resolve(ctx, alias); err != nil {
		return registry.Profile{}, err
	}
	if _, err := s.Library.Validate(ctx, id); err != nil {
		return registry.Profile{}, err
	}
	return s.Store.CreateProfile(ctx, name, label, alias, id)
}
func (s Service) Check(ctx context.Context, name string) (Check, error) {
	b, err := s.Store.Profile(ctx, name)
	if err != nil {
		return Check{}, err
	}
	lut, err := s.Library.Validate(ctx, b.Profile.LUTSHA256)
	if err != nil {
		return Check{}, err
	}
	return Check{Status: "local_profile_valid_device_unchecked", Binding: b, LUT: lut, DeviceStatus: "not_checked"}, nil
}

func (s Service) Update(ctx context.Context, oldName, expected, name, label, alias, id string) (registry.Profile, error) {
	if _, err := s.Library.Validate(ctx, id); err != nil {
		return registry.Profile{}, err
	}
	return s.Store.UpdateProfile(ctx, oldName, expected, name, label, alias, id)
}
