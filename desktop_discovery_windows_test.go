//go:build windows

package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"lutmanager/internal/metadata"
	"lutmanager/internal/probe"
	"lutmanager/internal/registry"
)

func TestAutoDiscoveryMultipleDevicesReconnectAndFailedVerification(t *testing.T) {
	ctx := context.Background()
	present := true
	bad := false
	ids := []string{`USB\VID_1EDB&PID_BE89&MI_00\A`, `USB\VID_1EDB&PID_BE89&MI_00\B`}
	diag := func(_ context.Context, args []string, out, stderr io.Writer, identity bool) int {
		serial := args[1]
		if args[0] == "--device" {
			serial = serial[len(serial)-1:]
		}
		if identity {
			status := "identity_read_from_device"
			if !present {
				status = "offline"
			}
			r := metadata.IdentityReport{Mode: "real", ReadOnly: true, Status: status, HandleClosed: true, Identity: metadata.Identity{USBSerial: serial, USBSerialStatus: "read_from_usb_descriptor"}}
			if args[0] == "--serial" {
				r.Selection = &metadata.SerialSelection{Status: "selected_by_usb_serial", RequestedSerial: serial}
			}
			json.NewEncoder(out).Encode(r)
			if !present {
				return 1
			}
			return 0
		}
		r := metadata.Report{Mode: "real", ReadOnly: true, Status: "metadata_read_from_device", Identity: &metadata.Identity{USBSerial: serial}, Selection: &metadata.SerialSelection{Status: "selected_by_usb_serial"}, Device: &probe.Device{Description: registry.Model}, Fields: []metadata.Field{{Name: "DeviceName", Status: "read_from_device", Value: "BiDirectional 12G"}}}
		if bad {
			r.Identity.USBSerial = "WRONG"
		}
		json.NewEncoder(out).Encode(r)
		return 0
	}
	s, err := newDesktopService(ctx, t.TempDir(), false, diag)
	if err != nil {
		t.Fatal(err)
	}
	s.enumerate = func(context.Context) ([]probe.Device, error) {
		if !present {
			return nil, nil
		}
		return []probe.Device{{InstanceID: ids[0]}, {InstanceID: ids[1]}, {InstanceID: `USB\VID_0000&PID_0000\other`}}, nil
	}
	bad = true
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	d, _ := s.store.List(ctx)
	if len(d) != 0 || s.discoveryError == "" {
		t.Fatal("unverified device added")
	}
	bad = false
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	d, _ = s.store.List(ctx)
	if len(d) != 2 || d[0].Alias == d[1].Alias {
		t.Fatal(d)
	}
	if _, err := s.store.CreateProfile(ctx, "My profile", "SDR", d[0].Alias, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(s.store.Path())
	present = false
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	present = true
	ids[0] = `USB\VID_1EDB&PID_BE89&MI_00\NEW-A`
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(s.store.Path())
	if string(before) != string(after) {
		t.Fatal("reconnect changed profiles or duplicated device")
	}
}

func TestDesktopProfileEditDeleteNeverUsesUSB(t *testing.T) {
	s, err := newDesktopService(context.Background(), t.TempDir(), true, func(context.Context, []string, io.Writer, io.Writer, bool) int {
		t.Fatal("USB in profile edit")
		return 1
	})
	if err != nil {
		t.Fatal(err)
	}
	// Use the existing integration test's import path through the service separately;
	// deletion itself must also work if its local file has gone missing.
	p, err := s.store.CreateProfile(context.Background(), "Temporary", "SDR", "Monitor referencyjny", strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateProfile(p.Name, p.UpdatedAt.Format(time.RFC3339Nano), "Changed", "HDR", "Monitor referencyjny", strings.Repeat("b", 64)); err == nil {
		t.Fatal("missing replacement LUT accepted")
	}
	if err := s.DeleteProfile(p.Name, p.UpdatedAt.Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
}
