package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Preferences are separate from hardware identities. Reading never migrates or writes.
type Preferences struct {
	SchemaVersion int  `json:"schema_version"`
	AutoRefresh   bool `json:"auto_refresh"`
	CloseToTray   bool `json:"close_to_tray"`
}

func (s *Store) Preferences(ctx context.Context) (Preferences, error) {
	p := Preferences{SchemaVersion: 1, AutoRefresh: true}
	if err := ctx.Err(); err != nil {
		return p, err
	}
	f, err := openConfig(filepath.Join(s.root, "preferences.json"))
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil {
		return p, err
	}
	if len(data) > 4096 {
		return p, errors.New("preferences size limit exceeded")
	}
	if err = rejectDuplicateKeys(data); err != nil {
		return p, err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err = d.Decode(&p); err != nil {
		return p, err
	}
	if p.SchemaVersion != 1 {
		return p, errors.New("unsupported preferences schema")
	}
	return p, ctx.Err()
}
func (s *Store) SetPreferences(ctx context.Context, auto, tray bool) (result error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := os.MkdirAll(s.root, 0700); err != nil {
		return err
	}
	unlock, err := lock(ctx, filepath.Join(s.root, "preferences.lock"))
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, unlock()) }()
	if _, err = s.Preferences(ctx); err != nil {
		return err
	}
	data, err := json.MarshalIndent(Preferences{1, auto, tray}, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(ctx, filepath.Join(s.root, "preferences.json"), append(data, '\n'))
}

func (s *Store) Language() (string, error) {
	f, err := openConfig(filepath.Join(s.root, "language"))
	if errors.Is(err, os.ErrNotExist) {
		return "en", nil
	}
	if err != nil {
		return "en", err
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, 3))
	if err != nil {
		return "en", err
	}
	switch language := string(data); language {
	case "en", "pl":
		return language, nil
	default:
		return "en", errors.New("invalid display language")
	}
}

// SetLanguage keeps the display language separate from preferences.json so
// versions without language selection can still read the existing preferences.
func (s *Store) SetLanguage(ctx context.Context, language string) (result error) {
	if language != "en" && language != "pl" {
		return errors.New("unsupported display language")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if err := os.MkdirAll(s.root, 0700); err != nil {
		return err
	}
	unlock, err := lock(ctx, filepath.Join(s.root, "preferences.lock"))
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, unlock()) }()
	return atomicWrite(ctx, filepath.Join(s.root, "language"), []byte(language))
}
