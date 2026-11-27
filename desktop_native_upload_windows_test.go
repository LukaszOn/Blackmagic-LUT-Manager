//go:build windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"lutmanager/internal/metadata"
	"lutmanager/internal/upload"
	"os"
	"testing"
	"time"
)

func nativeDesktopFixture(t *testing.T) (*DesktopService, string, *int, *int) {
	t.Helper()
	s, id := simulationFixture(t)
	s.demo = false
	checks, reads := 0, 0
	s.checkUpload = func(_ context.Context, task nativeUploadTask, _ time.Duration) (metadata.NativeUploadReport, error) {
		checks++
		p, err := upload.FromSnapshot(s.ctx, task.Plan)
		if err != nil {
			t.Fatal(err)
		}
		return fakeNativeReadiness(task.Serial, p), nil
	}
	s.uploadEnabled = true // Mock runner only. Does not change the native build gate.
	s.diagnostic = func(_ context.Context, _ []string, out, stderr io.Writer, identity bool) int {
		if identity {
			t.Fatal("unexpected identity call")
		}
		reads++
		_ = json.NewEncoder(out).Encode(metadata.Report{Mode: "real", ReadOnly: true, Status: "metadata_read_from_device", Fields: []metadata.Field{{Name: "LutName", Status: "read_from_device", Value: "actual-device.cube"}}})
		return 0
	}
	return s, id, &checks, &reads
}
func previewForTest(t *testing.T, s *DesktopService) desktopUploadPreview {
	t.Helper()
	raw, err := s.PrepareProfileUpload("Test SDR", "DEMO-12G-A")
	if err != nil {
		t.Fatal(err)
	}
	var p desktopUploadPreview
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAutomaticMetadataReadsNeverUploadAndBackOffFailures(t *testing.T) {
	s, _, checks, reads := nativeDesktopFixture(t)
	s.uploadNative = func(context.Context, nativeUploadTask, time.Duration, func(upload.Progress)) (metadata.NativeUploadReport, error) {
		t.Fatal("automatic upload")
		return metadata.NativeUploadReport{}, nil
	}
	s.readMissingMetadata(s.ctx)
	s.readMissingMetadata(s.ctx)
	if *reads != 1 || *checks != 0 {
		t.Fatal("cached metadata polled again or upload prepared")
	}
	delete(s.reads, "DEMO-12G-A")
	failures := 0
	s.diagnostic = func(context.Context, []string, io.Writer, io.Writer, bool) int { failures++; return 1 }
	s.readMissingMetadata(s.ctx)
	s.readMissingMetadata(s.ctx)
	if failures != 1 {
		t.Fatal("failed metadata did not back off", failures)
	}
	s.metadataRetryAt["DEMO-12G-A"] = time.Now().Add(-time.Second)
	s.readMissingMetadata(s.ctx)
	if failures != 2 {
		t.Fatal("metadata retry never resumed")
	}
	s.uploadBlocked["DEMO-12G-A"] = true
	s.metadataRetryAt["DEMO-12G-A"] = time.Time{}
	s.readMissingMetadata(s.ctx)
	if failures != 2 {
		t.Fatal("unsafe session was retried")
	}
}
func TestDesktopUploadRequiresOneUseConfirmationAndReadsActualState(t *testing.T) {
	s, _, checks, reads := nativeDesktopFixture(t)
	before, _ := os.ReadFile(s.store.Path())
	writes := 0
	s.uploadNative = func(ctx context.Context, task nativeUploadTask, _ time.Duration, progress func(upload.Progress)) (metadata.NativeUploadReport, error) {
		writes++
		p, err := upload.FromSnapshot(ctx, task.Plan)
		if err != nil || task.Expected.Validate(ctx, task.Serial, p) != nil {
			t.Fatal(err)
		}
		progress(upload.Progress{State: "uploading", Sent: 4096, Total: 143748, Percent: 2})
		return metadata.NativeUploadReport{Status: "name_confirmed", HandleClosed: true, SettingWrites: 37, Upload: &upload.Result{Mode: "real", State: "name_confirmed", Name: p.Info().Name, NameConfirmed: true, HandleClosed: true, TotalBytes: 143748, BytesAcknowledged: 143748, CountEvidence: upload.DriverBufferCount}}, nil
	}
	p := previewForTest(t, s)
	if writes != 0 || *checks != 1 || p.File != "identity.cube" || p.Alias != "Monitor referencyjny" {
		t.Fatal(p, writes, *checks)
	}
	if err := s.ConfirmProfileUpload(p.Token, false); err == nil || writes != 0 {
		t.Fatal("missing confirmation accepted")
	}
	s.DiscardProfileUpload(p.Token)
	if err := s.ConfirmProfileUpload(p.Token, true); err == nil || writes != 0 {
		t.Fatal("discarded confirmation accepted")
	}
	p = previewForTest(t, s)
	if err := s.ConfirmProfileUpload(p.Token, true); err != nil {
		t.Fatal(err)
	}
	job := awaitJob(t, s, func(j desktopUpload) bool { return !j.Running })
	if writes != 1 || *reads != 1 || job.Result == nil || !job.Result.NameConfirmed || job.Result.HardwareVerified || job.Result.State != "name_confirmed" || job.Error != "" {
		t.Fatal(job, writes, *reads)
	}
	if s.reads["DEMO-12G-A"].Fields[0].Value != "actual-device.cube" {
		t.Fatal("selected profile substituted for actual readback")
	}
	if err := s.ConfirmProfileUpload(p.Token, true); err == nil || writes != 1 {
		t.Fatal("confirmation replayed")
	}
	after, _ := os.ReadFile(s.store.Path())
	if !bytes.Equal(before, after) {
		t.Fatal("upload mutated local profiles")
	}
}
func TestDesktopUploadRejectsChangedProfileExpiredTrashAndDisabled(t *testing.T) {
	for _, kind := range []string{"profile", "expired", "trash", "disabled"} {
		t.Run(kind, func(t *testing.T) {
			s, id, _, _ := nativeDesktopFixture(t)
			s.uploadNative = func(context.Context, nativeUploadTask, time.Duration, func(upload.Progress)) (metadata.NativeUploadReport, error) {
				t.Fatal("invalid confirmation reached upload")
				return metadata.NativeUploadReport{}, nil
			}
			p := previewForTest(t, s)
			switch kind {
			case "profile":
				b, _ := s.store.Profile(s.ctx, "Test SDR")
				if err := s.UpdateProfile("Test SDR", b.Profile.UpdatedAt.Format(time.RFC3339Nano), "Changed", "HDR", "Monitor referencyjny", id); err != nil {
					t.Fatal(err)
				}
			case "expired":
				s.mu.Lock()
				pending := s.pendingUploads[p.Token]
				pending.Task.Expected.ExpiresAt = time.Now().Add(-time.Second)
				s.pendingUploads[p.Token] = pending
				s.mu.Unlock()
			case "trash":
				if err := s.TrashLUT(id); err != nil {
					t.Fatal(err)
				}
			case "disabled":
				s.uploadEnabled = false
			}
			if err := s.ConfirmProfileUpload(p.Token, true); err == nil {
				t.Fatal("stale or disabled operation accepted")
			}
		})
	}
}
func TestDesktopUploadMissingCloseBlocksFurtherUSBWithoutRetry(t *testing.T) {
	s, _, checks, reads := nativeDesktopFixture(t)
	writes := 0
	s.uploadNative = func(context.Context, nativeUploadTask, time.Duration, func(upload.Progress)) (metadata.NativeUploadReport, error) {
		writes++
		return metadata.NativeUploadReport{Status: "unverified"}, context.DeadlineExceeded
	}
	p := previewForTest(t, s)
	if err := s.ConfirmProfileUpload(p.Token, true); err != nil {
		t.Fatal(err)
	}
	awaitJob(t, s, func(j desktopUpload) bool { return !j.Running })
	if !s.uploadBlocked["DEMO-12G-A"] || writes != 1 || *reads != 0 {
		t.Fatal("lost session was reused")
	}
	if _, err := s.PrepareProfileUpload("Test SDR", "DEMO-12G-A"); err == nil || *checks != 1 {
		t.Fatal("blocked device prepared again")
	}
	if _, err := s.ReadDevice("DEMO-12G-A"); err == nil || *reads != 0 {
		t.Fatal("blocked device read")
	}
}
