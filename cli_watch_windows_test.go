//go:build windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"lutmanager/internal/metadata"
	"lutmanager/internal/registry"
)

func TestWatchPinsSerialAcrossAliasRenameAndReuse(t *testing.T) {
	root := t.TempDir()
	store, _ := registry.New(root)
	if _, err := store.Remember(context.Background(), "Monitor", "A", "Synthetic"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	var out, errOut bytes.Buffer
	calls := 0
	code := runWatch(ctx, []string{"--alias", "Monitor", "--config-dir", root, "--interval", "1s"}, &out, &errOut, func(_ context.Context, args []string, out, errOut io.Writer, identity bool) int {
		calls++
		if !identity || args[0] != "--serial" || args[1] != "A" {
			t.Fatal(args, identity)
		}
		if calls == 1 {
			if _, err := store.Rename(ctx, "Monitor", "Renamed"); err != nil {
				t.Fatal(err)
			}
			if _, err := store.Remember(ctx, "Monitor", "B", "Different synthetic"); err != nil {
				t.Fatal(err)
			}
		} else {
			cancel()
		}
		r := metadata.IdentityReport{SchemaVersion: 1, Mode: "real", ReadOnly: true, Status: "offline", Selection: &metadata.SerialSelection{RequestedSerial: "A", Status: "offline"}}
		if err := json.NewEncoder(out).Encode(r); err != nil {
			t.Fatal(err)
		}
		return 1
	})
	if code != 0 || calls != 2 || !strings.Contains(out.String(), `"type":"watch_stopped"`) {
		t.Fatal(code, calls, out.String(), errOut.String())
	}
}

func TestWatchDurationEmptyRegistryAndArgumentValidation(t *testing.T) {
	var out, errOut bytes.Buffer
	noIO := func(context.Context, []string, io.Writer, io.Writer, bool) int { t.Fatal("unexpected USB"); return 1 }
	code := runWatch(context.Background(), []string{"--config-dir", t.TempDir(), "--duration", "20ms"}, &out, &errOut, noIO)
	if code != 0 || !strings.Contains(out.String(), `"devices":[]`) || !strings.Contains(out.String(), `"reason":"duration_elapsed"`) {
		t.Fatal(code, out.String(), errOut.String())
	}
	for _, args := range [][]string{{"--interval", "0s"}, {"--interval", "500ms"}, {"--timeout", "0s"}, {"--duration", "-1s"}, {"--alias", ""}, {"--config-dir", ""}, {"--upload"}, {"extra"}} {
		out.Reset()
		errOut.Reset()
		if code := runWatch(context.Background(), args, &out, &errOut, noIO); code != 2 || out.Len() != 0 {
			t.Fatal(args, code, out.String())
		}
	}
}
