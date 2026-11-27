// Package library stores validated CUBE bytes and separate immutable metadata.
package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"lutmanager/internal/lut"
)

type Entry struct {
	SchemaVersion int       `json:"schema_version"`
	SHA256        string    `json:"sha256"`
	Alias         string    `json:"alias"`
	Title         string    `json:"title"`
	Size          int       `json:"size"`
	PointCount    int       `json:"point_count"`
	ByteCount     int       `json:"byte_count"`
	SourceName    string    `json:"source_name"`
	ImportedAt    time.Time `json:"imported_at"`
}

type ImportResult struct {
	Entry            Entry  `json:"entry"`
	AlreadyPresent   bool   `json:"already_present"`
	CubePath         string `json:"cube_path"`
	HardwareVerified bool   `json:"hardware_verified"`
}

type Library struct{ root string }

func DefaultRoot() (string, error) {
	dir, err := os.UserCacheDir() // %LOCALAPPDATA% on Windows
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(dir) {
		return "", errors.New("local application data directory must be absolute")
	}
	return filepath.Join(dir, "LUTManager"), nil
}

// New performs no disk writes. Invalid imports must not create a library.
func New(root string) (*Library, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("library directory is empty")
	}
	path, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	return &Library{root: path}, nil
}

func (l *Library) Import(ctx context.Context, source, alias string) (ImportResult, error) {
	var result ImportResult
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if !strings.EqualFold(filepath.Ext(source), ".cube") {
		return result, errors.New("import requires a .cube file")
	}
	data, err := readFile(ctx, source, lut.MaxFileBytes)
	if err != nil {
		return result, fmt.Errorf("read source: %w", err)
	}
	cube, err := lut.Parse(ctx, bytes.NewReader(data))
	if err != nil {
		return result, err
	}
	alias = strings.TrimSpace(alias)
	if alias == "" {
		alias = strings.TrimSpace(cube.Title)
	}
	if alias == "" {
		alias = strings.TrimSuffix(filepath.Base(source), filepath.Ext(source))
	}
	if err := validAlias(alias); err != nil {
		return result, err
	}
	id := hash(data)
	entry := Entry{SchemaVersion: 1, SHA256: id, Alias: alias, Title: cube.Title, Size: cube.Size, PointCount: len(cube.Points), ByteCount: len(data), SourceName: filepath.Base(source), ImportedAt: time.Now().UTC()}
	unlock, err := l.begin(ctx, true)
	if err != nil {
		return result, err
	}
	defer unlock()
	if err := ctx.Err(); err != nil {
		return result, err
	}
	// Completed metadata is the commit marker. Existing aliases are not changed.
	if existing, err := l.get(ctx, id); err == nil {
		return ImportResult{Entry: existing, AlreadyPresent: true, CubePath: l.cubePath(id)}, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return result, err
	}
	if err := os.MkdirAll(filepath.Join(l.root, "luts"), 0700); err != nil {
		return result, err
	}
	if err := os.MkdirAll(filepath.Join(l.root, "metadata"), 0700); err != nil {
		return result, err
	}
	if _, err := publish(ctx, l.cubePath(id), data); err != nil {
		return result, fmt.Errorf("store CUBE: %w", err)
	}
	// An orphan CUBE from an interrupted import is reusable only if byte-identical.
	stored, err := readFile(ctx, l.cubePath(id), lut.MaxFileBytes)
	if err != nil {
		return result, err
	}
	if !bytes.Equal(stored, data) {
		return result, fmt.Errorf("library integrity error: existing CUBE %s differs; not overwritten", id)
	}
	metadata, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return result, err
	}
	created, err := publish(ctx, l.metadataPath(id), append(metadata, '\n'))
	if err != nil {
		return result, fmt.Errorf("store metadata: %w", err)
	}
	committed, err := l.get(ctx, id)
	if err != nil {
		return result, err
	}
	return ImportResult{Entry: committed, AlreadyPresent: !created, CubePath: l.cubePath(id)}, nil
}

// Get verifies the source hash and metadata before returning a committed entry.
func (l *Library) Get(ctx context.Context, id string) (Entry, error) {
	unlock, err := l.begin(ctx, false)
	if err != nil {
		return Entry{}, err
	}
	defer unlock()
	return l.get(ctx, id)
}

func (l *Library) get(ctx context.Context, id string) (Entry, error) {
	if !validID.MatchString(id) {
		return Entry{}, errors.New("invalid LUT ID")
	}
	if _, err := l.trashRecord(ctx, id); err == nil {
		return Entry{}, ErrTrashed
	} else if !errors.Is(err, os.ErrNotExist) {
		return Entry{}, err
	}
	return l.getStored(ctx, id)
}

func (l *Library) getStored(ctx context.Context, id string) (Entry, error) {
	var entry Entry
	if !validID.MatchString(id) {
		return entry, errors.New("invalid LUT ID: expected lowercase SHA-256")
	}
	data, err := readFile(ctx, l.metadataPath(id), 128<<10)
	if err != nil {
		return entry, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&entry); err != nil {
		return entry, fmt.Errorf("invalid metadata for %s: %w", id, err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return entry, fmt.Errorf("invalid trailing metadata for %s", id)
	}
	if entry.SchemaVersion != 1 || entry.SHA256 != id || entry.Size != lut.Size || entry.PointCount != lut.PointCount || entry.ImportedAt.IsZero() {
		return entry, fmt.Errorf("inconsistent or unsupported metadata schema for %s", id)
	}
	if err := validAlias(entry.Alias); err != nil {
		return entry, fmt.Errorf("invalid metadata: %w", err)
	}
	cubeData, err := readFile(ctx, l.cubePath(id), lut.MaxFileBytes)
	if err != nil {
		if ctx.Err() != nil {
			return entry, ctx.Err()
		}
		return entry, fmt.Errorf("committed LUT %s has missing or unreadable CUBE: %v", id, err)
	}
	if hash(cubeData) != id || len(cubeData) != entry.ByteCount {
		return entry, fmt.Errorf("library integrity error: CUBE checksum/size mismatch for %s", id)
	}
	return entry, nil
}

// List ignores unpublished .tmp files and orphan CUBEs. Corrupt committed entries
// cause an explicit error, rather than silently disappearing from the catalogue.
func (l *Library) List(ctx context.Context) ([]Entry, error) {
	unlock, err := l.begin(ctx, false)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	entries := []Entry{}
	files, err := os.ReadDir(filepath.Join(l.root, "metadata"))
	if errors.Is(err, os.ErrNotExist) {
		return entries, nil
	}
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if file.IsDir() || filepath.Ext(file.Name()) != ".json" {
			continue
		}
		id := strings.TrimSuffix(file.Name(), ".json")
		entry, err := l.get(ctx, id)
		if errors.Is(err, ErrTrashed) {
			continue
		}
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].SHA256 < entries[j].SHA256 })
	return entries, nil
}

var validID = regexp.MustCompile(`^[0-9a-f]{64}$`)

func validAlias(alias string) error {
	if !utf8.ValidString(alias) || strings.TrimSpace(alias) == "" || utf8.RuneCountInString(alias) > 256 {
		return errors.New("alias must contain 1–256 UTF-8 characters")
	}
	for _, ch := range alias {
		if unicode.IsControl(ch) {
			return errors.New("alias cannot contain control characters")
		}
	}
	return nil
}

func hash(data []byte) string                { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
func (l *Library) cubePath(id string) string { return filepath.Join(l.root, "luts", id+".cube") }
func (l *Library) metadataPath(id string) string {
	return filepath.Join(l.root, "metadata", id+".json")
}

func readFile(ctx context.Context, path string, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("expected a regular file")
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("file exceeds %d bytes", limit)
	}
	data, err := lut.LoadBytes(ctx, io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("file exceeds %d bytes", limit)
	}
	return data, nil
}

// A same-directory temporary file is synced and closed before publication. No
// existing object is replaced. Metadata is published last; a crash can leave an
// orphan .cube, which is not listed and can be recovered by importing again.
func publish(ctx context.Context, path string, data []byte) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".import-*.tmp")
	if err != nil {
		return false, err
	}
	name := f.Name()
	defer os.Remove(name)
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		return false, err
	}
	if err := f.Sync(); err != nil {
		return false, err
	}
	if err := f.Close(); err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := moveNoReplace(name, path); err != nil {
		if errors.Is(err, os.ErrExist) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}
