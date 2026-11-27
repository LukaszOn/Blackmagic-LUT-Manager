package main

import (
	"context"
	"errors"
	"lutmanager/internal/metadata"
	"lutmanager/internal/upload"
	"time"
)

type desktopUpload struct {
	Profile    string          `json:"profile"`
	Running    bool            `json:"running"`
	Simulation bool            `json:"simulation"`
	Progress   upload.Progress `json:"progress"`
	Result     *upload.Result  `json:"result,omitempty"`
	Error      string          `json:"error,omitempty"`
}

// There is deliberately no native upload entry point. Calls from GUI or IPC
// into a real service fail before touching a file, opening USB or using a runner.
func (s *DesktopService) StartSimulation(name, serial string) error {
	if !s.demo || s.uploader == nil || s.simulator == nil {
		return errors.New("Zapis na rzeczywistym konwerterze jest wyłączony. Symulacja jest dostępna tylko w demo")
	}
	ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
	defer cancel()
	binding, err := s.store.Profile(ctx, name)
	if err != nil {
		return err
	}
	devices, err := s.store.List(ctx)
	if err != nil {
		return err
	}
	found := false
	for _, d := range devices {
		if d.Serial == serial {
			found = true
		}
	}
	if !found {
		return errors.New("Nieznany konwerter demonstracyjny")
	}
	s.mu.RLock()
	online := false
	for _, state := range s.states {
		if state.Device.Serial == serial && state.State == "online" {
			online = true
		}
	}
	s.mu.RUnlock()
	if !online {
		return errors.New("Konwerter demonstracyjny jest offline; odśwież status")
	}
	entry, cube, err := s.lib.LoadCube(ctx, binding.Profile.LUTSHA256)
	if err != nil {
		return err
	}
	plan, err := upload.Prepare(ctx, cube, entry.SourceName)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.simulationCancels[serial] != nil {
		s.mu.Unlock()
		return errors.New("Dla tego konwertera trwa już symulacja")
	}
	jobCtx, jobCancel := context.WithCancel(s.ctx)
	s.simulationCancels[serial] = jobCancel
	s.uploads[serial] = desktopUpload{Profile: name, Simulation: true, Running: true, Progress: upload.Progress{State: "queued", Total: plan.Info().Bytes}}
	s.mu.Unlock()
	go func() {
		defer jobCancel()
		r, err := s.uploader.Run(jobCtx, serial, plan, upload.Options{}, func(p upload.Progress) {
			s.mu.Lock()
			job := s.uploads[serial]
			job.Progress = p
			s.uploads[serial] = job
			s.mu.Unlock()
		})
		// Record first so a completed snapshot includes the log entry as well.
		s.record("Symulacja wgrania profilu: "+name, err)
		s.mu.Lock()
		job := s.uploads[serial]
		job.Running = false
		job.Result = &r
		if err != nil {
			job.Error = err.Error()
			if r.ValueWriteAttempts > 0 {
				delete(s.reads, serial)
			}
		} else {
			s.reads[serial] = metadata.Report{Mode: "demo", Status: "demo", CapturedAt: time.Now().UTC(), Fields: []metadata.Field{{Name: "DeviceName", Value: "Konwerter demonstracyjny", Status: "demo"}, {Name: "ReleaseVersion", Value: "Symulacja", Status: "demo"}, {Name: "LutName", Value: plan.Info().Name, Status: "demo"}}}
		}
		s.uploads[serial] = job
		delete(s.simulationCancels, serial)
		s.mu.Unlock()
	}()
	return nil
}

func (s *DesktopService) CancelSimulation(serial string) error {
	if !s.demo {
		return errors.New("Symulacja jest dostępna tylko w demo")
	}
	s.mu.RLock()
	cancel := s.simulationCancels[serial]
	s.mu.RUnlock()
	if cancel != nil {
		cancel()
	}
	return nil
}
