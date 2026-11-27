package upload

import (
	"context"
	"encoding/binary"
	"errors"
	"lutmanager/internal/lut"
	"sync"
	"time"
)

// Simulator keeps synthetic state only in memory. It has no native handles,
// driver dependencies, filesystem writes or USB access.
type Simulator struct {
	mu    sync.Mutex
	names map[string]string
	delay time.Duration
}

func NewSimulator(delay time.Duration) *Simulator {
	return &Simulator{names: map[string]string{}, delay: delay}
}
func (s *Simulator) Name(serial string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.names[serial]
}
func (s *Simulator) Open(ctx context.Context, serial string) (Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &simulatedSession{sim: s, serial: serial}, nil
}

type simulatedSession struct {
	sim    *Simulator
	serial string
	ticket uint16
	field  string
	bytes  int
	closed bool
}

func (s *simulatedSession) Inspect(ctx context.Context) (Target, error) {
	return Target{VID: 0x1edb, PID: 0xbe89, Model: Model, Serial: s.serial, Firmware: "SIMULATION", DriverVerified: true, IdentityVerified: true, Simulated: true}, ctx.Err()
}
func (s *simulatedSession) Close() error { s.closed = true; return nil }
func (s *simulatedSession) Control(ctx context.Context, r Request) (Reply, error) {
	if s.closed {
		return Reply{}, errors.New("simulated session closed")
	}
	if err := ctx.Err(); err != nil {
		return Reply{}, err
	}
	if r.Index != 0 {
		return Reply{}, errors.New("unexpected index")
	}
	if r.Type == 0xc0 && r.Code == 10 && r.Value == 0 && r.Length == 2 && len(r.Payload) == 0 {
		s.ticket++
		s.field = ""
		b := make([]byte, 2)
		binary.LittleEndian.PutUint16(b, s.ticket)
		return Reply{Data: b, Transferred: 2}, nil
	}
	if r.Value != s.ticket || s.ticket == 0 {
		return Reply{}, errors.New("wrong simulated ticket")
	}
	if r.Type == 0x40 && r.Code == 11 && int(r.Length) == len(r.Payload) {
		field := string(r.Payload)
		if field != "LutData" && field != "LutName" {
			return Reply{}, errors.New("unsupported simulated field")
		}
		s.field = field
		if field == "LutData" {
			s.bytes = 0
		}
		return Reply{Transferred: len(r.Payload)}, nil
	}
	if r.Type == 0x40 && r.Code == 13 && len(r.Payload) > 0 && len(r.Payload) <= ChunkBytes && int(r.Length) == len(r.Payload) {
		if s.field == "LutData" {
			if s.bytes+len(r.Payload) > lut.PackedBytes {
				return Reply{}, errors.New("simulated LUT too large")
			}
			timer := time.NewTimer(s.sim.delay)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return Reply{}, ctx.Err()
			case <-timer.C:
			}
			s.bytes += len(r.Payload)
		} else if s.field == "LutName" && s.bytes == lut.PackedBytes && len(r.Payload) <= 63 {
			s.sim.mu.Lock()
			s.sim.names[s.serial] = string(r.Payload)
			s.sim.mu.Unlock()
		} else {
			return Reply{}, errors.New("simulated LUT is incomplete")
		}
		return Reply{Transferred: len(r.Payload)}, nil
	}
	if r.Type == 0xc0 && r.Code == 12 && r.Length == 255 && len(r.Payload) == 0 && s.field == "LutName" {
		b := append([]byte(s.sim.Name(s.serial)), 0)
		return Reply{Data: b, Transferred: len(b)}, nil
	}
	return Reply{}, errors.New("request outside simulated LUT protocol")
}
