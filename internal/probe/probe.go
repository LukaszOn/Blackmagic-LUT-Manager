// Package probe inspects Windows PnP metadata without issuing USB transfers.
package probe

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const VendorID = 0x1edb
const ProductID = 0xbe89

type Interface struct {
	ClassGUID  string `json:"class_guid"`
	Path       string `json:"path"`
	OpenStatus string `json:"open_status"`
	OpenError  string `json:"open_error,omitempty"`
}

type Device struct {
	InstanceID      string      `json:"instance_id"`
	VendorID        string      `json:"vid"`
	ProductID       string      `json:"pid"`
	SupportedModel  bool        `json:"supported_model"`
	Description     string      `json:"description"`
	Service         string      `json:"service"`
	DriverVersion   string      `json:"driver_version"`
	DriverProvider  string      `json:"driver_provider"`
	DriverINF       string      `json:"driver_inf"`
	HardwareIDs     []string    `json:"hardware_ids"`
	LocationPaths   []string    `json:"location_paths"`
	ParentID        string      `json:"parent_id"`
	SerialCandidate string      `json:"serial_candidate,omitempty"`
	SerialSource    string      `json:"serial_source,omitempty"`
	Interfaces      []Interface `json:"interfaces"`
	TransportStatus string      `json:"transport_status"`
	Warnings        []string    `json:"warnings,omitempty"`
}

type Report struct {
	SchemaVersion        int       `json:"schema_version"`
	CapturedAt           time.Time `json:"captured_at"`
	Mode                 string    `json:"mode"`
	ReadOnly             bool      `json:"read_only"`
	ControlTransfersSent int       `json:"usb_control_transfers_sent"`
	Status               string    `json:"status"`
	Devices              []Device  `json:"devices"`
	Warnings             []string  `json:"warnings,omitempty"`
}

// Backend keeps discovery and handle opening independently testable. OpenMetadata
// must request zero access, share the handle, close it and send no device IOCTLs.
type Backend interface {
	Enumerate(context.Context) ([]Device, error)
	OpenMetadata(context.Context, string) error
}

var usbID = regexp.MustCompile(`(?i)^USB\\VID_([0-9A-F]{4})&PID_([0-9A-F]{4})(?:&[^\\]*)?\\[^\\]+$`)

func ParseUSBID(id string) (uint16, uint16, bool) {
	m := usbID.FindStringSubmatch(id)
	if m == nil {
		return 0, 0, false
	}
	v, _ := strconv.ParseUint(m[1], 16, 16)
	p, _ := strconv.ParseUint(m[2], 16, 16)
	return uint16(v), uint16(p), true
}

func Run(ctx context.Context, backend Backend) (Report, error) {
	r := Report{SchemaVersion: 1, CapturedAt: time.Now().UTC(), Mode: "real", ReadOnly: true, Status: "no_supported_device", Devices: []Device{}}
	if err := ctx.Err(); err != nil {
		return r, err
	}
	devices, err := backend.Enumerate(ctx)
	if err != nil {
		r.Status = "error"
		return r, fmt.Errorf("enumerate PnP: %w", err)
	}
	for _, d := range devices {
		if err := ctx.Err(); err != nil {
			r.Status = "error"
			return r, err
		}
		vid, pid, ok := ParseUSBID(d.InstanceID)
		if !ok || vid != VendorID {
			continue
		}
		d.VendorID, d.ProductID = fmt.Sprintf("%04X", vid), fmt.Sprintf("%04X", pid)
		d.SupportedModel = pid == ProductID
		d.TransportStatus = "unsupported_model"
		if d.Interfaces == nil {
			d.Interfaces = []Interface{}
		}
		if d.SupportedModel {
			r.Status = "hardware_detected_transport_unverified"
			switch {
			case strings.EqualFold(d.Service, "usbccgp"):
				d.TransportStatus = "composite_parent_not_transport"
			case strings.EqualFold(d.Service, "WinUSB"):
				d.TransportStatus = "winusb_binding_detected_not_initialized"
			default:
				d.TransportStatus = "blocked_driver_transport_unverified"
			}
		}
		for i := range d.Interfaces {
			iface := &d.Interfaces[i]
			iface.OpenStatus = "not_attempted"
			if !d.SupportedModel || strings.EqualFold(d.Service, "usbccgp") {
				continue
			}
			if err := ctx.Err(); err != nil {
				r.Status = "error"
				return r, err
			}
			if err := backend.OpenMetadata(ctx, iface.Path); err != nil {
				iface.OpenStatus, iface.OpenError = "failed", err.Error()
			} else {
				iface.OpenStatus = "opened_zero_access_and_closed"
			}
		}
		r.Devices = append(r.Devices, d)
	}
	r.Warnings = []string{"PnP driver version is not converter firmware. Firmware and LUT fields were not read.", "Opening a zero-access handle does not verify USB communication or WinUSB compatibility.", "Serial candidates come from Windows PnP; no USB serial descriptor was read."}
	return r, ctx.Err()
}
