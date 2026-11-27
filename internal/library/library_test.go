package library

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"lutmanager/internal/testfixture"
)

func setupImport(t *testing.T) (*Library, string, []byte) {
	t.Helper()
	root := t.TempDir()
	data := []byte(testfixture.Identity33())
	source := filepath.Join(root, "źródłowy.CUBE")
	if err := os.WriteFile(source, data, 0600); err != nil {
		t.Fatal(err)
	}
	l, err := New(filepath.Join(root, "library"))
	if err != nil {
		t.Fatal(err)
	}
	return l, source, data
}

func TestImportPreservesExactBytesAndDeduplicates(t *testing.T) {
	l, source, data := setupImport(t)
	ctx := context.Background()
	result, err := l.Import(ctx, source, "LG OLED / SDR")
	if err != nil {
		t.Fatal(err)
	}
	if result.AlreadyPresent || result.HardwareVerified || result.Entry.Alias != "LG OLED / SDR" || result.Entry.SHA256 != hash(data) {
		t.Fatal(result)
	}
	if result.Entry.SourceName != filepath.Base(source) || filepath.Base(result.CubePath) != hash(data)+".cube" {
		t.Fatal(result)
	}
	for _, path := range []string{source, result.CubePath} {
		stored, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(stored, data) {
			t.Fatal("bytes changed", path, err)
		}
	}
	second, err := l.Import(ctx, source, "should not replace alias")
	if err != nil {
		t.Fatal(err)
	}
	if !second.AlreadyPresent || second.Entry != result.Entry {
		t.Fatal("duplicate changed metadata", second)
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	entries, err := l.List(ctx)
	if err != nil || len(entries) != 1 || entries[0] != result.Entry {
		t.Fatalf("%v %v", entries, err)
	}
}

func TestImportDifferentRawBytesHaveDifferentIDs(t *testing.T) {
	l, source, data := setupImport(t)
	first, err := l.Import(context.Background(), source, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, append(data, []byte("# different source bytes\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	second, err := l.Import(context.Background(), source, "")
	if err != nil {
		t.Fatal(err)
	}
	if first.Entry.SHA256 == second.Entry.SHA256 || second.AlreadyPresent {
		t.Fatal("hash used normalized LUT rather than source bytes")
	}
}

func TestInvalidAndCancelledImportsDoNotCreateLibrary(t *testing.T) {
	l, source, _ := setupImport(t)
	if err := os.WriteFile(source, []byte("LUT_3D_SIZE 17\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Import(context.Background(), source, ""); err == nil {
		t.Fatal("accepted invalid source")
	}
	if _, err := os.Stat(l.root); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("invalid import created library", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := l.Import(ctx, source, ""); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(l.root); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("cancelled import created library", err)
	}
	if _, err := l.List(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestImportRecoversOrphanAndIgnoresTemporaryFiles(t *testing.T) {
	l, source, data := setupImport(t)
	if err := os.MkdirAll(filepath.Join(l.root, "luts"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(l.cubePath(hash(data)), data, 0600); err != nil {
		t.Fatal(err)
	}
	if entries, err := l.List(context.Background()); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	result, err := l.Import(context.Background(), source, "")
	if err != nil {
		t.Fatal(err)
	}
	if result.AlreadyPresent {
		t.Fatal("orphan was not a committed entry")
	}
	if err := os.WriteFile(filepath.Join(l.root, "metadata", ".import-leftover.tmp"), []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	if entries, err := l.List(context.Background()); err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
}

func TestImportNeverOverwritesCorruptExistingContent(t *testing.T) {
	l, source, _ := setupImport(t)
	result, err := l.Import(context.Background(), source, "")
	if err != nil {
		t.Fatal(err)
	}
	corrupt := []byte("corrupted by external editor")
	if err := os.WriteFile(result.CubePath, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Get(context.Background(), result.Entry.SHA256); err == nil {
		t.Fatal("accepted corrupted CUBE")
	}
	if _, err := l.Import(context.Background(), source, ""); err == nil {
		t.Fatal("silently repaired/overwrote corrupted CUBE")
	}
	if stored, err := os.ReadFile(result.CubePath); err != nil || !bytes.Equal(stored, corrupt) {
		t.Fatal("overwrote existing bytes", err)
	}
	if _, err := l.List(context.Background()); err == nil {
		t.Fatal("silently hid corruption")
	}
}

func TestMetadataFailureLeavesRecoverableCube(t *testing.T) {
	l, source, data := setupImport(t)
	path := l.metadataPath(hash(data))
	// A target directory forces publication/read failure; no global filesystem changes.
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Import(context.Background(), source, ""); err == nil {
		t.Fatal("metadata directory accepted")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Import(context.Background(), source, ""); err != nil {
		t.Fatal(err)
	}
}

func TestMetadataCorruptionAndMissingCubeAreExplicit(t *testing.T) {
	for _, variant := range []string{"invalid_json", "future_schema", "trailing_json", "missing_cube"} {
		t.Run(variant, func(t *testing.T) {
			l, source, _ := setupImport(t)
			r, err := l.Import(context.Background(), source, "")
			if err != nil {
				t.Fatal(err)
			}
			path := l.metadataPath(r.Entry.SHA256)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			switch variant {
			case "invalid_json":
				data = []byte("{")
			case "future_schema":
				data = bytes.Replace(data, []byte(`"schema_version": 1`), []byte(`"schema_version": 99`), 1)
			case "trailing_json":
				data = append(data, []byte("{}")...)
			case "missing_cube":
				if err := os.Remove(r.CubePath); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := l.Import(context.Background(), source, ""); err == nil {
				t.Fatal("accepted inconsistent committed metadata")
			}
			if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, data) {
				t.Fatal("changed existing metadata", err)
			}
		})
	}
}

func TestConcurrentImportsPublishOneCompleteEntry(t *testing.T) {
	l, source, _ := setupImport(t)
	const count = 8
	var wg sync.WaitGroup
	results := make(chan ImportResult, count)
	failures := make(chan error, count)
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := l.Import(context.Background(), source, "Concurrent")
			if err != nil {
				failures <- err
			} else {
				results <- r
			}
		}()
	}
	wg.Wait()
	close(failures)
	close(results)
	for err := range failures {
		t.Error(err)
	}
	created, total := 0, 0
	for r := range results {
		total++
		if !r.AlreadyPresent {
			created++
		}
	}
	if total != count || created != 1 {
		t.Fatalf("successful=%d published=%d", total, created)
	}
	entries, err := l.List(context.Background())
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	for _, dir := range []string{"luts", "metadata"} {
		files, err := os.ReadDir(filepath.Join(l.root, dir))
		if err != nil || len(files) != 1 {
			t.Fatal("incomplete files remain", dir, files, err)
		}
	}
}

func TestPublishDoesNotReplaceAndCleansTemporaryFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "entry")
	if created, err := publish(context.Background(), path, []byte("first")); err != nil || !created {
		t.Fatal(created, err)
	}
	if created, err := publish(context.Background(), path, []byte("second")); err != nil || created {
		t.Fatal(created, err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "first" {
		t.Fatal(string(data), err)
	}
	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
}

func TestAliasesAndIDsCannotSelectStoragePaths(t *testing.T) {
	l, source, _ := setupImport(t)
	for _, alias := range []string{"line\nbreak", strings.Repeat("x", 257), "\xff"} {
		if _, err := l.Import(context.Background(), source, alias); err == nil {
			t.Fatal("accepted invalid alias")
		}
	}
	r, err := l.Import(context.Background(), source, "../../outside")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(r.CubePath) != filepath.Join(l.root, "luts") {
		t.Fatal("alias changed output path")
	}
	if _, err := l.Get(context.Background(), "../../outside"); err == nil {
		t.Fatal("accepted path as ID")
	}
}
