// Package ipc implements bounded, versioned local desktop commands. No USB write command exists.
package ipc

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
)

const MaxResponse = 4 << 20

type Request struct {
	Version int    `json:"version"`
	Command string `json:"command"`
	Name    string `json:"name,omitempty"`
	Device  string `json:"device,omitempty"`
}
type Response struct {
	Version int             `json:"version"`
	Code    int             `json:"code"`
	Error   string          `json:"error,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
	PID     int             `json:"pid"`
}

func (r Request) Validate() error {
	if r.Version != 1 || len(r.Name) > 512 || len(r.Device) > 512 {
		return errors.New("invalid IPC version or argument size")
	}
	if r.Command != "simulate-profile" && r.Command != "cancel-simulation" && r.Device != "" {
		return errors.New("unexpected device")
	}
	switch r.Command {
	case "simulate-profile":
		if r.Name == "" || r.Device == "" {
			return errors.New("profile and device are required for simulation")
		}
	case "cancel-simulation":
		if r.Name != "" || r.Device == "" {
			return errors.New("device is required for simulation cancellation")
		}
	case "show", "settings", "profiles", "status", "refresh", "quit":
		if r.Name != "" {
			return errors.New("unexpected name")
		}
	case "read", "check-profile":
		if r.Name == "" {
			return errors.New("name is required")
		}
	default:
		return errors.New("unknown or disabled command; LUT upload is not available")
	}
	return nil
}
func writeFrame(w io.Writer, v any, limit uint32) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(data) > int(limit) {
		return errors.New("IPC response exceeds limit")
	}
	if err = binary.Write(w, binary.LittleEndian, uint32(len(data))); err != nil {
		return err
	}
	n, err := w.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	return err
}
func readFrame(r io.Reader, v any, limit uint32) error {
	var n uint32
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
		return err
	}
	if n == 0 || n > limit {
		return errors.New("invalid IPC frame length")
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(r, data); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("trailing IPC JSON")
	}
	return nil
}
