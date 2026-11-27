package metadata

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"lutmanager/internal/probe"
)

type OutputReport struct {
	Report
	Serial       string        `json:"serial"`
	WorkerPID    int           `json:"worker_pid"`
	HandleClosed bool          `json:"handle_closed"`
	Before       *OutputState  `json:"before,omitempty"`
	Change       *OutputChange `json:"change,omitempty"`
}

type outputPacketSession interface {
	outputPacket(context.Context, []byte) (uint32, error)
}

func RunOutputs(ctx context.Context, serial string, change *OutputChange) (OutputReport, error) {
	if change != nil {
		if err := ensureOutputWriterAvailable(ctx); err != nil {
			// No device has been opened; this is not an unclosed USB session.
			r := OutputReport{Report: newMetadataReport(), Serial: serial, Change: change, HandleClosed: true}
			r.ReadOnly, r.Status, r.Error = false, ErrorStatus(err), err.Error()
			return r, err
		}
	}
	return runOutputs(ctx, serial, change, nativeSelectionBackend{})
}

func runOutputs(ctx context.Context, serial string, change *OutputChange, backend selectionBackend) (report OutputReport, result error) {
	report = OutputReport{Report: newMetadataReport(), Serial: serial, Change: change}
	report.ReadOnly = change == nil
	if change != nil {
		if err := change.Validate(ctx); err != nil {
			report.Error = err.Error()
			return report, err
		}
	}
	report.Selection, result = withSerialDevice(ctx, backend, serial, func(d *probe.Device, s deviceSession, api []uint32, id Identity) error {
		report.Device, report.Identity, report.DriverHash, report.DriverAPI = d, &id, DriverSHA256, api
		var err error
		report.Fields, report.Transfers, err = NewReader(s).ReadAll(ctx)
		if err != nil {
			return err
		}
		firmware := ""
		for _, f := range report.Fields {
			if f.Name == "ReleaseVersion" {
				firmware = f.Value
			}
		}
		if firmware != "9.0.1" {
			if change == nil {
				report.OutputsError = "Could not confirm firmware compatibility for LUT outputs"
				return nil
			}
			return errors.New("Could not confirm firmware compatibility for LUT outputs")
		}
		if change != nil {
			if err := change.Validate(ctx); err != nil {
				return err
			}
			if change.Firmware != firmware {
				return errors.New("The firmware version changed")
			}
		}
		raw, ok := s.(outputPacketSession)
		if !ok {
			return errors.New("The LUT output transport is unavailable")
		}
		packets := &outputPackets{change: change, call: raw.outputPacket}
		err = readOrChangeOutputs(ctx, packets, &report)
		// Preserve valid device/LUT metadata when an optional output read fails.
		// The output state stays unknown and its controls must remain disabled.
		if err != nil && change == nil {
			report.OutputsError = err.Error()
			report.Outputs = nil
			return nil
		}
		return err
	})
	report.USBControlAttempts = len(report.Transfers)
	if report.Selection != nil {
		report.USBControlAttempts += report.Selection.USBControlAttempts
		for _, c := range report.Selection.Candidates {
			if c.InstanceID == report.Selection.SelectedInstanceID {
				report.HandleClosed = c.HandleClosed
			}
		}
	}
	if result != nil {
		report.Outputs = nil
		report.Status = ErrorStatus(result)
		if report.SettingWrites > 0 {
			report.Status = "unverified"
		}
		report.Error = result.Error()
	} else if change == nil {
		report.Status = "metadata_read_from_device"
	} else {
		report.Status = "outputs_confirmed"
	}
	return report, result
}

func readOrChangeOutputs(ctx context.Context, p *outputPackets, report *OutputReport) error {
	call := func(field string) ([]byte, error) {
		req, err := p.expected()
		if err != nil {
			return nil, err
		}
		start := time.Now()
		if req.Code == 13 {
			report.SettingWrites++
		}
		data, err := p.Control(ctx, req)
		tr := Transfer{At: start.UTC(), Field: field, Operation: map[byte]string{10: "ticket", 11: "select_field", 12: "read_value", 13: "write_value"}[req.Code], RequestType: fmt.Sprintf("0x%02X", req.Type), Request: req.Code, Ticket: req.Value, RequestedBytes: req.Length, PayloadHex: hex.EncodeToString(req.Payload), ResponseHex: hex.EncodeToString(data), ElapsedMS: time.Since(start).Milliseconds()}
		if err != nil {
			tr.Error = err.Error()
			tr.ErrorStatus = ErrorStatus(err)
			tr.ErrorCode = errorCode(err)
		}
		report.Transfers = append(report.Transfers, tr)
		return data, err
	}
	read := func() (OutputState, error) {
		var state OutputState
		for _, out := range []string{"hdmi", "sdi"} {
			field, _ := outputField(out)
			var data []byte
			for i := 0; i < 3; i++ {
				var err error
				data, err = call(field)
				if err != nil {
					return state, err
				}
			}
			if len(data) != 1 || (data[0] != 0 && data[0] != 1) {
				return state, fmt.Errorf("Unknown %s value: %x", field, data)
			}
			if out == "hdmi" {
				state.HDMI = data[0] == 1
			} else {
				state.SDI = data[0] == 1
			}
		}
		return state, nil
	}
	before, err := read()
	if err != nil {
		return err
	}
	report.Before = &before
	if p.change == nil {
		report.Outputs = &before
		return nil
	}
	if before != p.change.Expected {
		return errors.New("The output state changed. Refresh and select it again.")
	}
	want := before
	if p.change.Output == "hdmi" {
		want.HDMI = p.change.Enabled
	} else {
		want.SDI = p.change.Enabled
	}
	if want == before {
		report.Outputs = &before
		return nil
	}
	if err := p.change.Validate(ctx); err != nil {
		return err
	}
	p.authorized = true
	field, _ := outputField(p.change.Output)
	for i := 0; i < 3; i++ {
		if _, err := call(field); err != nil {
			return err
		}
	}
	after, err := read()
	if err != nil {
		return err
	}
	if after != want {
		return errors.New("Output readback did not confirm the change")
	}
	report.Outputs = &after
	return nil
}
