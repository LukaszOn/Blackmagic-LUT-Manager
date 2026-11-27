//go:build windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"lutmanager/internal/library"
	"lutmanager/internal/profiles"
	"lutmanager/internal/registry"
	"lutmanager/internal/testfixture"
)

func TestProfilesCLICreateListCheck(t *testing.T) {
	root := t.TempDir()
	configDir, libDir := filepath.Join(root, "config"), filepath.Join(root, "library")
	store, err := registry.New(configDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Remember(context.Background(), "Monitor", "SYNTHETIC-CLI", "Synthetic device"); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "synthetic.cube")
	if err := os.WriteFile(source, []byte(testfixture.Identity33()), 0600); err != nil {
		t.Fatal(err)
	}
	lib, err := library.New(libDir)
	if err != nil {
		t.Fatal(err)
	}
	imported, err := lib.Import(context.Background(), source, "")
	if err != nil {
		t.Fatal(err)
	}
	call := func(args ...string) []byte {
		t.Helper()
		var out, errOut bytes.Buffer
		args = append(args, "--config-dir", configDir)
		if code := run(context.Background(), args, &out, &errOut); code != 0 {
			t.Fatalf("%v: %d %s", args, code, errOut.String())
		}
		return out.Bytes()
	}
	var saved struct {
		Status  string           `json:"status"`
		Profile registry.Profile `json:"profile"`
	}
	if err := json.Unmarshal(call("profiles", "create", "--name", "Monitor SDR", "--label", "SDR", "--device-alias", "Monitor", "--lut", imported.Entry.SHA256, "--library-dir", libDir), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Status != "profile_saved_locally" || saved.Profile.DeviceSerial != "SYNTHETIC-CLI" {
		t.Fatalf("%+v", saved)
	}
	var listed struct {
		Status   string                    `json:"status"`
		Profiles []registry.ProfileBinding `json:"profiles"`
	}
	if err := json.Unmarshal(call("profiles", "list"), &listed); err != nil || len(listed.Profiles) != 1 || listed.Status != "saved_profiles_not_checked" {
		t.Fatalf("%+v %v", listed, err)
	}
	var checked profiles.Check
	if err := json.Unmarshal(call("profiles", "check", "--name", "monitor sdr", "--library-dir", libDir), &checked); err != nil {
		t.Fatal(err)
	}
	if checked.Binding.Profile != saved.Profile || checked.LUT.SHA256 != imported.Entry.SHA256 || checked.DeviceStatus != "not_checked" || checked.HardwareVerified || checked.USBControlTransfers != 0 {
		t.Fatalf("%+v", checked)
	}
	if err := os.Remove(imported.CubePath); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := run(context.Background(), []string{"profiles", "check", "--name", "Monitor SDR", "--config-dir", configDir, "--library-dir", libDir}, &out, &errOut); code != 1 || out.Len() != 0 {
		t.Fatal(code, out.String(), errOut.String())
	}
}

func TestProfilesCLIRejectsUnsafeOrIncompleteCommands(t *testing.T) {
	for _, args := range [][]string{
		{"profiles"}, {"profiles", "apply"}, {"profiles", "create"}, {"profiles", "check"},
		{"profiles", "list", "extra"}, {"profiles", "list", "--config-dir", ""},
		{"profiles", "check", "--name", "Test", "--upload"},
		{"profiles", "create", "--name", "Test", "--label", "AUTO", "--device-alias", "Monitor", "--lut", "bad"},
	} {
		var out, errOut bytes.Buffer
		if code := run(context.Background(), args, &out, &errOut); code != 2 || out.Len() != 0 {
			t.Fatal(args, code, out.String(), errOut.String())
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out, errOut bytes.Buffer
	if code := run(ctx, []string{"profiles", "list", "--config-dir", t.TempDir()}, &out, &errOut); code != 3 || out.Len() != 0 {
		t.Fatal(code, out.String(), errOut.String())
	}
}
