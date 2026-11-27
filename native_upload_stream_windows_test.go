//go:build windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"lutmanager/internal/metadata"
	"lutmanager/internal/upload"
	"os"
	"strings"
	"testing"
	"time"
)

func expectedTask(t *testing.T) nativeUploadTask {
	t.Helper()
	task := nativeTaskFixture(t)
	task.Expected = &upload.Expectation{Serial: task.Serial, PackedSHA256: task.Plan.SHA256, Firmware: "MOCK", PreviousLUT: "old.cube", ExpiresAt: time.Now().Add(time.Minute)}
	return task
}
func TestWriteWorkerModesBindExpectedStateAndStreamProgress(t *testing.T) {
	task := expectedTask(t)
	input, _ := json.Marshal(task)
	var out, stderr bytes.Buffer
	calls := 0
	execute := func(ctx context.Context, serial string, p upload.Plan, e upload.Expectation, progress func(upload.Progress)) (metadata.NativeUploadReport, error) {
		calls++
		if err := e.Validate(ctx, serial, p); err != nil {
			t.Fatal(err)
		}
		progress(upload.Progress{State: "uploading", Sent: 4096, Total: 143748, Percent: 2})
		r := fakeNativeReadiness(serial, p)
		r.Operation = "upload"
		r.Status = "unverified"
		r.SettingWrites = 37
		r.Error = "MOCK failure after transfer"
		r.Upload = &upload.Result{Mode: "real", Serial: serial, Name: p.Info().Name, State: "unverified", TotalBytes: 143748, BytesAcknowledged: 143748, NameConfirmed: true, HandleClosed: true, CountEvidence: upload.DriverBufferCount}
		return r, errors.New(r.Error)
	}
	code := runNativeUploadWorkerModes(context.Background(), []string{"--mode", "upload"}, bytes.NewReader(input), &out, &stderr, nil, execute, true)
	if code != 6 || calls != 1 {
		t.Fatal(code, stderr.String())
	}
	stream := &uploadEventStream{}
	if _, err := stream.Write(out.Bytes()); err != nil || stream.final == nil || stream.final.Status != "unverified" {
		t.Fatal(err, out.String())
	}
	out.Reset()
	if code := runNativeUploadWorkerModes(context.Background(), []string{"--mode", "upload"}, failIfRead{t}, &out, &stderr, nil, execute, false); code != 5 || calls != 1 {
		t.Fatal(code)
	}
	task.Expected.Serial = "OTHER"
	input, _ = json.Marshal(task)
	if code := runNativeUploadWorkerModes(context.Background(), []string{"--mode", "upload"}, bytes.NewReader(input), &out, &stderr, nil, execute, true); code != 2 || calls != 1 {
		t.Fatal(code)
	}
}
func TestUploadEventStreamSplitInvalidFramesAndDuplicateResult(t *testing.T) {
	progress := nativeUploadEvent{Type: "progress", Progress: &upload.Progress{State: "uploading", Sent: 8192, Total: 143748, Percent: 5}}
	data, _ := json.Marshal(progress)
	data = append(data, '\n')
	updates := 0
	stream := &uploadEventStream{progress: func(upload.Progress) { updates++ }}
	for _, b := range data {
		if _, err := stream.Write([]byte{b}); err != nil {
			t.Fatal(err)
		}
	}
	if updates != 1 {
		t.Fatal(updates)
	}
	for _, bad := range []string{`{"type":"progress","progress":{"percent":999,"total":143748}}`, `{"type":"unknown"}`, `{"type":"result"}`} {
		s := &uploadEventStream{}
		if _, err := s.Write([]byte(bad + "\n")); err == nil {
			t.Fatal(bad)
		}
	}
	s := &uploadEventStream{}
	final, _ := json.Marshal(nativeUploadEvent{Type: "result", Report: &metadata.NativeUploadReport{}})
	if _, err := s.Write(append(final, '\n')); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write(append(final, '\n')); err == nil {
		t.Fatal("duplicate final accepted")
	}
	if _, err := (&uploadEventStream{}).Write([]byte(strings.Repeat("x", maxNativeReportBytes+1))); err == nil {
		t.Fatal("unbounded stream")
	}
}

func TestWriteStreamProcessHelper(t *testing.T) {
	index := -1
	for i, arg := range os.Args {
		if arg == "--write-stream-helper" {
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
	execute := func(_ context.Context, serial string, p upload.Plan, _ upload.Expectation, progress func(upload.Progress)) (metadata.NativeUploadReport, error) {
		progress(upload.Progress{State: "uploading", Sent: 4096, Total: 143748, Percent: 2})
		r := fakeNativeReadiness(serial, p)
		r.Operation = "upload"
		r.Status = "unverified"
		r.SettingWrites = 37
		r.Error = "MOCK unknown transfer length"
		r.Upload = &upload.Result{Mode: "real", Serial: serial, Name: p.Info().Name, State: "unverified", TotalBytes: 143748, BytesAcknowledged: 143748, CountEvidence: upload.DriverBufferCount, NameConfirmed: true, HandleClosed: true}
		if mode == "completed" {
			r.Status, r.Error, r.WritesEnabled = "name_confirmed", "", true
			r.Upload.State, r.Upload.ControlAttempts, r.Upload.ValueWriteAttempts = "name_confirmed", 44, 37
			return r, nil
		}
		if mode == "wrong-hash" {
			r.PackedSHA256 = "wrong"
		}
		return r, errors.New(r.Error)
	}
	code := runNativeUploadWorkerModes(context.Background(), []string{"--mode", "upload"}, os.Stdin, os.Stdout, os.Stderr, nil, execute, true)
	if mode == "trailing" {
		_, _ = os.Stdout.WriteString("{}\n")
	}
	os.Exit(code)
}

func TestWriteStreamCompletedProtocolKeepsUSBLengthUnknown(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	r, err := nativeUploadCommand(ctx, self, []string{"-test.run=^TestWriteStreamProcessHelper$", "--", "--write-stream-helper", "completed"}, expectedTask(t), nil)
	if err != nil || r.Status != "name_confirmed" || r.Upload.BytesSent != 0 || r.Upload.CountEvidence != upload.DriverBufferCount || r.Upload.HardwareVerified {
		t.Fatal(r, err)
	}
}

func TestCompletionRequiresAllEvidenceAndNeverClaimsImage(t *testing.T) {
	for _, kind := range []string{"missing-write", "missing-control", "missing-data", "missing-close", "missing-authorization", "invented-usb-count", "image-claim", "wrong-state"} {
		t.Run(kind, func(t *testing.T) {
			r := metadata.NativeUploadReport{WritesEnabled: true, HandleClosed: true, SettingWrites: 37, Upload: &upload.Result{Mode: "real", State: "name_confirmed", NameConfirmed: true, HandleClosed: true, ControlAttempts: 44, ValueWriteAttempts: 37, BytesAcknowledged: 143748, CountEvidence: upload.DriverBufferCount}}
			if err := validateCompletedNativeUpload(r); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "missing-write":
				r.SettingWrites--
			case "missing-control":
				r.Upload.ControlAttempts--
			case "missing-data":
				r.Upload.BytesAcknowledged--
			case "missing-close":
				r.HandleClosed = false
			case "missing-authorization":
				r.WritesEnabled = false
			case "invented-usb-count":
				r.Upload.BytesSent = 143748
			case "image-claim":
				r.Upload.HardwareVerified = true
			case "wrong-state":
				r.Upload.State = "unverified"
			}
			if err := validateCompletedNativeUpload(r); err == nil {
				t.Fatal("incomplete result accepted")
			}
		})
	}
}
func TestWriteStreamProcessReportsUnknownLengthAndMissingResult(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	task := expectedTask(t)
	for _, mode := range []string{"ok", "wrong-hash", "trailing", "hang"} {
		t.Run(mode, func(t *testing.T) {
			duration := 3 * time.Second
			if mode == "hang" {
				duration = 150 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(context.Background(), duration)
			defer cancel()
			updates := 0
			r, err := nativeUploadCommand(ctx, self, []string{"-test.run=^TestWriteStreamProcessHelper$", "--", "--write-stream-helper", mode}, task, func(upload.Progress) { updates++ })
			if err == nil || r.Status != "unverified" || r.Upload != nil && r.Upload.HardwareVerified {
				t.Fatal(r, err)
			}
			if mode == "ok" && (updates != 1 || !r.HandleClosed || r.Upload == nil || r.Upload.BytesSent != 0 || r.Upload.BytesAcknowledged != 143748) {
				t.Fatal(r, err)
			}
			if mode == "hang" && (!errors.Is(err, context.DeadlineExceeded) || r.HandleClosed) {
				t.Fatal(r, err)
			}
		})
	}
}
