//go:build windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"lutmanager/internal/metadata"
	"lutmanager/internal/probe"
	"lutmanager/internal/upload"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func nativeTaskFixture(t *testing.T) nativeUploadTask {
	t.Helper()
	s, id := simulationFixture(t)
	entry, cube, err := s.lib.LoadCube(s.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	p, err := upload.Prepare(s.ctx, cube, entry.SourceName)
	if err != nil {
		t.Fatal(err)
	}
	return nativeUploadTask{Version: 1, Serial: "TARGET", Plan: p.Snapshot()}
}
func fakeNativeReadiness(serial string, p upload.Plan) metadata.NativeUploadReport {
	id := `USB\VID_1EDB&PID_BE89&MI_00\MOCK`
	return metadata.NativeUploadReport{SchemaVersion: 1, Mode: "real", Operation: "preflight", Status: "preflight_passed_write_locked", Serial: serial, Plan: p.Info(), PackedSHA256: p.Snapshot().SHA256, DriverCountEvidence: upload.DriverBufferCount, PreflightPassed: true, HandleClosed: true, DriverHash: metadata.DriverSHA256, DriverAPI: []uint32{5, 0}, Device: &probe.Device{InstanceID: id, Description: upload.Model}, Identity: &metadata.Identity{USBSerial: serial, USBSerialStatus: "read_from_usb_descriptor"}, Selection: &metadata.SerialSelection{RequestedSerial: serial, Status: "selected_by_usb_serial", SelectedInstanceID: id, SnapshotChecked: true, Candidates: []metadata.SerialCandidate{{InstanceID: id, Serial: serial, Matched: true, HandleClosed: true}}}, Fields: []metadata.Field{{Name: "DeviceName", Status: "read_from_device", Value: "MOCK"}, {Name: "ReleaseVersion", Status: "read_from_device", Value: "MOCK"}, {Name: "LutName", Status: "read_from_device", Value: "mock.cube"}}}
}

type failIfRead struct{ t *testing.T }

func (r failIfRead) Read([]byte) (int, error) { r.t.Fatal("write mode read stdin"); return 0, io.EOF }
func TestNativeWorkerGateAndStrictTaskBeforeHardware(t *testing.T) {
	var out, stderr bytes.Buffer
	check := func(context.Context, string, upload.Plan) (metadata.NativeUploadReport, error) {
		t.Fatal("invalid task reached hardware")
		return metadata.NativeUploadReport{}, nil
	}
	if code := runNativeUploadWorker(context.Background(), []string{"--mode", "upload"}, failIfRead{t}, &out, &stderr, check); code != 5 {
		t.Fatal(code)
	}
	task := nativeTaskFixture(t)
	valid, _ := json.Marshal(task)
	badHash := task
	badHash.Plan.SHA256 = strings.Repeat("0", 64)
	hashData, _ := json.Marshal(badHash)
	for _, data := range [][]byte{[]byte(`{}`), append(append([]byte(nil), valid...), []byte(`{}`)...), hashData, bytes.Repeat([]byte(" "), maxNativeTaskBytes+1), []byte(`{"version":1,"serial":"TARGET","mode":"upload"}`)} {
		if code := runNativeUploadWorker(context.Background(), nil, bytes.NewReader(data), &out, &stderr, check); code != 2 {
			t.Fatal(code)
		}
	}
}

func TestNativeWorkerDeadlineAlsoInterruptsTaskInput(t *testing.T) {
	reader, writer := io.Pipe()
	defer writer.Close()
	var out, stderr bytes.Buffer
	start := time.Now()
	code := runNativeUploadWorker(context.Background(), []string{"--timeout", "20ms"}, reader, &out, &stderr, func(context.Context, string, upload.Plan) (metadata.NativeUploadReport, error) {
		t.Fatal("incomplete task reached USB")
		return metadata.NativeUploadReport{}, nil
	})
	if code != 3 || time.Since(start) > time.Second {
		t.Fatal(code, stderr.String())
	}
}
func TestNativePrepareCLIPreparesSnapshotAndRejectsMissingOrTrashedFiles(t *testing.T) {
	s, id := simulationFixture(t)
	root := filepath.Dir(s.store.Path())
	before, _ := os.ReadFile(s.store.Path())
	calls := 0
	runner := func(ctx context.Context, task nativeUploadTask, _ time.Duration) (metadata.NativeUploadReport, error) {
		calls++
		p, err := upload.FromSnapshot(ctx, task.Plan)
		if err != nil || task.Serial != "DEMO-12G-A" {
			t.Fatal(task.Serial, err)
		}
		return fakeNativeReadiness(task.Serial, p), nil
	}
	var out, stderr bytes.Buffer
	args := []string{"--profile", "Test SDR", "--config-dir", root}
	if code := runPrepareUpload(s.ctx, args, &out, &stderr, runner); code != 0 || calls != 1 {
		t.Fatal(code, stderr.String())
	}
	if err := s.TrashLUT(id); err != nil {
		t.Fatal(err)
	}
	if code := runPrepareUpload(s.ctx, args, &out, &stderr, runner); code != 1 || calls != 1 {
		t.Fatal("trash reached worker", code)
	}
	if code := runPrepareUpload(s.ctx, []string{"--profile", "missing", "--config-dir", root}, &out, &stderr, runner); code != 1 || calls != 1 {
		t.Fatal(code)
	}
	if code := runPrepareUpload(s.ctx, append(args, "--upload"), &out, &stderr, runner); code != 2 || calls != 1 {
		t.Fatal(code)
	}
	after, _ := os.ReadFile(s.store.Path())
	if !bytes.Equal(before, after) {
		t.Fatal("prepare changed config")
	}
}

// Child test process only. Production EXE contains none of this helper.
func TestNativeUploadWorkerProcessHelper(t *testing.T) {
	index := -1
	for i, arg := range os.Args {
		if arg == "--native-helper" {
			index = i
			break
		}
	}
	if index < 0 {
		return
	}
	mode := os.Args[index+1]
	if mode == "hang" {
		time.Sleep(10 * time.Second)
		os.Exit(0)
	}
	if mode == "oversize" {
		_, _ = io.WriteString(os.Stdout, strings.Repeat("x", maxNativeReportBytes+1))
		os.Exit(0)
	}
	check := func(_ context.Context, serial string, p upload.Plan) (metadata.NativeUploadReport, error) {
		r := fakeNativeReadiness(serial, p)
		switch mode {
		case "hash":
			r.PackedSHA256 = strings.Repeat("0", 64)
		case "write":
			r.SettingWrites = 1
		case "unclosed":
			r.HandleClosed = false
		case "serial":
			r.Identity.USBSerial = "OTHER"
		case "exit":
			return r, errors.New("MOCK error after happy report")
		}
		return r, nil
	}
	code := runNativeUploadWorker(context.Background(), nil, os.Stdin, os.Stdout, os.Stderr, check)
	if mode == "trailing" {
		fmt.Fprintln(os.Stdout, `{}`)
	}
	os.Exit(code)
}
func TestNativeWorkerProcessValidationLimitsAndDeadline(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	task := nativeTaskFixture(t)
	for _, mode := range []string{"ok", "hash", "write", "unclosed", "serial", "exit", "trailing", "oversize", "hang"} {
		t.Run(mode, func(t *testing.T) {
			timeout := 3 * time.Second
			if mode == "hang" {
				timeout = 150 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			r, err := nativeCheckCommand(ctx, self, []string{"-test.run=^TestNativeUploadWorkerProcessHelper$", "--", "--native-helper", mode}, task)
			if mode == "ok" {
				if err != nil || !r.PreflightPassed || r.WorkerPID == os.Getpid() {
					t.Fatal(r, err)
				}
			} else if err == nil {
				t.Fatal("invalid worker accepted", mode)
			}
			if mode == "hang" && (!errors.Is(err, context.DeadlineExceeded) || r.HandleClosed) {
				t.Fatal(r, err)
			}
		})
	}
}
