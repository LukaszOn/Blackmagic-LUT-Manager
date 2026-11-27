//go:build windows

package profiles

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"testing"

	"lutmanager/internal/metadata"
	"lutmanager/internal/probe"
	"lutmanager/internal/registry"
)

func TestThreeProfilesKeepBindingsAcrossDisconnectAndChangedPort(t *testing.T) {
	s, lut := fixture(t)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		name := fmt.Sprintf("Monitor %d", i)
		if _, err := s.Store.Remember(ctx, name, fmt.Sprintf("SERIAL-%d", i), "Synthetic device"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Create(ctx, name, "SDR", name, lut.Entry.SHA256); err != nil {
			t.Fatal(err)
		}
	}
	before, err := os.ReadFile(s.Store.Path())
	if err != nil {
		t.Fatal(err)
	}
	for phase := 0; phase < 3; phase++ {
		for i := 0; i < 3; i++ {
			serial := fmt.Sprintf("SERIAL-%d", i)
			want := "online"
			if phase == 1 && i == 1 {
				want = "offline"
			}
			status, err := s.Status(ctx, fmt.Sprintf("Monitor %d", i), func(_ context.Context, requested string) (metadata.IdentityReport, error) {
				if requested != serial {
					t.Fatalf("wrong serial %s", requested)
				}
				r := metadata.IdentityReport{SchemaVersion: 1, Mode: "real", ReadOnly: true, Selection: &metadata.SerialSelection{RequestedSerial: requested}}
				if want == "offline" {
					r.Status = "offline"
					r.Selection.Status = "offline"
					return r, metadata.ErrOffline
				}
				r.Status = "identity_read_from_device"
				r.HandleClosed = true
				r.Identity = metadata.Identity{USBSerial: requested, USBSerialStatus: "read_from_usb_descriptor"}
				r.Device = &probe.Device{InstanceID: fmt.Sprintf("TEST-PORT-%d-%d", phase, i), Description: registry.Model, SupportedModel: true}
				r.Selection.Status = "selected_by_usb_serial"
				r.Selection.SnapshotChecked = true
				return r, nil
			})
			if err != nil || status.Connection.State != want || status.Binding.Profile.DeviceSerial != serial || status.LUTOnDevice != "not_verified" {
				t.Fatalf("%+v %v", status, err)
			}
		}
		after, err := os.ReadFile(s.Store.Path())
		if err != nil || !bytes.Equal(before, after) {
			t.Fatal("status modified profile", err)
		}
	}
}

func TestProfileStatusRejectsInvalidLocalLUTBeforeUSB(t *testing.T) {
	s, lut := fixture(t)
	ctx := context.Background()
	if _, err := s.Store.Remember(ctx, "Monitor", "SERIAL", "Synthetic"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "SDR", "SDR", "Monitor", lut.Entry.SHA256); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(lut.CubePath); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Status(ctx, "SDR", func(context.Context, string) (metadata.IdentityReport, error) {
		t.Fatal("USB for invalid local profile")
		return metadata.IdentityReport{}, nil
	}); err == nil {
		t.Fatal("missing LUT accepted")
	}
}
