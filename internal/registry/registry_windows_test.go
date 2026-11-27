//go:build windows

package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	s, err := New(filepath.Join(t.TempDir(), "registry"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func remember(t *testing.T, s *Store, alias, serial string) Device {
	t.Helper()
	d, err := s.Remember(context.Background(), alias, serial, "BiDirectional SDI/HDMI 12G")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestRegistryPersistenceRenameAndBackup(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	if list, err := s.List(ctx); err != nil || len(list) != 0 {
		t.Fatalf("%v %v", list, err)
	}
	if _, err := os.Stat(s.root); !os.IsNotExist(err) {
		t.Fatal("read created storage")
	}
	before := remember(t, s, "BiDirectional SDI/HDMI 12G", "SERIAL-A")
	raw, _ := os.ReadFile(s.Path())
	reopened, _ := New(s.root)
	got, err := reopened.Resolve(ctx, "bidirectional sdi/hdmi 12g")
	if err != nil || got.Serial != "SERIAL-A" || got.CreatedAt != before.CreatedAt {
		t.Fatalf("%+v %v", got, err)
	}
	idempotent := remember(t, reopened, before.Alias, before.Serial)
	if idempotent != before {
		t.Fatal("idempotent remember changed entry")
	}
	if _, err := os.Stat(s.Path() + ".bak"); !os.IsNotExist(err) {
		t.Fatal("idempotent remember wrote backup")
	}
	renamed, err := s.Rename(ctx, before.Alias, "Ekran główny")
	if err != nil || renamed.Serial != before.Serial || renamed.CreatedAt != before.CreatedAt {
		t.Fatalf("%+v %v", renamed, err)
	}
	backup, _ := os.ReadFile(s.Path() + ".bak")
	if !bytes.Equal(raw, backup) {
		t.Fatal("backup does not contain previous configuration")
	}
	if _, err := s.Resolve(ctx, before.Alias); err == nil {
		t.Fatal("old alias still resolves")
	}
	if d, err := s.Resolve(ctx, "EKRAN GŁÓWNY"); err != nil || d.Serial != "SERIAL-A" {
		t.Fatalf("%+v %v", d, err)
	}
}

func TestRegistryConflictsNeverRebind(t *testing.T) {
	s := testStore(t)
	remember(t, s, "A", "SERIAL-A")
	remember(t, s, "B", "SERIAL-B")
	before, _ := os.ReadFile(s.Path())
	for _, op := range []func() error{
		func() error { _, err := s.Remember(context.Background(), "a", "SERIAL-B", "name"); return err },
		func() error { _, err := s.Remember(context.Background(), "New", "SERIAL-A", "name"); return err },
		func() error { _, err := s.Rename(context.Background(), "A", "b"); return err },
		func() error { _, err := s.Rename(context.Background(), "Missing", "C"); return err },
	} {
		if err := op(); err == nil {
			t.Fatal("conflict accepted")
		}
		after, _ := os.ReadFile(s.Path())
		if !bytes.Equal(before, after) {
			t.Fatal("conflict changed config")
		}
	}
}

func TestRegistryRejectsCorruptionWithoutRecovery(t *testing.T) {
	for _, raw := range []string{`{`, `null`, `{"schema_version":2,"devices":[]}`, `{"schema_version":1,"devices":null}`, `{"schema_version":1,"devices":[],"unknown":1}`, `{"schema_version":1,"schema_version":2,"devices":[]}`, `{"schema_version":1,"Schema_Version":1,"devices":[]}`, `{"schema_version":1,"devices":[]} {}`, strings.Repeat(" ", maxBytes+1)} {
		s := testStore(t)
		if err := os.MkdirAll(s.root, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(s.Path(), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.List(context.Background()); err == nil {
			t.Fatal("accepted bad config")
		}
		if _, err := s.Remember(context.Background(), "A", "S", "name"); err == nil {
			t.Fatal("overwrote corrupt config")
		}
		after, _ := os.ReadFile(s.Path())
		if string(after) != raw {
			t.Fatal("corrupt file was replaced")
		}
	}
	s := testStore(t)
	d := remember(t, s, "A", "S")
	for _, duplicate := range []Device{d, func() Device { x := d; x.Alias = "a"; x.Serial = "other"; return x }(), func() Device { x := d; x.Alias = "B"; return x }()} {
		data, _ := json.Marshal(Config{SchemaVersion: 1, Devices: []Device{d, duplicate}})
		if err := os.WriteFile(s.Path(), data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Resolve(context.Background(), "A"); err == nil {
			t.Fatal("resolved duplicate registry")
		}
	}
}

func TestRegistryConcurrentUpdatesAndReads(t *testing.T) {
	s := testStore(t)
	remember(t, s, "Initial", "INITIAL")
	var wg sync.WaitGroup
	errs := make(chan error, 9)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := s.Remember(context.Background(), fmt.Sprintf("Alias %d", i), fmt.Sprintf("SERIAL-%d", i), "name")
			errs <- err
		}(i)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 40; i++ {
			if _, err := s.List(context.Background()); err != nil {
				errs <- err
				return
			}
		}
		errs <- nil
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.List(context.Background())
	if err != nil || len(list) != 9 {
		t.Fatalf("lost update: %d %v", len(list), err)
	}
}

func TestRegistryCancellationAndFailedPublication(t *testing.T) {
	s := testStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Remember(ctx, "A", "S", "name"); err != context.Canceled {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.root); !os.IsNotExist(err) {
		t.Fatal("cancelled write created directory")
	}
	remember(t, s, "A", "S")
	before, _ := os.ReadFile(s.Path())
	unlock, err := lock(context.Background(), filepath.Join(s.root, "config.lock"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 35*time.Millisecond)
	defer cancel()
	if _, err := s.Rename(ctx, "A", "B"); err != context.DeadlineExceeded {
		t.Fatal(err)
	}
	if err := unlock(); err != nil {
		t.Fatal(err)
	}
	// A real Windows handle without FILE_SHARE_DELETE prevents publication.
	p, _ := winPath(s.Path())
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, renameErr := s.Rename(context.Background(), "A", "B")
	_ = syscall.CloseHandle(h)
	if renameErr == nil {
		t.Fatal("replacement unexpectedly succeeded")
	}
	after, _ := os.ReadFile(s.Path())
	if !bytes.Equal(before, after) {
		t.Fatal("failed publication damaged config")
	}
	files, _ := filepath.Glob(filepath.Join(s.root, ".config-*.tmp"))
	if len(files) != 0 {
		t.Fatal("temporary files leaked")
	}
	if _, err := s.Rename(context.Background(), "A", "B"); err != nil {
		t.Fatal("lock not released", err)
	}
}

func TestRegistryInvalidAliasesAndLongPath(t *testing.T) {
	for _, alias := range []string{"", " a", "a ", "a\nb", strings.Repeat("x", 97), string([]byte{255})} {
		if err := ValidateAlias(alias); err == nil {
			t.Fatalf("accepted %q", alias)
		}
	}
	if err := ValidateAlias("BiDirectional SDI/HDMI 12G"); err != nil {
		t.Fatal(err)
	}
	s, err := New(filepath.Join(t.TempDir(), strings.Repeat("a", 100), strings.Repeat("b", 100), strings.Repeat("c", 100)))
	if err != nil {
		t.Fatal(err)
	}
	remember(t, s, "Name", "SERIAL")
	if _, err := s.Rename(context.Background(), "Name", "Renamed"); err != nil {
		t.Fatal(err)
	}
}
