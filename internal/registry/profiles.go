package registry

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

type Profile struct {
	Name         string    `json:"name"`
	Label        string    `json:"label"`
	DeviceSerial string    `json:"device_serial"`
	LUTSHA256    string    `json:"lut_sha256"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}
type ProfileBinding struct {
	Profile Profile `json:"profile"`
	Device  Device  `json:"device"`
}

var lutID = regexp.MustCompile(`^[0-9a-f]{64}$`)

func ValidateProfileInput(name, label, hash string) error {
	if err := ValidateAlias(name); err != nil {
		return fmt.Errorf("profile name: %w", err)
	}
	if label != "SDR" && label != "HDR" {
		return errors.New("profile label must be SDR or HDR (a label, not a signal setting)")
	}
	if !lutID.MatchString(hash) {
		return errors.New("LUT ID must be a lowercase SHA-256 from the library")
	}
	return nil
}
func validateProfile(p Profile) error {
	if err := ValidateProfileInput(p.Name, p.Label, p.LUTSHA256); err != nil {
		return err
	}
	if p.DeviceSerial == "" || p.CreatedAt.IsZero() || p.UpdatedAt.Before(p.CreatedAt) {
		return errors.New("invalid profile metadata")
	}
	return nil
}

func (s *Store) CreateProfile(ctx context.Context, name, label, alias, hash string) (entry Profile, result error) {
	if err := ValidateProfileInput(name, label, hash); err != nil {
		return entry, err
	}
	if err := ValidateAlias(alias); err != nil {
		return entry, err
	}
	result = s.updateConfig(ctx, func(c *Config) (bool, error) {
		serial := ""
		for _, d := range c.Devices {
			if strings.EqualFold(d.Alias, alias) {
				serial = d.Serial
				break
			}
		}
		if serial == "" {
			return false, fmt.Errorf("unknown device alias %q", alias)
		}
		for _, p := range c.Profiles {
			if strings.EqualFold(p.Name, name) {
				if p.Label == label && p.DeviceSerial == serial && p.LUTSHA256 == hash {
					entry = p
					return false, nil
				}
				return false, errors.New("profile name already exists with a different binding; not overwritten")
			}
		}
		now := time.Now().UTC()
		entry = Profile{Name: name, Label: label, DeviceSerial: serial, LUTSHA256: hash, CreatedAt: now, UpdatedAt: now}
		c.Profiles = append(c.Profiles, entry)
		return true, nil
	})
	return entry, result
}
func (s *Store) Profiles(ctx context.Context) ([]ProfileBinding, error) {
	c, _, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	bindings := make([]ProfileBinding, 0, len(c.Profiles))
	for _, p := range c.Profiles {
		for _, d := range c.Devices {
			if d.Serial == p.DeviceSerial {
				bindings = append(bindings, ProfileBinding{p, d})
				break
			}
		}
	}
	return bindings, nil
}

// UpdateProfile atomically changes only the selected binding. The timestamp
// prevents an old editor from overwriting a change made in another window/CLI.
func (s *Store) UpdateProfile(ctx context.Context, oldName, expected, name, label, alias, hash string) (entry Profile, result error) {
	if err := ValidateProfileInput(name, label, hash); err != nil {
		return entry, err
	}
	result = s.updateConfig(ctx, func(c *Config) (bool, error) {
		index, serial := -1, ""
		for i, p := range c.Profiles {
			if strings.EqualFold(p.Name, oldName) {
				index = i
			} else if strings.EqualFold(p.Name, name) {
				return false, errors.New("That profile name is already in use")
			}
		}
		if index < 0 {
			return false, errors.New("The profile no longer exists")
		}
		p := c.Profiles[index]
		if p.UpdatedAt.Format(time.RFC3339Nano) != expected {
			return false, errors.New("The profile changed. Open the editor again.")
		}
		for _, d := range c.Devices {
			if strings.EqualFold(d.Alias, alias) {
				serial = d.Serial
				break
			}
		}
		if serial == "" {
			return false, errors.New("Converter not found")
		}
		if p.Name == name && p.Label == label && p.DeviceSerial == serial && p.LUTSHA256 == hash {
			entry = p
			return false, nil
		}
		p.Name, p.Label, p.DeviceSerial, p.LUTSHA256 = name, label, serial, hash
		p.UpdatedAt = time.Now().UTC()
		c.Profiles[index], entry = p, p
		return true, nil
	})
	return entry, result
}

func (s *Store) DeleteProfile(ctx context.Context, name, expected string) error {
	return s.updateConfig(ctx, func(c *Config) (bool, error) {
		for i, p := range c.Profiles {
			if strings.EqualFold(p.Name, name) {
				if p.UpdatedAt.Format(time.RFC3339Nano) != expected {
					return false, errors.New("The profile changed. Open it again.")
				}
				c.Profiles = append(c.Profiles[:i], c.Profiles[i+1:]...)
				return true, nil
			}
		}
		return false, errors.New("The profile no longer exists")
	})
}
func (s *Store) Profile(ctx context.Context, name string) (ProfileBinding, error) {
	if err := ValidateAlias(name); err != nil {
		return ProfileBinding{}, err
	}
	bindings, err := s.Profiles(ctx)
	if err != nil {
		return ProfileBinding{}, err
	}
	for _, b := range bindings {
		if strings.EqualFold(b.Profile.Name, name) {
			return b, nil
		}
	}
	return ProfileBinding{}, fmt.Errorf("unknown profile %q", name)
}
