package metadata

import (
	"context"
	"errors"
	"testing"
	"time"
)

type outputSessionFake struct {
	deviceSession
	packets  *outputPackets
	field    string
	firmware string
}

func (s *outputSessionFake) Control(ctx context.Context, r Request) ([]byte, error) {
	b, err := s.deviceSession.Control(ctx, r)
	if err != nil {
		return b, err
	}
	if r.Code == 2 || r.Code == 11 {
		s.field = string(r.Payload)
	}
	if r.Type == 0xa1 && r.Code == 3 && s.field == "ReleaseVersion" {
		return []byte(s.firmware + "\x00"), nil
	}
	return b, nil
}
func (s *outputSessionFake) outputPacket(ctx context.Context, b []byte) (uint32, error) {
	return s.packets.call(ctx, b)
}

type outputBackendFake struct {
	*selectionBackendFake
	packets  *outputPackets
	firmware string
}

func (b outputBackendFake) Open(ctx context.Context, path string) (deviceSession, error) {
	s, e := b.selectionBackendFake.Open(ctx, path)
	return &outputSessionFake{deviceSession: s, packets: b.packets, firmware: b.firmware}, e
}

func TestOutputDeviceSelectionGuardsAndClose(t *testing.T) {
	for _, kind := range []string{"ok", "duplicate", "identity-change", "firmware", "close", "wrong-port-device"} {
		t.Run(kind, func(t *testing.T) {
			base, _, sessions := selectionFixture("TARGET")
			p, calls, _ := outputFixture(OutputState{HDMI: true}, 0)
			firmware := "9.0.1"
			switch kind {
			case "duplicate":
				base, _, sessions = selectionFixture("TARGET", "TARGET")
			case "identity-change":
				sessions[0].afterScanSerial = "OTHER"
			case "firmware":
				firmware = "unknown"
			case "close":
				sessions[0].closeError = errors.New("close failed")
			case "wrong-port-device":
				sessions[0].serial = "OTHER"
			}
			change := &OutputChange{Output: "sdi", Enabled: true, Expected: OutputState{HDMI: true}, Firmware: "9.0.1", ExpiresAt: time.Now().Add(time.Minute)}
			r, err := runOutputs(context.Background(), "TARGET", change, outputBackendFake{base, p, firmware})
			if kind == "ok" {
				if err != nil || r.Outputs == nil || !r.Outputs.SDI || !r.HandleClosed || r.SettingWrites != 1 || r.Status != "outputs_confirmed" {
					t.Fatal(r, err)
				}
			} else if err == nil || r.Outputs != nil {
				t.Fatal("unsafe success", kind, r)
			}
			if kind != "ok" && kind != "close" && *calls != 0 {
				t.Fatal("failed preflight reached output transport", kind, *calls)
			}
			if kind == "close" && r.Status != "unverified" {
				t.Fatal("failed close marked successful")
			}
			for _, s := range sessions {
				if s.opens > 0 && s.closes != 1 {
					t.Fatal("handle not closed once", s)
				}
			}
		})
	}
}
