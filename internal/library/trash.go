package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const TrashRetention = 30 * 24 * time.Hour

var ErrTrashed = errors.New("The LUT is in the trash. Restore it in the Library.")
var ErrExpired = errors.New("The 30-day period has expired. This LUT can no longer be restored.")

// A small atomic tombstone is the commit marker. Bytes stay in place until
// expiry, so interruption cannot lose a restorable file between two moves.
type TrashEntry struct {
	Entry     Entry     `json:"entry"`
	DeletedAt time.Time `json:"deleted_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (l *Library) trashPath(id string) string { return filepath.Join(l.root, "trash", id+".json") }
func (l *Library) trashRecord(ctx context.Context, id string) (TrashEntry, error) {
	var t TrashEntry
	if !validID.MatchString(id) {
		return t, errors.New("invalid LUT ID")
	}
	b, err := readFile(ctx, l.trashPath(id), 128<<10)
	if err != nil {
		return t, err
	}
	if err := json.Unmarshal(b, &t); err != nil {
		return t, err
	}
	if t.Entry.SHA256 != id || t.DeletedAt.IsZero() || !t.ExpiresAt.Equal(t.DeletedAt.Add(TrashRetention)) {
		return t, errors.New("Invalid trash entry")
	}
	return t, nil
}

func (l *Library) Trash(ctx context.Context, id string) error {
	unlock, err := l.begin(ctx, true)
	if err != nil {
		return err
	}
	defer unlock()
	entry, err := l.get(ctx, id)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	t := TrashEntry{entry, now, now.Add(TrashRetention)}
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(l.root, "trash"), 0700); err != nil {
		return err
	}
	_, err = publish(ctx, l.trashPath(id), b)
	return err
}

func (l *Library) Trashed(ctx context.Context) ([]TrashEntry, error) {
	unlock, err := l.begin(ctx, false)
	if err != nil {
		return nil, err
	}
	defer unlock()
	return l.trashed(ctx, time.Now().UTC(), false)
}

func (l *Library) trashed(ctx context.Context, now time.Time, includeExpired bool) ([]TrashEntry, error) {
	result := []TrashEntry{}
	files, err := os.ReadDir(filepath.Join(l.root, "trash"))
	if errors.Is(err, os.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		if file.IsDir() || filepath.Ext(file.Name()) != ".json" {
			continue
		}
		t, err := l.trashRecord(ctx, strings.TrimSuffix(file.Name(), ".json"))
		if err != nil {
			return nil, err
		}
		if includeExpired || now.Before(t.ExpiresAt) {
			result = append(result, t)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].DeletedAt.After(result[j].DeletedAt) })
	return result, nil
}

func (l *Library) Restore(ctx context.Context, id string) error {
	return l.restoreAt(ctx, id, time.Now().UTC())
}
func (l *Library) restoreAt(ctx context.Context, id string, now time.Time) error {
	unlock, err := l.begin(ctx, false)
	if err != nil {
		return err
	}
	defer unlock()
	t, err := l.trashRecord(ctx, id)
	if err != nil {
		return err
	}
	if !now.Before(t.ExpiresAt) {
		return ErrExpired
	}
	if _, err := l.getStored(ctx, id); err != nil {
		return fmt.Errorf("Could not restore the file: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Remove(l.trashPath(id))
}

func (l *Library) PurgeExpired(ctx context.Context) (int, error) {
	return l.purgeAt(ctx, time.Now().UTC())
}
func (l *Library) purgeAt(ctx context.Context, now time.Time) (int, error) {
	unlock, err := l.begin(ctx, false)
	if err != nil {
		return 0, err
	}
	defer unlock()
	entries, err := l.trashed(ctx, now, true)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, t := range entries {
		if now.Before(t.ExpiresAt) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return count, err
		}
		// Exact application-owned paths only. No recursive deletion and no path
		// from metadata. Keep tombstone until both deletes succeed for retry.
		id := t.Entry.SHA256
		for _, path := range []string{l.cubePath(id), l.metadataPath(id), l.trashPath(id)} {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return count, err
			}
		}
		count++
	}
	return count, nil
}

func (l *Library) begin(ctx context.Context, create bool) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if create {
		if err := os.MkdirAll(l.root, 0700); err != nil {
			return nil, err
		}
	} else if _, err := os.Stat(l.root); errors.Is(err, os.ErrNotExist) {
		return func() {}, nil
	} else if err != nil {
		return nil, err
	}
	return lockLibrary(ctx, filepath.Join(l.root, ".library.lock"))
}
