package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"lutmanager/internal/metadata"
	"lutmanager/internal/upload"
	"os"
	"os/exec"
	"time"
)

const maxNativeTaskBytes = 256 << 10
const maxNativeReportBytes = 1 << 20

type nativeUploadTask struct {
	Version  int                 `json:"version"`
	Serial   string              `json:"serial"`
	Plan     upload.Snapshot     `json:"plan"`
	Expected *upload.Expectation `json:"expected,omitempty"`
}
type nativePreflightFunc func(context.Context, string, upload.Plan) (metadata.NativeUploadReport, error)
type nativeReadinessRunner func(context.Context, nativeUploadTask, time.Duration) (metadata.NativeUploadReport, error)
type nativeUploadFunc func(context.Context, string, upload.Plan, upload.Expectation, func(upload.Progress)) (metadata.NativeUploadReport, error)

func decodeNativeTask(ctx context.Context, input io.Reader) (nativeUploadTask, upload.Plan, error) {
	var task nativeUploadTask
	if err := ctx.Err(); err != nil {
		return task, upload.Plan{}, err
	}
	b, err := io.ReadAll(io.LimitReader(input, maxNativeTaskBytes+1))
	if err != nil {
		return task, upload.Plan{}, err
	}
	if len(b) > maxNativeTaskBytes {
		return task, upload.Plan{}, errors.New("Native worker job is too large")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&task); err != nil {
		return task, upload.Plan{}, err
	}
	if d.Decode(new(any)) != io.EOF {
		return task, upload.Plan{}, errors.New("Nadmiarowe dane zadania")
	}
	if task.Version != 1 || task.Serial == "" {
		return task, upload.Plan{}, errors.New("Invalid job version or serial number")
	}
	if err := (metadata.Selector{Serial: task.Serial}).Validate(); err != nil {
		return task, upload.Plan{}, err
	}
	p, err := upload.FromSnapshot(ctx, task.Plan)
	return task, p, err
}

func runNativeUploadWorker(parent context.Context, args []string, input io.Reader, out, stderr io.Writer, check nativePreflightFunc) int {
	return runNativeUploadWorkerModes(parent, args, input, out, stderr, check, nil, false)
}
func runNativeUploadWorkerModes(parent context.Context, args []string, input io.Reader, out, stderr io.Writer, check nativePreflightFunc, execute nativeUploadFunc, enabled bool) int {
	f := flag.NewFlagSet("internal native upload", flag.ContinueOnError)
	f.SetOutput(stderr)
	mode := f.String("mode", "preflight", "preflight only")
	timeout := f.Duration("timeout", 15*time.Second, "worker deadline")
	if f.Parse(args) != nil || f.NArg() != 0 || *timeout <= 0 || *timeout > 2*time.Minute {
		return 2
	}
	// Refuse write modes before reading stdin, decoding payloads or opening USB.
	if *mode == "upload" && (!enabled || execute == nil) {
		fmt.Fprintln(stderr, metadata.ErrPhysicalUploadLocked)
		return 5
	}
	if *mode != "preflight" && *mode != "upload" {
		return 2
	}
	ctx, cancel := context.WithTimeout(parent, *timeout)
	defer cancel()
	if closer, ok := input.(io.ReadCloser); ok {
		stop := context.AfterFunc(ctx, func() { _ = closer.Close() })
		defer stop()
	}
	task, plan, err := decodeNativeTask(ctx, input)
	if err != nil {
		fmt.Fprintln(stderr, err)
		if ctx.Err() != nil {
			return 3
		}
		return 2
	}
	if *mode == "upload" {
		if task.Expected == nil {
			fmt.Fprintln(stderr, "Missing confirmed target and test data")
			return 2
		}
		if err := task.Expected.Validate(ctx, task.Serial, plan); err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		encoder := json.NewEncoder(out)
		var streamErr error
		report, err := execute(ctx, task.Serial, plan, *task.Expected, func(p upload.Progress) {
			if streamErr != nil {
				return
			}
			streamErr = encoder.Encode(nativeUploadEvent{Type: "progress", Progress: &p})
			if streamErr != nil {
				cancel()
			}
		})
		report.WorkerPID = os.Getpid()
		if streamErr != nil {
			fmt.Fprintln(stderr, streamErr)
			return 1
		}
		if e := encoder.Encode(nativeUploadEvent{Type: "result", Report: &report}); e != nil {
			fmt.Fprintln(stderr, e)
			return 1
		}
		if err != nil {
			fmt.Fprintln(stderr, err)
			if report.Status == "unverified" {
				return 6
			}
			if ctx.Err() != nil {
				return 3
			}
			return 1
		}
		return 0
	}
	if task.Expected != nil {
		fmt.Fprintln(stderr, "Przygotowanie odczytowe nie przyjmuje potwierdzenia zapisu")
		return 2
	}
	r, err := check(ctx, task.Serial, plan)
	r.WorkerPID = os.Getpid()
	if err := json.NewEncoder(out).Encode(r); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		if ctx.Err() != nil {
			return 3
		}
		return 1
	}
	return 0
}

type cappedOutput struct {
	bytes.Buffer
	limit int
}

func (b *cappedOutput) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.Len() {
		return 0, errors.New("Worker output exceeded its size limit")
	}
	return b.Buffer.Write(p)
}

func nativeCheckProcess(ctx context.Context, task nativeUploadTask, timeout time.Duration) (metadata.NativeUploadReport, error) {
	self, err := os.Executable()
	if err != nil {
		return metadata.NativeUploadReport{}, err
	}
	return nativeCheckCommand(ctx, self, []string{"--internal-native-upload-worker", "--mode", "preflight", "--timeout", timeout.String()}, task)
}
func nativeCheckCommand(ctx context.Context, exe string, args []string, task nativeUploadTask) (metadata.NativeUploadReport, error) {
	var report metadata.NativeUploadReport
	data, err := json.Marshal(task)
	if err != nil {
		return report, err
	}
	if len(data) > maxNativeTaskBytes {
		return report, errors.New("Worker job is too large")
	}
	if _, _, err := decodeNativeTask(ctx, bytes.NewReader(data)); err != nil {
		return report, err
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	hideNativeWorker(cmd)
	cmd.Stdin = bytes.NewReader(data)
	stdout := &cappedOutput{limit: maxNativeReportBytes}
	stderr := &cappedOutput{limit: 64 << 10}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = time.Second
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return report, fmt.Errorf("Preparation was interrupted before handle closure was confirmed: %w", ctx.Err())
	}
	d := json.NewDecoder(bytes.NewReader(stdout.Bytes()))
	d.DisallowUnknownFields()
	if err := d.Decode(&report); err != nil {
		return report, fmt.Errorf("Incomplete worker report: %w; %s", err, stderr.String())
	}
	if d.Decode(new(any)) != io.EOF {
		return report, errors.New("Nadmiarowe dane raportu procesu")
	}
	if runErr != nil {
		return report, fmt.Errorf("Proces przygotowania: %w; %s", runErr, stderr.String())
	}
	if report.WorkerPID != cmd.Process.Pid {
		return report, errors.New("Raport nie pochodzi z oczekiwanego procesu roboczego")
	}
	if err := validateNativePreflight(task, report); err != nil {
		return report, err
	}
	return report, nil
}
func validateNativePreflight(task nativeUploadTask, r metadata.NativeUploadReport) error {
	if r.Plan.Size != 33 || r.Plan.Points != 35937 || r.Plan.Chunks != 36 || r.Plan.HardwareVerified || r.DriverCountEvidence != upload.DriverBufferCount {
		return errors.New("Could not confirm the transfer format or how transfers were counted")
	}
	if r.SchemaVersion != 1 || r.Mode != "real" || r.Operation != "preflight" || r.Status != "preflight_passed_write_locked" || r.Serial != task.Serial || r.PackedSHA256 != task.Plan.SHA256 || r.Plan.Name != task.Plan.Name || r.Plan.Bytes != 143748 || !r.PreflightPassed || !r.HandleClosed || r.WritesEnabled || r.SettingWrites != 0 || r.Upload != nil || r.Error != "" {
		return errors.New("The worker did not confirm read-only preparation for the selected LUT")
	}
	if r.Identity == nil || r.Identity.USBSerial != task.Serial || r.Identity.USBSerialStatus != "read_from_usb_descriptor" || r.Selection == nil || !r.Selection.SnapshotChecked || r.Selection.Status != "selected_by_usb_serial" || r.Selection.RequestedSerial != task.Serial || r.Selection.SelectedInstanceID == "" || r.Device == nil || r.Device.InstanceID != r.Selection.SelectedInstanceID || r.Device.Description != upload.Model || r.DriverHash != metadata.DriverSHA256 || len(r.DriverAPI) != 2 || r.DriverAPI[0] != 5 || r.DriverAPI[1] != 0 {
		return errors.New("The worker did not confirm device identity, driver or session closure")
	}
	matched := false
	for _, c := range r.Selection.Candidates {
		if !c.HandleClosed {
			return errors.New("The worker did not close all candidate devices")
		}
		if c.Matched && c.Serial == task.Serial && c.InstanceID == r.Device.InstanceID {
			matched = true
		}
	}
	if !matched {
		return errors.New("No device matched the confirmed serial number")
	}
	for _, name := range []string{"DeviceName", "ReleaseVersion", "LutName"} {
		found := false
		for _, f := range r.Fields {
			if f.Name == name && f.Status == "read_from_device" && (f.Value != "" || name == "LutName") {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("Niepotwierdzony odczyt %s", name)
		}
	}
	return nil
}
