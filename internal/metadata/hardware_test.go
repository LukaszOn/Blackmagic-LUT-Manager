//go:build windows && hardwaretest

package metadata

// Opt-in, development-only physical tests. Excluded from ordinary go test.
// They use only the same three metadata reads as devices read, never settings.
import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lutmanager/internal/probe"
)

func hardwareLog(t *testing.T, scenario string) func(string, any) {
	t.Helper()
	if os.Getenv("LUTMANAGER_HARDWARE_TEST") != scenario {
		t.Skip("explicit LUTMANAGER_HARDWARE_TEST=" + scenario + " required")
	}
	file, err := os.Create(filepath.Join("docs", "local", "hardware-"+scenario+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	return func(event string, data any) {
		t.Helper()
		if err := json.NewEncoder(file).Encode(map[string]any{"at": time.Now().UTC(), "event": event, "data": data}); err != nil {
			t.Fatal(err)
		}
		t.Log(event)
	}
}

func hardwareTarget(t *testing.T, ctx context.Context) (probe.Device, string) {
	t.Helper()
	devices, err := (probe.Native{}).Enumerate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d, path, err := selectDevice(devices, "")
	if err != nil {
		t.Fatal(err)
	}
	d.VendorID, d.ProductID, d.SupportedModel = "1EDB", "BE89", true
	return d, path
}

func hardwareCLI(t *testing.T, ctx context.Context, instance string) (Report, error) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, filepath.Join(filepath.Dir(self), "LUTManager.exe"), "devices", "read", "--device", instance, "--timeout", "10s")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	data, runErr := cmd.Output()
	var report Report
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("invalid child report: %v; stdout=%s stderr=%s", err, data, stderr.String())
	}
	return report, runErr
}

func TestHardwareBusy(t *testing.T) {
	log := hardwareLog(t, "busy")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	d, path := hardwareTarget(t, ctx)
	baseline, err := Run(ctx, d.InstanceID)
	log("baseline", baseline)
	if err != nil {
		t.Fatal(err)
	}
	holder, err := openNative(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	t.Cleanup(func() {
		if !closed {
			_ = holder.Close()
		}
	})
	log("holder_open_no_io", map[string]any{"instance": d.InstanceID, "pid": os.Getpid()})
	busy, runErr := hardwareCLI(t, ctx, d.InstanceID)
	log("second_process_read", map[string]any{"report": busy, "process_error": fmt.Sprint(runErr)})
	err = holder.Close()
	closed = true
	log("holder_closed", map[string]any{"error": fmt.Sprint(err)})
	if err != nil {
		t.Fatal(err)
	}
	after, err := Run(ctx, d.InstanceID)
	log("read_after_release", after)
	if err != nil {
		t.Fatal(err)
	}
	if runErr == nil {
		t.Error("second process was allowed to read; driver did not enforce exclusive open")
	}
	if busy.Status != "busy" {
		t.Errorf("expected busy status, got %q", busy.Status)
	}
	if busy.USBControlAttempts != 0 {
		t.Error("second process attempted USB while holder was open")
	}
	if !sameValues(baseline.Fields, after.Fields) {
		t.Error("metadata differs after contention test")
	}
}

func sameValues(a, b []Field) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Name != b[i].Name || a[i].Value != b[i].Value {
			return false
		}
	}
	return true
}

func TestHardwareDisconnect(t *testing.T) {
	log := hardwareLog(t, "disconnect")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	d, path := hardwareTarget(t, ctx)
	s, err := openNative(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	t.Cleanup(func() {
		if !closed {
			_ = s.Close()
		}
	})
	api, err := s.APIVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	log("driver_api", api)
	fields, trace, err := NewReader(s).ReadAll(ctx)
	log("baseline", map[string]any{"fields": fields, "transfers": trace, "error": fmt.Sprint(err), "device": d})
	if err != nil {
		t.Fatal(err)
	}
	log("armed_unplug_now", map[string]any{"instance": d.InstanceID, "deadline_seconds": 300, "waiting": "PnP only; handle retained; no USB polling"})
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatal("physical unplug not observed:", ctx.Err())
		case <-ticker.C:
		}
		devices, err := (probe.Native{}).Enumerate(ctx)
		if err != nil {
			t.Fatal("PnP observation failed, not evidence of unplug:", err)
		}
		present := false
		for _, current := range devices {
			if strings.EqualFold(current.InstanceID, d.InstanceID) {
				present = true
			}
		}
		if !present {
			break
		}
	}
	log("pnp_device_absent", map[string]any{"instance": d.InstanceID})
	start := time.Now()
	readCtx, stop := context.WithTimeout(ctx, 5*time.Second)
	fields, trace, readErr := NewReader(s).ReadAll(readCtx)
	stop()
	log("stale_handle_read", map[string]any{"fields": fields, "transfers": trace, "error": fmt.Sprint(readErr), "elapsed_ms": time.Since(start).Milliseconds()})
	err = s.Close()
	closed = true
	log("stale_handle_closed", map[string]any{"error": fmt.Sprint(err)})
	if err != nil {
		t.Fatal(err)
	}
	missing, missingErr := hardwareCLI(t, ctx, d.InstanceID)
	log("new_process_while_absent", map[string]any{"report": missing, "process_error": fmt.Sprint(missingErr)})
	if readErr == nil {
		t.Error("stale handle unexpectedly returned metadata")
	}
	if len(trace) != 1 {
		t.Errorf("expected stop after first failing ticket, got %d attempts", len(trace))
	}
	if ErrorStatus(readErr) != "offline" {
		t.Errorf("disconnected handle should report offline, got %q: %v", ErrorStatus(readErr), readErr)
	}
	if missingErr == nil || missing.USBControlAttempts != 0 || missing.Status != "offline" {
		t.Error("missing device was not rejected before USB")
	}
	log("finished_keep_unplugged", nil)
}
