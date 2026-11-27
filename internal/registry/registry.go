// Package registry stores local aliases. It never opens USB or caches PnP paths.
package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

const maxBytes = 1 << 20
const Model = "Micro Converter BiDirectional SDI/HDMI 12G"

type Device struct {
	Alias      string    `json:"alias"`
	Serial     string    `json:"serial"`
	Model      string    `json:"model"`
	DeviceName string    `json:"device_name"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}
type Config struct {
	SchemaVersion int       `json:"schema_version"`
	Devices       []Device  `json:"devices"`
	Profiles      []Profile `json:"profiles"`
}
type Store struct{ root string }

func New(root string) (*Store, error) {
	if root == "" {
		dir, err := os.UserCacheDir() // LOCALAPPDATA on Windows, matching the LUT library.
		if err != nil {
			return nil, err
		}
		if !filepath.IsAbs(dir) {
			return nil, errors.New("local application data directory must be absolute")
		}
		root = filepath.Join(dir, "LUTManager")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	return &Store{root: abs}, nil
}
func (s *Store) Path() string { return filepath.Join(s.root, "config.json") }

func ValidateAlias(alias string) error {
	if !utf8.ValidString(alias) || strings.TrimSpace(alias) != alias || alias == "" || utf8.RuneCountInString(alias) > 96 {
		return errors.New("alias must contain 1–96 characters with no surrounding whitespace")
	}
	for _, r := range alias {
		if unicode.IsControl(r) {
			return errors.New("alias must not contain control characters")
		}
	}
	return nil
}
func validateDevice(d Device) error {
	if err := ValidateAlias(d.Alias); err != nil {
		return err
	}
	if d.Serial == "" || !utf8.ValidString(d.Serial) || len(utf16.Encode([]rune(d.Serial))) > 126 {
		return errors.New("invalid USB serial")
	}
	for _, r := range d.Serial {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return errors.New("invalid USB serial character")
		}
	}
	if d.Model != Model || d.DeviceName == "" || !utf8.ValidString(d.DeviceName) || len(d.DeviceName) > 255 || d.CreatedAt.IsZero() || d.UpdatedAt.Before(d.CreatedAt) {
		return errors.New("invalid saved device metadata")
	}
	return nil
}
func validateConfig(c Config) error {
	if c.SchemaVersion != 2 || c.Devices == nil || len(c.Devices) > 1024 || c.Profiles == nil || len(c.Profiles) > 4096 {
		return errors.New("unsupported or invalid registry schema; config was not changed")
	}
	for i, d := range c.Devices {
		if err := validateDevice(d); err != nil {
			return err
		}
		for _, previous := range c.Devices[:i] {
			if strings.EqualFold(d.Alias, previous.Alias) || d.Serial == previous.Serial {
				return errors.New("duplicate alias or serial in registry")
			}
		}
	}
	for i, p := range c.Profiles {
		if err := validateProfile(p); err != nil {
			return err
		}
		found := false
		for _, d := range c.Devices {
			if d.Serial == p.DeviceSerial {
				found = true
				break
			}
		}
		if !found {
			return errors.New("profile refers to an unknown device serial")
		}
		for _, previous := range c.Profiles[:i] {
			if strings.EqualFold(p.Name, previous.Name) {
				return errors.New("duplicate profile name")
			}
		}
	}
	return nil
}

func (s *Store) load(ctx context.Context) (Config, []byte, error) {
	empty := Config{SchemaVersion: 2, Devices: []Device{}, Profiles: []Profile{}}
	if err := ctx.Err(); err != nil {
		return empty, nil, err
	}
	f, err := openConfig(s.Path())
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil, nil
	}
	if err != nil {
		return empty, nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return empty, nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxBytes {
		return empty, nil, errors.New("config is not a bounded regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return empty, nil, err
	}
	if len(data) > maxBytes || !utf8.Valid(data) {
		return empty, nil, errors.New("invalid config size or UTF-8")
	}
	if err := rejectDuplicateKeys(data); err != nil {
		return empty, nil, err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	var c Config
	if err := d.Decode(&c); err != nil {
		return empty, nil, err
	}
	// Read v1 without writing. The first successful mutation publishes v2 and
	// saves the original v1 bytes in config.json.bak under the same lock.
	if c.SchemaVersion == 1 {
		if c.Profiles != nil {
			return empty, nil, errors.New("schema 1 must not contain profiles")
		}
		c.SchemaVersion, c.Profiles = 2, []Profile{}
	}
	if err := validateConfig(c); err != nil {
		return empty, nil, err
	}
	return c, data, ctx.Err()
}

// Ambiguous hand-edited JSON must never silently change an alias binding.
func rejectDuplicateKeys(data []byte) error {
	d := json.NewDecoder(bytes.NewReader(data))
	var value func(int) error
	value = func(depth int) error {
		if depth > 16 {
			return errors.New("config nesting too deep")
		}
		t, err := d.Token()
		if err != nil {
			return err
		}
		delim, ok := t.(json.Delim)
		if !ok {
			return nil
		}
		if delim != '{' && delim != '[' {
			return errors.New("invalid JSON delimiter")
		}
		seen := map[string]bool{}
		for d.More() {
			if delim == '{' {
				k, err := d.Token()
				if err != nil {
					return err
				}
				key, ok := k.(string)
				key = strings.ToLower(key) // encoding/json matches struct fields case-insensitively.
				if !ok || seen[key] {
					return errors.New("duplicate JSON key")
				}
				seen[key] = true
			}
			if err := value(depth + 1); err != nil {
				return err
			}
		}
		_, err = d.Token()
		return err
	}
	if err := value(0); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("trailing config JSON")
	}
	return nil
}

func (s *Store) List(ctx context.Context) ([]Device, error) {
	c, _, err := s.load(ctx)
	return c.Devices, err
}
func (s *Store) Resolve(ctx context.Context, alias string) (Device, error) {
	if err := ValidateAlias(alias); err != nil {
		return Device{}, err
	}
	c, _, err := s.load(ctx)
	if err != nil {
		return Device{}, err
	}
	for _, d := range c.Devices {
		if strings.EqualFold(d.Alias, alias) {
			return d, nil
		}
	}
	return Device{}, fmt.Errorf("unknown device alias %q", alias)
}

// Remember is called only after the CLI has verified this serial on hardware.
// Existing aliases cannot be repointed. Rename changes a name, never a serial.
func (s *Store) Remember(ctx context.Context, alias, serial, deviceName string) (Device, error) {
	now := time.Now().UTC()
	entry := Device{Alias: alias, Serial: serial, Model: Model, DeviceName: deviceName, CreatedAt: now, UpdatedAt: now}
	if err := validateDevice(entry); err != nil {
		return Device{}, err
	}
	return s.update(ctx, func(c *Config) (Device, bool, error) {
		for _, d := range c.Devices {
			if strings.EqualFold(d.Alias, alias) && d.Serial == serial {
				return d, false, nil
			}
			if strings.EqualFold(d.Alias, alias) {
				return Device{}, false, errors.New("alias already belongs to another serial; not overwritten")
			}
			if d.Serial == serial {
				return Device{}, false, fmt.Errorf("serial already saved as %q; use devices rename", d.Alias)
			}
		}
		c.Devices = append(c.Devices, entry)
		return entry, true, nil
	})
}
func (s *Store) Rename(ctx context.Context, alias, to string) (Device, error) {
	if err := ValidateAlias(alias); err != nil {
		return Device{}, err
	}
	if err := ValidateAlias(to); err != nil {
		return Device{}, err
	}
	return s.update(ctx, func(c *Config) (Device, bool, error) {
		index := -1
		for i, d := range c.Devices {
			if strings.EqualFold(d.Alias, alias) {
				index = i
			} else if strings.EqualFold(d.Alias, to) {
				return Device{}, false, errors.New("new alias already exists")
			}
		}
		if index < 0 {
			return Device{}, false, fmt.Errorf("unknown device alias %q", alias)
		}
		if c.Devices[index].Alias == to {
			return c.Devices[index], false, nil
		}
		c.Devices[index].Alias, c.Devices[index].UpdatedAt = to, time.Now().UTC()
		return c.Devices[index], true, nil
	})
}
func (s *Store) update(ctx context.Context, change func(*Config) (Device, bool, error)) (entry Device, result error) {
	result = s.updateConfig(ctx, func(c *Config) (bool, error) {
		var changed bool
		var err error
		entry, changed, err = change(c)
		return changed, err
	})
	return entry, result
}

func (s *Store) updateConfig(ctx context.Context, change func(*Config) (bool, error)) (result error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(s.root, 0700); err != nil {
		return err
	}
	unlock, err := lock(ctx, filepath.Join(s.root, "config.lock"))
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, unlock()) }()
	c, old, err := s.load(ctx)
	if err != nil {
		return err
	}
	changed, err := change(&c)
	if err != nil || !changed {
		return err
	}
	if err := validateConfig(c); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if len(data) > maxBytes {
		return errors.New("registry size limit exceeded")
	}
	if old != nil {
		if err := atomicWrite(ctx, s.Path()+".bak", old); err != nil {
			return fmt.Errorf("backup failed: %w", err)
		}
	}
	if err := atomicWrite(ctx, s.Path(), data); err != nil {
		return err
	}
	return nil
}
func atomicWrite(ctx context.Context, path string, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".config-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return replace(f.Name(), path)
}
