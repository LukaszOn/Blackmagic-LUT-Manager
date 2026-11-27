// Package metadata implements only the three explicitly allowed metadata reads.
// Protocol facts: Martijn Braam/OpenAtem PyATEM LabelProtoConverter; see
// docs/protocol-notes.md. This is an independent implementation, not copied code.
package metadata

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"time"
	"unicode/utf8"
)

type Request struct {
	Type    byte
	Code    byte
	Value   uint16
	Length  uint16
	Payload []byte
}

// Control is deliberately guarded by validateRequest even in the native adapter.
// There is no settings-write, reset, configuration or upload operation.
type Transport interface {
	Control(context.Context, Request) ([]byte, error)
}

type Field struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Value  string `json:"value"`
	RawHex string `json:"raw_hex,omitempty"`
	Error  string `json:"error,omitempty"`
}

type Transfer struct {
	At             time.Time `json:"at"`
	Field          string    `json:"field"`
	Operation      string    `json:"operation"`
	RequestType    string    `json:"request_type"`
	Request        byte      `json:"request"`
	Ticket         uint16    `json:"ticket"`
	RequestedBytes uint16    `json:"requested_bytes"`
	PayloadHex     string    `json:"payload_hex,omitempty"`
	ResponseHex    string    `json:"response_hex,omitempty"`
	ElapsedMS      int64     `json:"elapsed_ms"`
	Error          string    `json:"error,omitempty"`
	ErrorCode      uint32    `json:"error_code,omitempty"`
	ErrorStatus    string    `json:"error_status,omitempty"`
}

type Reader struct {
	transport Transport
	gate      chan struct{}
}

func NewReader(t Transport) *Reader {
	return &Reader{transport: t, gate: make(chan struct{}, 1)}
}

// ReadAll serializes whole ticket/selector/value transactions. Native handles
// additionally hold a filesystem lock across cooperating local processes.
// A failed operation stops this session immediately; never retry automatically.
func (r *Reader) ReadAll(ctx context.Context) ([]Field, []Transfer, error) {
	fields := []Field{{Name: "DeviceName", Status: "not_attempted"}, {Name: "ReleaseVersion", Status: "not_attempted"}, {Name: "LutName", Status: "not_attempted"}}
	trace := []Transfer{}
	select {
	case r.gate <- struct{}{}:
		defer func() { <-r.gate }()
	case <-ctx.Done():
		return fields, trace, ctx.Err()
	}
	for i := range fields {
		f := &fields[i]
		in, out, ticketCode := byte(0xa1), byte(0x21), byte(1)
		if f.Name == "LutName" {
			in, out, ticketCode = 0xc0, 0x40, 10
		}
		call := func(op string, req Request) ([]byte, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if err := validateRequest(req); err != nil {
				return nil, err
			}
			start := time.Now()
			data, err := r.transport.Control(ctx, req)
			t := Transfer{At: start.UTC(), Field: f.Name, Operation: op, RequestType: fmt.Sprintf("0x%02X", req.Type), Request: req.Code, Ticket: req.Value, RequestedBytes: req.Length, PayloadHex: hex.EncodeToString(req.Payload), ResponseHex: hex.EncodeToString(data), ElapsedMS: time.Since(start).Milliseconds()}
			if err != nil {
				t.Error = err.Error()
				t.ErrorCode = errorCode(err)
				t.ErrorStatus = ErrorStatus(err)
			}
			trace = append(trace, t)
			return data, err
		}
		read := func() error {
			data, err := call("ticket", Request{Type: in, Code: ticketCode, Length: 2})
			if err != nil {
				return err
			}
			if len(data) != 2 {
				return fmt.Errorf("ticket: expected 2 bytes, got %d", len(data))
			}
			ticket := binary.LittleEndian.Uint16(data)
			_, err = call("select_field_for_read", Request{Type: out, Code: ticketCode + 1, Value: ticket, Length: uint16(len(f.Name)), Payload: []byte(f.Name)})
			if err != nil {
				return err
			}
			data, err = call("read_value", Request{Type: in, Code: ticketCode + 2, Value: ticket, Length: 255})
			if err != nil {
				return err
			}
			f.RawHex = hex.EncodeToString(data)
			value, err := decodeValue(data)
			if err != nil {
				return err
			}
			if value == "" && f.Name != "LutName" {
				return fmt.Errorf("empty identity or firmware response; cannot confirm metadata")
			}
			f.Value = value
			f.Status = "read_from_device"
			return nil
		}
		if err := read(); err != nil {
			f.Status = "error"
			f.Error = err.Error()
			return fields, trace, fmt.Errorf("%s: %w", f.Name, err)
		}
	}
	return fields, trace, nil
}

func decodeValue(data []byte) (string, error) {
	if len(data) == 0 || len(data) > 255 {
		return "", fmt.Errorf("invalid value response length %d", len(data))
	}
	if end := bytes.IndexByte(data, 0); end >= 0 {
		data = data[:end]
	} else if len(data) == 255 {
		return "", fmt.Errorf("value fills buffer without terminator; possible truncation")
	}
	if !utf8.Valid(data) {
		return "", fmt.Errorf("value is not valid UTF-8")
	}
	for _, c := range string(data) {
		if c < 32 || c == 127 {
			return "", fmt.Errorf("unexpected control character in value")
		}
	}
	return string(data), nil
}

func validateRequest(r Request) error {
	if len(r.Payload) == 0 {
		if (r.Type == 0xa1 && r.Code == 1 || r.Type == 0xc0 && r.Code == 10) && r.Value == 0 && r.Length == 2 {
			return nil
		}
		if (r.Type == 0xa1 && r.Code == 3 || r.Type == 0xc0 && r.Code == 12) && r.Length == 255 {
			return nil
		}
	} else if int(r.Length) == len(r.Payload) {
		name := string(r.Payload)
		if r.Type == 0x21 && r.Code == 2 && (name == "DeviceName" || name == "ReleaseVersion") {
			return nil
		}
		if r.Type == 0x40 && r.Code == 11 && name == "LutName" {
			return nil
		}
	}
	return fmt.Errorf("USB request rejected by metadata-only allowlist")
}
