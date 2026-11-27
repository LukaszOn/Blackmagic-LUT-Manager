package registry

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// RememberDiscovered preserves existing aliases and atomically disambiguates
// names. Call only after the serial and original name were verified by USB.
func (s *Store) RememberDiscovered(ctx context.Context, serial, name string) (Device, error) {
	if err := ValidateAlias(name); err != nil {
		return Device{}, err
	}
	return s.update(ctx, func(c *Config) (Device, bool, error) {
		used := map[string]bool{}
		for _, d := range c.Devices {
			if d.Serial == serial {
				return d, false, nil
			}
			used[strings.ToLower(d.Alias)] = true
		}
		alias := name
		for n := 2; used[strings.ToLower(alias)]; n++ {
			base := []rune(name)
			if len(base) > 80 {
				base = base[:80]
			}
			alias = fmt.Sprintf("%s (%d)", string(base), n)
		}
		now := time.Now().UTC()
		d := Device{Alias: alias, Serial: serial, Model: Model, DeviceName: name, CreatedAt: now, UpdatedAt: now}
		if err := validateDevice(d); err != nil {
			return Device{}, false, err
		}
		c.Devices = append(c.Devices, d)
		return d, true, nil
	})
}
