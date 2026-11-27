package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"lutmanager/internal/metadata"
	"lutmanager/internal/registry"
	"lutmanager/internal/upload"
	"time"
)

type desktopUploadPreview struct {
	Token   string `json:"token"`
	Profile string `json:"profile"`
	Alias   string `json:"alias"`
	File    string `json:"file"`
	Enabled bool   `json:"enabled"`
}
type preparedDesktopUpload struct {
	Preview desktopUploadPreview
	Task    nativeUploadTask
	Profile registry.Profile
}

func (s *DesktopService) uploadTarget(ctx context.Context, serial string) (registry.Device, error) {
	devices, err := s.store.List(ctx)
	if err != nil {
		return registry.Device{}, err
	}
	for _, d := range devices {
		if d.Serial == serial {
			return d, nil
		}
	}
	return registry.Device{}, errors.New("Nieznany konwerter")
}

// Read-only preparation; never starts the runner that can write. The UI displays
// this exact file and target before a separate, one-use confirmation call.
func (s *DesktopService) PrepareProfileUpload(name, serial string) (string, error) {
	if s.demo || s.checkUpload == nil {
		return "", errors.New("Przygotowanie zapisu sprzętowego jest niedostępne")
	}
	ctx, cancel := context.WithTimeout(s.ctx, 25*time.Second)
	defer cancel()
	if err := s.acquire(ctx); err != nil {
		return "", err
	}
	defer func() { <-s.gate }()
	s.mu.RLock()
	blocked := s.uploadBlocked[serial] || s.uploads[serial].Running
	s.mu.RUnlock()
	if blocked {
		return "", errors.New("Konwerter jest zajęty lub poprzednia sesja nie została zamknięta")
	}
	binding, err := s.store.Profile(ctx, name)
	if err != nil {
		return "", err
	}
	target, err := s.uploadTarget(ctx, serial)
	if err != nil {
		return "", err
	}
	entry, cube, err := s.lib.LoadCube(ctx, binding.Profile.LUTSHA256)
	if err != nil {
		return "", err
	}
	plan, err := upload.Prepare(ctx, cube, entry.SourceName)
	if err != nil {
		return "", err
	}
	task := nativeUploadTask{Version: 1, Serial: serial, Plan: plan.Snapshot()}
	r, err := s.checkUpload(ctx, task, 20*time.Second)
	if err != nil {
		return "", err
	}
	if err := validateNativePreflight(task, r); err != nil {
		return "", err
	}
	expected := upload.Expectation{Serial: serial, PackedSHA256: task.Plan.SHA256, ExpiresAt: time.Now().UTC().Add(2 * time.Minute)}
	for _, f := range r.Fields {
		if f.Name == "ReleaseVersion" {
			expected.Firmware = f.Value
		}
		if f.Name == "LutName" {
			expected.PreviousLUT = f.Value
		}
	}
	task.Expected = &expected
	var random [24]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	preview := desktopUploadPreview{Token: hex.EncodeToString(random[:]), Profile: binding.Profile.Name, Alias: target.Alias, File: entry.SourceName, Enabled: s.uploadEnabled}
	s.mu.Lock()
	for token, pending := range s.pendingUploads {
		if pending.Task.Serial == serial || !time.Now().Before(pending.Task.Expected.ExpiresAt) {
			delete(s.pendingUploads, token)
		}
	}
	s.pendingUploads[preview.Token] = preparedDesktopUpload{Preview: preview, Task: task, Profile: binding.Profile}
	s.mu.Unlock()
	return jsonResult(preview)
}

func (s *DesktopService) DiscardProfileUpload(token string) {
	s.mu.Lock()
	delete(s.pendingUploads, token)
	s.mu.Unlock()
}

func (s *DesktopService) ConfirmProfileUpload(token string, overwrite bool) error {
	if !overwrite {
		return errors.New("Brak potwierdzenia zastąpienia LUT-a")
	}
	if s.demo || !s.uploadEnabled || s.uploadNative == nil {
		return metadata.ErrPhysicalUploadLocked
	}
	s.mu.Lock()
	pending, exists := s.pendingUploads[token]
	delete(s.pendingUploads, token)
	s.mu.Unlock()
	if !exists {
		return errors.New("Potwierdzenie wygasło lub zostało już użyte; przygotuj zapis ponownie")
	}
	ctx, cancel := context.WithTimeout(s.ctx, 20*time.Second)
	defer cancel()
	if err := s.acquire(ctx); err != nil {
		return err
	}
	started := false
	defer func() {
		if !started {
			<-s.gate
		}
	}()
	binding, err := s.store.Profile(ctx, pending.Profile.Name)
	if err != nil {
		return err
	}
	if binding.Profile != pending.Profile {
		return errors.New("Profil zmienił się po przygotowaniu; wybierz go ponownie")
	}
	target, err := s.uploadTarget(ctx, pending.Task.Serial)
	if err != nil {
		return err
	}
	if target.Alias != pending.Preview.Alias {
		return errors.New("Nazwa celu zmieniła się; przygotuj zapis ponownie")
	}
	entry, cube, err := s.lib.LoadCube(ctx, binding.Profile.LUTSHA256)
	if err != nil {
		return err
	}
	plan, err := upload.Prepare(ctx, cube, entry.SourceName)
	if err != nil {
		return err
	}
	if plan.Info().Name != pending.Task.Plan.Name {
		return errors.New("Plik zmienił się po przygotowaniu")
	}
	if err := pending.Task.Expected.Validate(ctx, target.Serial, plan); err != nil {
		return err
	}
	s.mu.Lock()
	if s.uploadBlocked[target.Serial] || s.uploads[target.Serial].Running {
		s.mu.Unlock()
		return errors.New("Konwerter jest zajęty lub sesja USB wymaga sprawdzenia")
	}
	jobCtx, jobCancel := context.WithTimeout(s.ctx, 2*time.Minute)
	s.uploadCancels[target.Serial] = jobCancel
	s.uploads[target.Serial] = desktopUpload{Profile: pending.Profile.Name, Running: true, Progress: upload.Progress{State: "queued", Total: plan.Info().Bytes}}
	delete(s.reads, target.Serial)
	s.mu.Unlock()
	started = true
	go s.runProfileUpload(jobCtx, jobCancel, pending)
	return nil
}

func (s *DesktopService) runProfileUpload(ctx context.Context, cancel context.CancelFunc, pending preparedDesktopUpload) {
	defer cancel()
	defer func() { <-s.gate }()
	serial := pending.Task.Serial
	r, err := s.uploadNative(ctx, pending.Task, 2*time.Minute, func(p upload.Progress) {
		s.mu.Lock()
		job := s.uploads[serial]
		job.Progress = p
		s.uploads[serial] = job
		s.mu.Unlock()
	})
	result := r.Upload
	if result == nil {
		result = &upload.Result{Mode: "real", Serial: serial, Name: pending.Task.Plan.Name, State: r.Status, TotalBytes: 143748, HandleClosed: r.HandleClosed}
	}
	if !r.HandleClosed {
		s.mu.Lock()
		s.uploadBlocked[serial] = true
		s.mu.Unlock()
	}
	// Read the actual device state after the upload, even when only the name was
	// confirmed. Never replace it with the locally selected profile.
	if r.HandleClosed && (r.SettingWrites > 0 || result.NameConfirmed) {
		readCtx, done := context.WithTimeout(s.ctx, 20*time.Second)
		_, readErr := s.readDeviceLocked(readCtx, serial)
		done()
		if readErr != nil {
			err = errors.Join(err, readErr)
		}
	}
	s.record("Wgrywanie profilu: "+pending.Profile.Name, err)
	s.mu.Lock()
	if raw, e := json.Marshal(r); e == nil {
		fmt.Fprintf(s.log, "%s upload_result %s\n", time.Now().UTC().Format(time.RFC3339), raw)
	}
	job := s.uploads[serial]
	job.Running = false
	job.Result = result
	if err != nil {
		job.Error = err.Error()
	}
	job.Progress.State = result.State
	s.uploads[serial] = job
	delete(s.uploadCancels, serial)
	s.mu.Unlock()
}

func (s *DesktopService) CancelProfileUpload(serial string) {
	s.mu.RLock()
	cancel := s.uploadCancels[serial]
	s.mu.RUnlock()
	if cancel != nil {
		cancel()
	}
}

// Explicit user refresh includes metadata. Background monitoring remains an
// identity/status check and never calls preparation, confirmation or upload.
func (s *DesktopService) RefreshReadings() error {
	if err := s.Refresh(); err != nil {
		return err
	}
	s.mu.RLock()
	serials := []string{}
	for _, state := range s.states {
		if state.State == "online" {
			serials = append(serials, state.Device.Serial)
		}
	}
	s.mu.RUnlock()
	var failures error
	for _, serial := range serials {
		if _, err := s.ReadDevice(serial); err != nil {
			failures = errors.Join(failures, err)
		}
	}
	return failures
}
