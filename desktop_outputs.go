package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"lutmanager/internal/metadata"
)

// Only this explicit GUI action changes an output. Startup, reads, reconnects
// and LUT upload never call it or restore a locally remembered output choice.
func (s *DesktopService) SetOutputLUT(serial, output string, enabled bool) error {
	if output != "hdmi" && output != "sdi" {
		return errors.New("Nieznane wyjście LUT")
	}
	ctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
	defer cancel()
	if err := s.acquire(ctx); err != nil {
		return err
	}
	defer func() { <-s.gate }()
	devices, err := s.store.List(ctx)
	if err != nil {
		return err
	}
	registered := false
	for _, d := range devices {
		if d.Serial == serial {
			registered = true
		}
	}
	if !registered {
		return errors.New("Konwerter nie jest zapisany")
	}
	s.mu.RLock()
	online := false
	for _, st := range s.states {
		if st.Device.Serial == serial && st.State == "online" {
			online = true
		}
	}
	read, exists := s.reads[serial]
	blocked := s.uploadBlocked[serial] || s.uploads[serial].Running
	s.mu.RUnlock()
	if !online || blocked {
		return errors.New("Konwerter jest niedostępny lub zajęty")
	}
	if !exists || read.Outputs == nil {
		return errors.New("Najpierw odczytaj stan wyjść konwertera")
	}
	change := metadata.OutputChange{Output: output, Enabled: enabled, Expected: *read.Outputs, ExpiresAt: time.Now().UTC().Add(time.Minute)}
	for _, f := range read.Fields {
		if f.Name == "ReleaseVersion" {
			change.Firmware = f.Value
		}
	}
	var result metadata.OutputReport
	if s.demo {
		state := change.Expected
		if output == "hdmi" {
			state.HDMI = enabled
		} else {
			state.SDI = enabled
		}
		s.mu.Lock()
		s.demoOutputs[serial] = state
		s.mu.Unlock()
		read.Outputs = &state
		result.Report = read
	} else {
		if s.outputNative == nil {
			return errors.New("Brak obsługi przełączników wyjść")
		}
		result, err = s.outputNative(ctx, serial, &change)
		if err == nil && (result.Outputs == nil || !result.HandleClosed) {
			err = errors.New("Nie potwierdzono stanu wyjść po operacji")
		}
	}
	s.mu.Lock()
	delete(s.reads, serial)
	if err == nil {
		s.reads[serial] = result.Report
	}
	if !s.demo && err != nil && !result.HandleClosed {
		s.uploadBlocked[serial] = true
	}
	if raw, e := json.Marshal(result); e == nil {
		fmt.Fprintf(s.log, "%s output_result %s\n", time.Now().UTC().Format(time.RFC3339), raw)
	}
	s.mu.Unlock()
	s.record("LUT na wyjściu "+output, err)
	return err
}
