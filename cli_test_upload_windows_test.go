//go:build windows

package main

import (
	"bytes"
	"context"
	"errors"
	"lutmanager/internal/metadata"
	"lutmanager/internal/upload"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestExperimentalCLIRequiresExactApprovalAndPreservesConfig(t *testing.T) {
	s, id := simulationFixture(t)
	root := filepath.Dir(s.store.Path())
	before, _ := os.ReadFile(s.store.Path())
	calls := 0
	runner := func(ctx context.Context, task nativeUploadTask, _ time.Duration, progress func(upload.Progress)) (metadata.NativeUploadReport, error) {
		calls++
		p, err := upload.FromSnapshot(ctx, task.Plan)
		if err != nil || task.Expected == nil || task.Expected.Validate(ctx, task.Serial, p) != nil {
			t.Fatal(err)
		}
		progress(upload.Progress{State: "uploading", Total: 143748, Sent: 4096, Percent: 2})
		r := fakeNativeReadiness(task.Serial, p)
		r.Operation = "upload"
		r.Status = "unverified"
		r.Error = "MOCK"
		return r, errors.New("MOCK")
	}
	args := []string{"--profile", "Test SDR", "--alias", "Monitor referencyjny", "--config-dir", root, "--expect-serial", "DEMO-12G-A", "--expect-source-sha256", id, "--expect-firmware", "MOCK", "--expect-lut-name", "old.cube"}
	var out, stderr bytes.Buffer
	if code := runConfirmedTestUpload(s.ctx, args, &out, &stderr, runner); code != 2 || calls != 0 {
		t.Fatal(code)
	}
	args = append(args, "--confirm-overwrite")
	if code := runConfirmedTestUpload(s.ctx, args, &out, &stderr, runner); code != 6 || calls != 1 {
		t.Fatal(code, stderr.String())
	}
	if code := runConfirmedTestUpload(s.ctx, append(args, "--expect-serial", "OTHER"), &out, &stderr, runner); code != 1 || calls != 1 {
		t.Fatal("wrong serial reached worker")
	}
	if err := s.TrashLUT(id); err != nil {
		t.Fatal(err)
	}
	if code := runConfirmedTestUpload(s.ctx, args, &out, &stderr, runner); code != 1 || calls != 1 {
		t.Fatal("trashed file reached worker")
	}
	after, _ := os.ReadFile(s.store.Path())
	if !bytes.Equal(before, after) {
		t.Fatal("test changed profiles")
	}
	if code := runTestUpload(s.ctx, nil, &out, &stderr); code != 2 {
		t.Fatal("unconfirmed command accepted", code)
	}
	if _, err := nativeUploadProcess(s.ctx, nativeUploadTask{}, time.Second, nil); err == nil {
		t.Fatal(err)
	}
}
