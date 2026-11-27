//go:build windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"lutmanager/internal/metadata"
	"lutmanager/internal/probe"
	"lutmanager/internal/registry"
)

func TestRememberOriginalNameAndLocalCommands(t *testing.T) {
	root := filepath.Join(t.TempDir(), "config")
	calls := 0
	diagnostic := func(_ context.Context, args []string, out, errOut io.Writer, identity bool) int {
		calls++
		if identity {
			_ = json.NewEncoder(out).Encode(metadata.IdentityReport{Mode: "real", Status: "identity_read_from_device", HandleClosed: true, Identity: metadata.Identity{USBSerial: "SERIAL-A"}})
		} else {
			if len(args) < 2 || args[0] != "--serial" || args[1] != "SERIAL-A" {
				t.Fatalf("wrong serial: %v", args)
			}
			_ = json.NewEncoder(out).Encode(metadata.Report{Mode: "real", Status: "metadata_read_from_device", Device: &probe.Device{Description: registry.Model}, Identity: &metadata.Identity{USBSerial: "SERIAL-A"}, Selection: &metadata.SerialSelection{Status: "selected_by_usb_serial"}, Fields: []metadata.Field{{Name: "DeviceName", Value: "BiDirectional SDI/HDMI 12G", Status: "read_from_device"}}})
		}
		return 0
	}
	var out, errOut bytes.Buffer
	if code := runRegistry(context.Background(), []string{"remember", "--config-dir", root}, &out, &errOut, diagnostic); code != 0 {
		t.Fatalf("%d %s", code, errOut.String())
	}
	if calls != 2 {
		t.Fatal(calls)
	}
	s, _ := registry.New(root)
	d, err := s.Resolve(context.Background(), "BiDirectional SDI/HDMI 12G")
	if err != nil || d.Serial != "SERIAL-A" {
		t.Fatalf("%+v %v", d, err)
	}
	for _, args := range [][]string{{"list", "--config-dir", root}, {"rename", "--config-dir", root, "--alias", d.Alias, "--to", "My box"}} {
		out.Reset()
		errOut.Reset()
		if code := runRegistry(context.Background(), args, &out, &errOut, func(context.Context, []string, io.Writer, io.Writer, bool) int {
			t.Fatal("local operation used USB")
			return 1
		}); code != 0 {
			t.Fatalf("%d %s", code, errOut.String())
		}
	}
}

func TestRememberFailureDoesNotSave(t *testing.T) {
	for _, code := range []int{1, 3} {
		root := filepath.Join(t.TempDir(), "config")
		var out, errOut bytes.Buffer
		got := runRegistry(context.Background(), []string{"remember", "--serial", "SERIAL-A", "--config-dir", root}, &out, &errOut, func(context.Context, []string, io.Writer, io.Writer, bool) int { return code })
		if got != code {
			t.Fatal(got)
		}
		if _, err := os.Stat(filepath.Join(root, "config.json")); !os.IsNotExist(err) {
			t.Fatal("saved failed hardware verification")
		}
	}
}

func TestAliasCLIRejectsConflictsAndUnknownNames(t *testing.T) {
	for _, command := range []string{"read", "identity"} {
		for _, args := range [][]string{{"--alias", ""}, {"--alias", "A", "--serial", "B"}, {"--alias", "A", "--device", "B"}, {"--config-dir", "somewhere"}, {"--alias", "A", "--config-dir", ""}} {
			var out, errOut bytes.Buffer
			if code := run(context.Background(), append([]string{"devices", command}, args...), &out, &errOut); code != 2 || out.Len() != 0 {
				t.Fatalf("%s %v: %d", command, args, code)
			}
		}
		var out, errOut bytes.Buffer
		if code := runDeviceDiagnostic(context.Background(), []string{"--alias", "Unknown", "--config-dir", t.TempDir()}, &out, &errOut, true, command == "identity"); code != 1 || out.Len() != 0 {
			t.Fatalf("%d %s", code, out.String())
		}
	}
}
