//go:build windows

package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"lutmanager/internal/library"
	"lutmanager/internal/metadata"
	"lutmanager/internal/testfixture"
)

func TestDesktopDemoLocalWorkflowNeverTouchesUSB(t *testing.T) {
	ctx := context.Background()
	s, err := newDesktopService(ctx, t.TempDir(), true, func(context.Context, []string, io.Writer, io.Writer, bool) int { t.Fatal("USB in demo"); return 1 })
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadDevice("DEMO-12G-A"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "identity.cube")
	if err := os.WriteFile(file, []byte(testfixture.Identity33()), 0600); err != nil {
		t.Fatal(err)
	}
	s.pickFile = func() (string, error) { return file, nil }
	raw, err := s.ImportLUT("Test SDR")
	if err != nil {
		t.Fatal(err)
	}
	var imported library.ImportResult
	if err := json.Unmarshal([]byte(raw), &imported); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateProfile("Profil testowy", "SDR", "Monitor referencyjny", imported.Entry.SHA256); err != nil {
		t.Fatal(err)
	}
	if err := s.RenameDevice("Monitor referencyjny", "Nowy alias"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CheckProfile("Profil testowy"); err != nil {
		t.Fatal(err)
	}
	raw, err = s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	var snap desktopSnapshot
	if err := json.Unmarshal([]byte(raw), &snap); err != nil {
		t.Fatal(err)
	}
	if !snap.Demo || len(snap.Profiles) != 1 || snap.Profiles[0].Device.Alias != "Nowy alias" || snap.States[0].State != "online" || len(snap.LUTs) != 1 {
		t.Fatalf("bad snapshot: %s", raw)
	}
	// The UI tooltip must point at the actual managed file, including custom roots.
	if snap.LUTs[0].CubePath != imported.CubePath || !filepath.IsAbs(snap.LUTs[0].CubePath) {
		t.Fatalf("wrong GUI file path: %q, want %q", snap.LUTs[0].CubePath, imported.CubePath)
	}
	if _, err := os.Stat(snap.LUTs[0].CubePath); err != nil {
		t.Fatalf("GUI file path does not exist: %v", err)
	}
	before, err := os.ReadFile(s.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.TrashLUT(imported.Entry.SHA256); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CheckProfile("Profil testowy"); !errors.Is(err, library.ErrTrashed) {
		t.Fatal("trashed profile remains valid", err)
	}
	raw, err = s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(raw), &snap); err != nil {
		t.Fatal(err)
	}
	if len(snap.LUTs) != 0 || len(snap.Trash) != 1 || len(snap.Profiles) != 1 {
		t.Fatal("wrong trash snapshot", raw)
	}
	if err := s.RestoreLUT(imported.Entry.SHA256); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CheckProfile("Profil testowy"); err != nil {
		t.Fatal("profile not recovered", err)
	}
	after, err := os.ReadFile(s.store.Path())
	if err != nil || string(before) != string(after) {
		t.Fatal("trash/restore changed profile bindings", err)
	}
	// Corruption is caught by the same profile path used from the GUI.
	if err := os.WriteFile(imported.CubePath, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CheckProfile("Profil testowy"); err == nil {
		t.Fatal("corrupt LUT accepted")
	}
	// Starting demo again must preserve locally renamed devices and profiles.
	restarted, err := newDesktopService(ctx, filepath.Dir(s.store.Path()), true, s.diagnostic)
	if err != nil {
		t.Fatal(err)
	}
	devices, err := restarted.store.List(ctx)
	if err != nil || len(devices) != 2 {
		t.Fatalf("restart devices: %v, %v", devices, err)
	}
	for _, d := range devices {
		if d.Serial == "DEMO-12G-A" && d.Alias != "Nowy alias" {
			t.Fatal("demo restart replaced local alias")
		}
	}
}

func TestDesktopOfflineClearsMetadataAndReadFailureDoesNotReuseIt(t *testing.T) {
	ctx := context.Background()
	s, err := newDesktopService(ctx, t.TempDir(), false, func(_ context.Context, args []string, out, stderr io.Writer, identity bool) int {
		if !identity {
			io.WriteString(stderr, "synthetic read failed")
			return 1
		}
		r := metadata.IdentityReport{SchemaVersion: 1, Mode: "real", ReadOnly: true, Status: "offline", Selection: &metadata.SerialSelection{RequestedSerial: args[1], Status: "offline"}}
		_ = json.NewEncoder(out).Encode(r)
		return 1
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.store.Remember(ctx, "Monitor", "SYNTHETIC", "Test"); err != nil {
		t.Fatal(err)
	}
	s.reads["SYNTHETIC"] = metadata.Report{Status: "old"}
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	if s.states[0].State != "offline" || len(s.reads) != 0 {
		t.Fatal("stale metadata retained")
	}
	s.reads["SYNTHETIC"] = metadata.Report{Status: "old"}
	if _, err := s.ReadDevice("SYNTHETIC"); err == nil || len(s.reads) != 0 {
		t.Fatal("failed read retained old values")
	}
	if _, err := s.ReadDevice("not-saved"); err == nil {
		t.Fatal("unsaved serial accepted")
	}
}

func TestDesktopHardwareGateCancelsQueuedOperation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered := make(chan struct{})
	var calls atomic.Int32
	s, err := newDesktopService(ctx, t.TempDir(), false, func(ctx context.Context, _ []string, out, stderr io.Writer, _ bool) int {
		if calls.Add(1) == 1 {
			close(entered)
		}
		<-ctx.Done()
		return 3
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.store.Remember(ctx, "Monitor", "SYNTHETIC", "Test")
	if err != nil {
		t.Fatal(err)
	}
	refreshDone := make(chan error, 1)
	go func() { refreshDone <- s.Refresh() }()
	<-entered
	readDone := make(chan error, 1)
	go func() { _, err := s.ReadDevice("SYNTHETIC"); readDone <- err }()
	cancel()
	select {
	case <-refreshDone:
	case <-time.After(time.Second):
		t.Fatal("refresh did not cancel")
	}
	select {
	case err := <-readDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("queued read error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("queued read did not cancel")
	}
	if calls.Load() != 1 {
		t.Fatal("overlapping or post-cancel USB operation")
	}
}

func TestDesktopImportCancelAndInvalidFileDoNotAddEntries(t *testing.T) {
	s, err := newDesktopService(context.Background(), t.TempDir(), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.pickFile = func() (string, error) { return "", nil }
	if result, err := s.ImportLUT(""); err != nil || result != "" {
		t.Fatal(result, err)
	}
	s.pickFile = func() (string, error) { return "", errors.New("cancelled by user") }
	if result, err := s.ImportLUT(""); err != nil || result != "" || len(s.activity) != 0 {
		t.Fatalf("Windows cancel should be silent: %q, %v, %v", result, err, s.activity)
	}
	pickerError := errors.New("file dialog failed")
	s.pickFile = func() (string, error) { return "", pickerError }
	if _, err := s.ImportLUT(""); !errors.Is(err, pickerError) {
		t.Fatalf("real picker error hidden: %v", err)
	}
	file := filepath.Join(t.TempDir(), "wrong.cube")
	_ = os.WriteFile(file, []byte("LUT_3D_SIZE 17\n"), 0600)
	s.pickFile = func() (string, error) { return file, nil }
	if _, err := s.ImportLUT(""); err == nil {
		t.Fatal("invalid LUT accepted")
	}
	entries, err := s.lib.List(context.Background())
	if err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}
