package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"lutmanager/internal/library"
	"lutmanager/internal/metadata"
	"lutmanager/internal/registry"
	"lutmanager/internal/upload"
	"path/filepath"
	"strings"
	"time"
)

// Production entry: still disabled until a separately authorized hardware-test
// build is made. There is no background, reconnect or startup call to this path.
func runTestUpload(ctx context.Context, args []string, out, stderr io.Writer) int {
	if !metadata.PhysicalUploadEnabled() {
		fmt.Fprintln(stderr, metadata.ErrPhysicalUploadLocked)
		return 5
	}
	return runConfirmedTestUpload(ctx, args, out, stderr, nativeUploadProcess)
}
func runConfirmedTestUpload(parent context.Context, args []string, out, stderr io.Writer, runner nativeUploadRunner) int {
	f := flag.NewFlagSet("devices test-upload", flag.ContinueOnError)
	f.SetOutput(stderr)
	profile := f.String("profile", "", "profile explicitly approved for the test")
	alias := f.String("alias", "", "explicit target alias")
	root := f.String("config-dir", "", "local data directory")
	serial := f.String("expect-serial", "", "approved USB serial")
	sourceHash := f.String("expect-source-sha256", "", "approved original CUBE hash")
	firmware := f.String("expect-firmware", "", "approved current firmware")
	previousLUT := f.String("expect-lut-name", "", "approved current LutName, may be empty")
	confirm := f.Bool("confirm-overwrite", false, "explicitly acknowledge replacing the converter LUT")
	timeout := f.Duration("timeout", 2*time.Minute, "maximum total deadline")
	if f.Parse(args) != nil {
		return 2
	}
	previousSet := false
	f.Visit(func(flag *flag.Flag) {
		if flag.Name == "expect-lut-name" {
			previousSet = true
		}
	})
	hashBytes, hashErr := hex.DecodeString(*sourceHash)
	if f.NArg() != 0 || !*confirm || *profile == "" || *alias == "" || *serial == "" || *firmware == "" || !previousSet || hashErr != nil || len(hashBytes) != 32 || strings.ToLower(*sourceHash) != *sourceHash || *timeout <= 0 || *timeout > 2*time.Minute {
		fmt.Fprintln(stderr, "The test requires overwrite confirmation, the profile, alias, serial number, source checksum, firmware and current LUT name")
		return 2
	}
	ctx, cancel := context.WithTimeout(parent, *timeout)
	defer cancel()
	store, err := registry.New(*root)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	binding, err := store.Profile(ctx, *profile)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	target, err := store.Resolve(ctx, *alias)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if target.Serial != *serial || binding.Profile.LUTSHA256 != *sourceHash {
		fmt.Fprintln(stderr, "The profile or target changed after confirmation. The test was rejected.")
		return 1
	}
	lib, err := library.New(filepath.Dir(store.Path()))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	entry, cube, err := lib.LoadCube(ctx, *sourceHash)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	plan, err := upload.Prepare(ctx, cube, entry.SourceName)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	task := nativeUploadTask{Version: 1, Serial: target.Serial, Plan: plan.Snapshot(), Expected: &upload.Expectation{Serial: target.Serial, PackedSHA256: plan.Snapshot().SHA256, Firmware: *firmware, PreviousLUT: *previousLUT, ExpiresAt: time.Now().UTC().Add(2 * time.Minute)}}
	fmt.Fprintln(stderr, "WARNING: This test replaces the LUT on the selected converter. Use a test video path. Check the image separately after upload.")
	encoder := json.NewEncoder(out)
	if err := encoder.Encode(struct {
		Type         string `json:"type"`
		Profile      string `json:"profile"`
		Alias        string `json:"alias"`
		Serial       string `json:"serial"`
		File         string `json:"file"`
		SourceSHA256 string `json:"source_sha256"`
	}{"test_start", binding.Profile.Name, target.Alias, target.Serial, entry.SourceName, entry.SHA256}); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	var streamErr error
	report, err := runner(ctx, task, *timeout, func(p upload.Progress) {
		if streamErr == nil {
			streamErr = encoder.Encode(nativeUploadEvent{Type: "progress", Progress: &p})
			if streamErr != nil {
				cancel()
			}
		}
	})
	if streamErr != nil {
		fmt.Fprintln(stderr, "Test output was lost. Check the LUT state:", streamErr)
		return 6
	}
	if e := encoder.Encode(nativeUploadEvent{Type: "result", Report: &report}); e != nil {
		fmt.Fprintln(stderr, e)
		return 6
	}
	if report.Status == "unverified" {
		if err != nil {
			fmt.Fprintln(stderr, err)
		}
		return 6
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		if ctx.Err() != nil {
			return 3
		}
		return 1
	}
	if report.Status != "name_confirmed" {
		fmt.Fprintln(stderr, "The test result could not be confirmed")
		return 1
	}
	return 0
}
