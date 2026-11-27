//go:build windows

package main

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"lutmanager/internal/metadata"
)

func TestDesktopOutputReadIsAutomaticWriteIsExplicitAndDoesNotPersist(t *testing.T) {
	s, _, _, _ := nativeDesktopFixture(t)
	state := metadata.OutputState{HDMI: true}
	reads, writes := 0, 0
	s.outputNative = func(_ context.Context, serial string, c *metadata.OutputChange) (metadata.OutputReport, error) {
		if c == nil {
			reads++
		} else {
			writes++
			if c.Expected != state {
				t.Fatal("wrong expected state")
			}
			if c.Output == "sdi" {
				state.SDI = c.Enabled
			} else {
				state.HDMI = c.Enabled
			}
		}
		copy := state
		return metadata.OutputReport{Report: metadata.Report{Fields: []metadata.Field{{Name: "ReleaseVersion", Value: "9.0.1"}, {Name: "LutName", Value: "original.cube"}}, Outputs: &copy}, Serial: serial, HandleClosed: true}, nil
	}
	before, _ := os.ReadFile(s.store.Path())
	s.readMissingMetadata(s.ctx)
	s.readMissingMetadata(s.ctx)
	if reads != 1 || writes != 0 {
		t.Fatal("automatic output write or repeated cached read")
	}
	// Reproduce an external client's Cancel restoring its old snapshot. The
	// next periodic read must replace our formerly successful cached flags.
	state.HDMI = false
	stale := s.reads["DEMO-12G-A"]
	stale.CapturedAt = time.Now().Add(-11 * time.Second)
	s.reads["DEMO-12G-A"] = stale
	s.readMissingMetadata(s.ctx)
	if reads != 2 || writes != 0 || s.reads["DEMO-12G-A"].Outputs.HDMI {
		t.Fatal("external change hidden by cached output state")
	}
	if err := s.SetOutputLUT("DEMO-12G-A", "sdi", true); err != nil {
		t.Fatal(err)
	}
	if s.reads["DEMO-12G-A"].Outputs.HDMI || !s.reads["DEMO-12G-A"].Outputs.SDI || writes != 1 {
		t.Fatal("wrong output changed")
	}
	after, _ := os.ReadFile(s.store.Path())
	if string(before) != string(after) {
		t.Fatal("hardware output state persisted to local config")
	}
	for _, serial := range []string{"DEMO-12G-B", "missing"} {
		if err := s.SetOutputLUT(serial, "hdmi", false); err == nil {
			t.Fatal("unavailable device accepted")
		}
	}
	if err := s.SetOutputLUT("DEMO-12G-A", "LutData", true); err == nil || writes != 1 {
		t.Fatal("unsafe output accepted")
	}
}

func TestDesktopOutputConflictDoesNotBlockLaterUSBOperations(t *testing.T) {
	s, _, _, _ := nativeDesktopFixture(t)
	s.reads["DEMO-12G-A"] = metadata.Report{Outputs: &metadata.OutputState{HDMI: true}}
	s.outputNative = func(context.Context, string, *metadata.OutputChange) (metadata.OutputReport, error) {
		return metadata.OutputReport{HandleClosed: true}, metadata.ErrOutputWriterConflict
	}
	if err := s.SetOutputLUT("DEMO-12G-A", "hdmi", false); !errors.Is(err, metadata.ErrOutputWriterConflict) {
		t.Fatal(err)
	}
	if s.uploadBlocked["DEMO-12G-A"] || s.reads["DEMO-12G-A"].Outputs != nil {
		t.Fatal("preflight conflict blocked USB session or kept stale state")
	}
}

func TestDesktopOutputFailureClearsStateAndBlocksUnclosedSession(t *testing.T) {
	s, _, _, _ := nativeDesktopFixture(t)
	s.reads["DEMO-12G-A"] = metadata.Report{Outputs: &metadata.OutputState{HDMI: true}}
	s.outputNative = func(context.Context, string, *metadata.OutputChange) (metadata.OutputReport, error) {
		return metadata.OutputReport{}, errors.New("missing worker result")
	}
	if err := s.SetOutputLUT("DEMO-12G-A", "hdmi", false); err == nil {
		t.Fatal("lost result accepted")
	}
	if !s.uploadBlocked["DEMO-12G-A"] || s.reads["DEMO-12G-A"].Outputs != nil {
		t.Fatal("unknown state retained")
	}
	if err := s.SetOutputLUT("DEMO-12G-A", "sdi", true); err == nil {
		t.Fatal("unclosed session reused")
	}
}

func TestDemoOutputsNeverUseUSBAndSurviveRead(t *testing.T) {
	s, _ := simulationFixture(t)
	if _, err := s.ReadDevice("DEMO-12G-A"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetOutputLUT("DEMO-12G-A", "hdmi", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadDevice("DEMO-12G-A"); err != nil {
		t.Fatal(err)
	}
	if s.reads["DEMO-12G-A"].Outputs.HDMI || s.reads["DEMO-12G-A"].Mode != "demo" {
		t.Fatal("demo state lost or presented as hardware")
	}
}
