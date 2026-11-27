//go:build windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"lutmanager/internal/ipc"
	"lutmanager/internal/library"
	"lutmanager/internal/testfixture"
	"lutmanager/internal/upload"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func simulationFixture(t *testing.T) (*DesktopService, string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s, err := newDesktopService(ctx, t.TempDir(), true, func(context.Context, []string, io.Writer, io.Writer, bool) int {
		t.Fatal("USB in simulation")
		return 1
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "identity.cube")
	if err := os.WriteFile(file, []byte(testfixture.Identity33()), 0600); err != nil {
		t.Fatal(err)
	}
	l, err := s.lib.Import(ctx, file, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateProfile("Test SDR", "SDR", "Monitor referencyjny", l.Entry.SHA256); err != nil {
		t.Fatal(err)
	}
	return s, l.Entry.SHA256
}
func awaitJob(t *testing.T, s *DesktopService, condition func(desktopUpload) bool) desktopUpload {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		s.mu.RLock()
		job, exists := s.uploads["DEMO-12G-A"]
		s.mu.RUnlock()
		if exists && condition(job) {
			return job
		}
		select {
		case <-timer.C:
			t.Fatal("simulation did not reach expected state", job)
		case <-tick.C:
		}
	}
}
func TestSimulationCompleteCancelTrashAndPhysicalGuard(t *testing.T) {
	s, id := simulationFixture(t)
	before, _ := os.ReadFile(s.store.Path())
	s.uploader = upload.NewEngine(upload.NewSimulator(0).Open)
	if err := s.StartSimulation("Test SDR", "DEMO-12G-A"); err != nil {
		t.Fatal(err)
	}
	job := awaitJob(t, s, func(j desktopUpload) bool { return !j.Running })
	if job.Error != "" || job.Result == nil || job.Result.Mode != "simulation" || job.Result.BytesSent != 143748 || job.Result.ValueWriteAttempts != 37 || !job.Result.NameConfirmed || job.Result.HardwareVerified || !job.Result.HandleClosed {
		t.Fatal(job)
	}
	raw, err := s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	var snap desktopSnapshot
	if err = json.Unmarshal([]byte(raw), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Reads["DEMO-12G-A"].Mode != "demo" || snap.Uploads["DEMO-12G-A"].Progress.Percent != 100 {
		t.Fatal(raw)
	}
	s.uploader = upload.NewEngine(upload.NewSimulator(20 * time.Millisecond).Open)
	if err := s.StartSimulation("Test SDR", "DEMO-12G-A"); err != nil {
		t.Fatal(err)
	}
	awaitJob(t, s, func(j desktopUpload) bool { return j.Progress.Sent >= 4096 })
	if err := s.StartSimulation("Test SDR", "DEMO-12G-A"); err == nil {
		t.Fatal("duplicate job accepted")
	}
	if err := s.CancelSimulation("DEMO-12G-A"); err != nil {
		t.Fatal(err)
	}
	job = awaitJob(t, s, func(j desktopUpload) bool { return !j.Running })
	if job.Result.State != "unverified" || job.Result.NameConfirmed || !job.Result.HandleClosed {
		t.Fatal(job)
	}
	s.mu.RLock()
	_, stale := s.reads["DEMO-12G-A"]
	s.mu.RUnlock()
	if stale {
		t.Fatal("partial upload retained stale metadata")
	}
	if err := s.StartSimulation("Test SDR", "DEMO-12G-B"); err == nil {
		t.Fatal("offline device accepted")
	}
	if err := s.TrashLUT(id); err != nil {
		t.Fatal(err)
	}
	if err := s.StartSimulation("Test SDR", "DEMO-12G-A"); !errors.Is(err, library.ErrTrashed) {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(s.store.Path())
	if string(before) != string(after) {
		t.Fatal("simulation changed profile config")
	}
	// An incorrect IPC call into a real service must not touch the USB runner.
	s.demo = false
	if err := s.StartSimulation("Test SDR", "DEMO-12G-A"); err == nil {
		t.Fatal("physical guard bypassed")
	}
	if r := s.handleIPC(context.Background(), ipc.Request{Version: 1, Command: "simulate-profile", Name: "Test SDR", Device: "Monitor referencyjny"}); r.Code == 0 {
		t.Fatal("real IPC accepted simulation")
	}
}

func TestSimulationCLIUsesSameServiceThroughRealIPC(t *testing.T) {
	s, _ := simulationFixture(t)
	s.uploader = upload.NewEngine(upload.NewSimulator(0).Open)
	server, err := ipc.Listen(s.ctx, filepath.Dir(s.store.Path()), s.handleIPC)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	var out, stderr bytes.Buffer
	if code := runApp(s.ctx, []string{"simulate-profile", "--name", "Test SDR", "--alias", "Monitor referencyjny", "--config-dir", filepath.Dir(s.store.Path())}, &out, &stderr); code != 0 {
		t.Fatal(code, stderr.String())
	}
	job := awaitJob(t, s, func(j desktopUpload) bool { return !j.Running })
	if job.Result == nil || job.Result.Mode != "simulation" || !job.Result.NameConfirmed {
		t.Fatal(job)
	}
}
