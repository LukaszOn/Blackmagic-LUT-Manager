package library

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestTrashRestoreExpiryAndSourcePreserved(t *testing.T) {
	l, source, original := setupImport(t)
	ctx := context.Background()
	r, err := l.Import(ctx, source, "Monitor")
	if err != nil {
		t.Fatal(err)
	}
	id := r.Entry.SHA256
	if err := l.Trash(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Validate(ctx, id); !errors.Is(err, ErrTrashed) {
		t.Fatal(err)
	}
	if _, err := l.Import(ctx, source, ""); !errors.Is(err, ErrTrashed) {
		t.Fatal("import silently restored", err)
	}
	active, err := l.List(ctx)
	if err != nil || len(active) != 0 {
		t.Fatal(active, err)
	}
	trash, err := l.Trashed(ctx)
	if err != nil || len(trash) != 1 || trash[0].Entry != r.Entry {
		t.Fatal(trash, err)
	}
	deadline := trash[0].ExpiresAt
	if n, err := l.purgeAt(ctx, deadline.Add(-time.Nanosecond)); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	// Deadline persists across a new Library instance and doesn't depend on GUI.
	l2, _ := New(l.root)
	if err := l2.restoreAt(ctx, id, deadline.Add(-time.Nanosecond)); err != nil {
		t.Fatal(err)
	}
	if entry, err := l2.Get(ctx, id); err != nil || entry != r.Entry {
		t.Fatal(entry, err)
	}
	if err := l2.Trash(ctx, id); err != nil {
		t.Fatal(err)
	}
	trash, _ = l2.Trashed(ctx)
	deadline = trash[0].ExpiresAt
	if err := l2.restoreAt(ctx, id, deadline); !errors.Is(err, ErrExpired) {
		t.Fatal("restored at expiry", err)
	}
	if entries, err := l2.trashed(ctx, deadline, false); err != nil || len(entries) != 0 {
		t.Fatal("expired item is still offered", entries, err)
	}
	if n, err := l2.purgeAt(ctx, deadline); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	for _, path := range []string{l.cubePath(id), l.metadataPath(id), l.trashPath(id)} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(path, err)
		}
	}
	got, err := os.ReadFile(source)
	if err != nil || !bytes.Equal(got, original) {
		t.Fatal("source deleted/changed", err)
	}
	if n, err := l2.purgeAt(ctx, deadline); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestPurgeResumesAfterInterruptedDeletionAndLeavesActiveFiles(t *testing.T) {
	l, source, _ := setupImport(t)
	ctx := context.Background()
	first, err := l.Import(ctx, source, "")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	secondSource := filepath.Join(t.TempDir(), "other.cube")
	if err := os.WriteFile(secondSource, append(data, []byte("\n# other\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	second, err := l.Import(ctx, secondSource, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Trash(ctx, first.Entry.SHA256); err != nil {
		t.Fatal(err)
	}
	trash, err := l.Trashed(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a crash after CUBE deletion but before metadata/tombstone deletion.
	if err := os.Remove(first.CubePath); err != nil {
		t.Fatal(err)
	}
	if count, err := l.purgeAt(ctx, trash[0].ExpiresAt); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	if _, err := l.Validate(ctx, second.Entry.SHA256); err != nil {
		t.Fatal("active file removed", err)
	}
}

func TestTrashCorruptFileRestoreAndUnsafeIDs(t *testing.T) {
	l, source, _ := setupImport(t)
	ctx := context.Background()
	r, err := l.Import(ctx, source, "")
	if err != nil {
		t.Fatal(err)
	}
	id := r.Entry.SHA256
	if err := l.Trash(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(l.cubePath(id), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := l.Restore(ctx, id); err == nil {
		t.Fatal("corrupt file restored")
	}
	for _, id := range []string{"../config", "", filepath.Join(l.root, "config.json")} {
		if err := l.Trash(ctx, id); err == nil {
			t.Fatal("unsafe trash ID")
		}
		if err := l.Restore(ctx, id); err == nil {
			t.Fatal("unsafe restore ID")
		}
	}
	if lenMust(t, l, ctx) != 1 {
		t.Fatal("failed restore removed tombstone")
	}
}
func lenMust(t *testing.T, l *Library, ctx context.Context) int {
	t.Helper()
	v, e := l.Trashed(ctx)
	if e != nil {
		t.Fatal(e)
	}
	return len(v)
}

func TestTrashConcurrentReadersNeverSeeActiveTrashedEntry(t *testing.T) {
	l, source, _ := setupImport(t)
	ctx := context.Background()
	r, e := l.Import(ctx, source, "")
	if e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			other, _ := New(l.root)
			for j := 0; j < 5; j++ {
				if _, e := other.List(ctx); e != nil {
					t.Error(e)
				}
			}
		}()
	}
	if e := l.Trash(ctx, r.Entry.SHA256); e != nil {
		t.Fatal(e)
	}
	wg.Wait()
	if v, e := l.List(ctx); e != nil || len(v) != 0 {
		t.Fatal(v, e)
	}
}
