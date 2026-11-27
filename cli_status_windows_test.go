//go:build windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"testing"

	"lutmanager/internal/availability"
	"lutmanager/internal/metadata"
	"lutmanager/internal/registry"
)

func TestDeviceStatusCLIUsesSerialIdentityAndReportsOffline(t *testing.T) {
	root := t.TempDir()
	store, err := registry.New(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Remember(context.Background(), "Monitor", "SYNTHETIC", "Synthetic device"); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"offline", "identity_unresolved"} {
		var out, errOut bytes.Buffer
		code := runStatus(context.Background(), []string{"--alias", "Monitor", "--config-dir", root}, &out, &errOut, false, func(_ context.Context, args []string, out, errOut io.Writer, identity bool) int {
			if !identity || len(args) != 4 || args[0] != "--serial" || args[1] != "SYNTHETIC" {
				t.Fatalf("unexpected operation %v %v", args, identity)
			}
			r := metadata.IdentityReport{SchemaVersion: 1, Mode: "real", ReadOnly: true, Status: state, Selection: &metadata.SerialSelection{RequestedSerial: "SYNTHETIC", Status: state}, Error: "synthetic observation"}
			if err := json.NewEncoder(out).Encode(r); err != nil {
				t.Fatal(err)
			}
			return 1
		})
		wantCode := 0
		wantState := "offline"
		if state != "offline" {
			wantCode = 1
			wantState = "unknown"
		}
		var result struct {
			Devices []availability.Status `json:"devices"`
		}
		if err := json.Unmarshal(out.Bytes(), &result); err != nil || code != wantCode || len(result.Devices) != 1 || result.Devices[0].State != wantState {
			t.Fatal(code, out.String(), errOut.String(), err)
		}
	}
}

func TestStatusCLIRejectsBadArgumentsAndMissingBindingsBeforeIO(t *testing.T) {
	for _, profile := range []bool{false, true} {
		for _, args := range [][]string{{"--timeout", "0s"}, {"--config-dir", ""}, {"--upload"}} {
			var out, errOut bytes.Buffer
			if code := runStatus(context.Background(), args, &out, &errOut, profile, nil); code != 2 {
				t.Fatal(code)
			}
		}
		args := []string{"--config-dir", filepath.Join(t.TempDir(), "missing")}
		if profile {
			args = append(args, "--name", "Missing")
		} else {
			args = append(args, "--alias", "Missing")
		}
		var out, errOut bytes.Buffer
		code := runStatus(context.Background(), args, &out, &errOut, profile, func(context.Context, []string, io.Writer, io.Writer, bool) int { t.Fatal("unexpected I/O"); return 0 })
		if code != 1 || out.Len() != 0 {
			t.Fatal(code, out.String())
		}
	}
}
