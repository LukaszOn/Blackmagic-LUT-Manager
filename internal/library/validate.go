package library

import (
	"bytes"
	"context"
	"fmt"

	"lutmanager/internal/lut"
)

// Validate rechecks both identity and CUBE syntax at point of use. Get alone
// checks the hash/metadata, not the current parser's acceptance of the contents.
func (l *Library) Validate(ctx context.Context, id string) (Entry, error) {
	entry, _, err := l.LoadCube(ctx, id)
	return entry, err
}

// LoadCube snapshots verified bytes and parses them while holding the library
// lock. An upload keeps this in-memory snapshot, never reopens a mutable path.
func (l *Library) LoadCube(ctx context.Context, id string) (Entry, *lut.Cube, error) {
	unlock, err := l.begin(ctx, false)
	if err != nil {
		return Entry{}, nil, err
	}
	defer unlock()
	entry, err := l.get(ctx, id)
	if err != nil {
		return Entry{}, nil, err
	}
	data, err := readFile(ctx, l.cubePath(id), lut.MaxFileBytes)
	if err != nil {
		return Entry{}, nil, err
	}
	if hash(data) != id {
		return Entry{}, nil, fmt.Errorf("LUT changed during validation")
	}
	cube, err := lut.Parse(ctx, bytes.NewReader(data))
	if err != nil {
		return Entry{}, nil, err
	}
	if cube.Title != entry.Title {
		return Entry{}, nil, fmt.Errorf("LUT title differs from library metadata")
	}
	return entry, cube, nil
}
