package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"lutmanager/internal/metadata"
	"lutmanager/internal/upload"
	"os"
	"os/exec"
	"time"
)

type nativeUploadEvent struct {
	Type     string                       `json:"type"`
	Progress *upload.Progress             `json:"progress,omitempty"`
	Report   *metadata.NativeUploadReport `json:"report,omitempty"`
}
type nativeUploadRunner func(context.Context, nativeUploadTask, time.Duration, func(upload.Progress)) (metadata.NativeUploadReport, error)
type uploadEventStream struct {
	buffer   []byte
	total    int
	final    *metadata.NativeUploadReport
	progress func(upload.Progress)
}

func (s *uploadEventStream) Write(data []byte) (int, error) {
	if s.total+len(data) > maxNativeReportBytes {
		return 0, errors.New("Worker progress exceeded its size limit")
	}
	s.total += len(data)
	s.buffer = append(s.buffer, data...)
	for {
		i := bytes.IndexByte(s.buffer, '\n')
		if i < 0 {
			break
		}
		line := s.buffer[:i]
		if len(line) > 256<<10 {
			return 0, errors.New("Progress frame is too large")
		}
		if s.final != nil {
			return 0, errors.New("Data arrived after the final worker report")
		}
		var event nativeUploadEvent
		decoder := json.NewDecoder(bytes.NewReader(line))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&event); err != nil {
			return 0, err
		}
		if decoder.Decode(new(any)) != io.EOF {
			return 0, errors.New("Nadmiarowe dane ramki")
		}
		switch event.Type {
		case "progress":
			p := event.Progress
			if p == nil || event.Report != nil || p.Percent < 0 || p.Percent > 100 || p.Sent < 0 || p.Sent > 143748 || p.Total != 143748 {
				return 0, errors.New("Invalid worker progress")
			}
			if s.progress != nil {
				s.progress(*p)
			}
		case "result":
			if event.Report == nil || event.Progress != nil {
				return 0, errors.New("Invalid final worker report")
			}
			s.final = event.Report
		default:
			return 0, errors.New("Nieznany typ zdarzenia")
		}
		s.buffer = s.buffer[i+1:]
	}
	if len(s.buffer) > 256<<10 {
		return 0, errors.New("Incomplete oversized frame")
	}
	return len(data), nil
}
func nativeUploadProcess(ctx context.Context, task nativeUploadTask, timeout time.Duration, progress func(upload.Progress)) (metadata.NativeUploadReport, error) {
	if !metadata.PhysicalUploadEnabled() {
		return metadata.NativeUploadReport{}, metadata.ErrPhysicalUploadLocked
	}
	self, err := os.Executable()
	if err != nil {
		return metadata.NativeUploadReport{}, err
	}
	return nativeUploadCommand(ctx, self, []string{"--internal-native-upload-worker", "--mode", "upload", "--timeout", timeout.String()}, task, progress)
}
func nativeUploadCommand(ctx context.Context, exe string, args []string, task nativeUploadTask, progress func(upload.Progress)) (metadata.NativeUploadReport, error) {
	if task.Expected == nil {
		return metadata.NativeUploadReport{}, errors.New("Missing confirmed test")
	}
	data, err := json.Marshal(task)
	if err != nil || len(data) > maxNativeTaskBytes {
		return metadata.NativeUploadReport{}, errors.New("Invalid job size")
	}
	_, plan, err := decodeNativeTask(ctx, bytes.NewReader(data))
	if err != nil {
		return metadata.NativeUploadReport{}, err
	}
	if err := task.Expected.Validate(ctx, task.Serial, plan); err != nil {
		return metadata.NativeUploadReport{}, err
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	hideNativeWorker(cmd)
	cmd.Stdin = bytes.NewReader(data)
	cmd.WaitDelay = time.Second
	stream := &uploadEventStream{progress: progress}
	stderr := &cappedOutput{limit: 64 << 10}
	cmd.Stdout = stream
	cmd.Stderr = stderr
	runErr := cmd.Run()
	// Losing the worker/result never means 'nothing was written'. No retry.
	uncertain := func(err error) (metadata.NativeUploadReport, error) {
		return metadata.NativeUploadReport{SchemaVersion: 1, Operation: "upload", Mode: "real", Status: "unverified", Serial: task.Serial, Plan: plan.Info(), PackedSHA256: task.Plan.SHA256, Error: err.Error()}, err
	}
	if ctx.Err() != nil {
		return uncertain(fmt.Errorf("The test was interrupted before the result and session closure were confirmed: %w", ctx.Err()))
	}
	if stream.final == nil || len(bytes.TrimSpace(stream.buffer)) != 0 {
		return uncertain(fmt.Errorf("Incomplete worker result: %v; %s", runErr, stderr.String()))
	}
	r := *stream.final
	if cmd.Process == nil || r.WorkerPID != cmd.Process.Pid || r.SchemaVersion != 1 || r.Mode != "real" || r.Operation != "upload" || r.Serial != task.Serial || r.PackedSHA256 != task.Plan.SHA256 || r.Plan != plan.Info() || r.SettingWrites < 0 || r.SettingWrites > 37 {
		return uncertain(errors.New("Raport nie pasuje do potwierdzonego testu"))
	}
	if r.Upload != nil && (r.Upload.Serial != task.Serial || r.Upload.Name != plan.Info().Name || r.Upload.HardwareVerified || r.Upload.TotalBytes != 143748) {
		return uncertain(errors.New("Niepoprawny wynik transferu"))
	}
	if r.SettingWrites > 0 && r.Upload == nil {
		return uncertain(errors.New("Missing details of a possible write"))
	}
	if r.Status == "name_confirmed" {
		if err := validateCompletedNativeUpload(r); err != nil {
			return uncertain(err)
		}
	}
	if r.Status == "unverified" {
		return r, fmt.Errorf("Check the image after the LUT upload: %s", r.Error)
	}
	if runErr != nil {
		return r, fmt.Errorf("Proces testu: %w; %s", runErr, stderr.String())
	}
	if r.Status != "name_confirmed" {
		return uncertain(errors.New("Nieznany wynik testu zapisu"))
	}
	return r, nil
}

func validateCompletedNativeUpload(r metadata.NativeUploadReport) error {
	u := r.Upload
	if !r.WritesEnabled || !r.HandleClosed || r.SettingWrites != 37 || u == nil || u.Mode != "real" || !u.HandleClosed || !u.NameConfirmed || u.State != "name_confirmed" || u.HardwareVerified || u.ControlAttempts != 44 || u.ValueWriteAttempts != 37 || u.BytesAcknowledged != 143748 || r.Error != "" || u.Error != "" {
		return errors.New("The write sequence was incomplete or its completion was not confirmed")
	}
	if u.CountEvidence == upload.DriverBufferCount {
		if u.BytesSent != 0 {
			return errors.New("The buffer size does not confirm the number of USB bytes transferred")
		}
	} else if u.CountEvidence != "exact" || u.BytesSent != 143748 {
		return errors.New("Invalid transfer length confirmation")
	}
	return nil
}
