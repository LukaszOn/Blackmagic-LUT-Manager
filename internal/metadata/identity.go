package metadata

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"time"
	"unicode/utf16"

	"lutmanager/internal/probe"
)

// Separate from the label protocol: only standard USB GET_DESCRIPTOR is
// allowed. No OUT requests or vendor commands.
type identityRequest struct {
	Type, Code           byte
	Value, Index, Length uint16
}

type identityTransport interface {
	identityControl(context.Context, identityRequest) ([]byte, error)
}

type IdentityTransfer struct {
	At             time.Time `json:"at"`
	Operation      string    `json:"operation"`
	RequestType    string    `json:"request_type"`
	Request        byte      `json:"request"`
	Value          uint16    `json:"value"`
	Index          uint16    `json:"index"`
	RequestedBytes uint16    `json:"requested_bytes"`
	ResponseHex    string    `json:"response_hex,omitempty"`
	ElapsedMS      int64     `json:"elapsed_ms"`
	Error          string    `json:"error,omitempty"`
	ErrorCode      uint32    `json:"error_code,omitempty"`
}

type Identity struct {
	KeyCandidate        string `json:"key_candidate,omitempty"`
	DeviceDescriptorHex string `json:"device_descriptor_hex,omitempty"`
	USBSerialIndex      byte   `json:"usb_serial_index"`
	USBSerial           string `json:"usb_serial,omitempty"`
	USBSerialStatus     string `json:"usb_serial_status"`
	LanguageID          uint16 `json:"language_id,omitempty"`
}

type IdentityReport struct {
	Alias              string             `json:"alias,omitempty"`
	SchemaVersion      int                `json:"schema_version"`
	CapturedAt         time.Time          `json:"captured_at"`
	Mode               string             `json:"mode"`
	ReadOnly           bool               `json:"read_only"`
	Status             string             `json:"status"`
	Device             *probe.Device      `json:"device,omitempty"`
	Selection          *SerialSelection   `json:"selection,omitempty"`
	DriverHash         string             `json:"driver_sha256,omitempty"`
	DriverAPI          []uint32           `json:"driver_api_range,omitempty"`
	Identity           Identity           `json:"identity"`
	Transfers          []IdentityTransfer `json:"transfers"`
	USBControlAttempts int                `json:"usb_control_attempts"`
	SettingWrites      int                `json:"setting_writes"`
	HandleClosed       bool               `json:"handle_closed"`
	Warnings           []string           `json:"warnings"`
	Error              string             `json:"error,omitempty"`
	ErrorCode          uint32             `json:"error_code,omitempty"`
}

func encodeIdentityPacket(r identityRequest) ([]byte, error) {
	allowed := false
	if r.Type == 0x80 && r.Code == 6 {
		allowed = r.Value == 0x0100 && r.Index == 0 && r.Length == 18 ||
			r.Value>>8 == 3 && r.Length >= 2 && r.Length <= 254 && r.Length%2 == 0 &&
				(r.Value&255 != 0 && r.Index != 0 || r.Value&255 == 0 && r.Index == 0)
	}
	if !allowed {
		return nil, fmt.Errorf("USB request rejected by identity-only allowlist")
	}
	b := make([]byte, headerSize+int(r.Length))
	b[0], b[1], b[2], b[3] = r.Type>>7, (r.Type>>5)&3, r.Type&31, r.Code
	binary.LittleEndian.PutUint16(b[4:], r.Value)
	binary.LittleEndian.PutUint16(b[6:], r.Index)
	binary.LittleEndian.PutUint16(b[8:], r.Length)
	return b, nil
}

func readIdentity(ctx context.Context, t identityTransport) (id Identity, trace []IdentityTransfer, result error) {
	id.USBSerialStatus = "not_attempted"
	trace = []IdentityTransfer{}
	call := func(op string, r identityRequest) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, err := encodeIdentityPacket(r); err != nil {
			return nil, err
		}
		start := time.Now()
		b, err := t.identityControl(ctx, r)
		x := IdentityTransfer{At: start.UTC(), Operation: op, RequestType: fmt.Sprintf("0x%02X", r.Type), Request: r.Code, Value: r.Value, Index: r.Index, RequestedBytes: r.Length, ResponseHex: hex.EncodeToString(b), ElapsedMS: time.Since(start).Milliseconds()}
		if err == nil && len(b) != int(r.Length) {
			err = fmt.Errorf("response length %d, expected %d", len(b), r.Length)
		}
		if err != nil {
			x.Error, x.ErrorCode = err.Error(), errorCode(err)
		}
		trace = append(trace, x)
		return b, err
	}
	b, err := call("read_device_descriptor", identityRequest{Type: 0x80, Code: 6, Value: 0x0100, Length: 18})
	if err != nil {
		return id, trace, err
	}
	id.DeviceDescriptorHex = hex.EncodeToString(b)
	if b[0] != 18 || b[1] != 1 || binary.LittleEndian.Uint16(b[8:]) != probe.VendorID || binary.LittleEndian.Uint16(b[10:]) != probe.ProductID {
		return id, trace, fmt.Errorf("USB device descriptor does not match supported converter")
	}
	id.USBSerialIndex = b[16]
	if b[16] == 0 {
		id.USBSerialStatus = "not_advertised"
		return id, trace, nil
	}
	id.USBSerialStatus = "error"
	readString := func(index byte, lang uint16) ([]byte, error) {
		r := identityRequest{Type: 0x80, Code: 6, Value: 0x0300 | uint16(index), Index: lang, Length: 2}
		header, err := call("read_string_header", r)
		if err != nil {
			return nil, err
		}
		if header[1] != 3 || header[0] < 4 || header[0]%2 != 0 {
			return nil, fmt.Errorf("invalid USB string descriptor header: %x", header)
		}
		r.Length = uint16(header[0])
		b, err := call("read_string_descriptor", r)
		if err != nil {
			return nil, err
		}
		if b[0] != header[0] || b[1] != 3 {
			return nil, fmt.Errorf("USB string descriptor header changed")
		}
		return b[2:], nil
	}
	langs, err := readString(0, 0)
	if err != nil {
		return id, trace, err
	}
	for i := 0; i < len(langs); i += 2 {
		lang := binary.LittleEndian.Uint16(langs[i:])
		if lang != 0 && (id.LanguageID == 0 || lang == 0x0409) {
			id.LanguageID = lang
		}
	}
	if id.LanguageID == 0 {
		return id, trace, fmt.Errorf("no nonzero USB language ID")
	}
	b, err = readString(id.USBSerialIndex, id.LanguageID)
	if err != nil {
		return id, trace, err
	}
	id.USBSerial, err = decodeSerial(b)
	if err != nil {
		return id, trace, err
	}
	id.USBSerialStatus = "read_from_usb_descriptor"
	id.KeyCandidate = "bmd:1edb:be89:usb-serial:" + id.USBSerial
	return id, trace, nil
}

func decodeSerial(b []byte) (string, error) {
	if len(b) == 0 || len(b)%2 != 0 {
		return "", fmt.Errorf("invalid serial length")
	}
	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(b[i*2:])
	}
	for i := 0; i < len(units); i++ {
		u := units[i]
		if u < 0x21 || u == 0x7f {
			return "", fmt.Errorf("empty, padded or control character in USB serial")
		}
		if u >= 0xd800 && u <= 0xdbff {
			if i+1 == len(units) || units[i+1] < 0xdc00 || units[i+1] > 0xdfff {
				return "", fmt.Errorf("invalid UTF-16 serial")
			}
			i++
		} else if u >= 0xdc00 && u <= 0xdfff {
			return "", fmt.Errorf("invalid UTF-16 serial")
		}
	}
	return string(utf16.Decode(units)), nil
}

func newIdentityReport() IdentityReport {
	return IdentityReport{SchemaVersion: 1, CapturedAt: time.Now().UTC(), Mode: "real", ReadOnly: true, Status: "error", Transfers: []IdentityTransfer{}, Identity: Identity{USBSerialStatus: "not_attempted"}, Warnings: []string{
		"Identity comes from standard USB descriptors; persistence and uniqueness require physical comparison.",
		"PnP IDs and port paths are locators, not a persistent converter identity. No profiles are assigned automatically.",
		"Driver reports requested buffer size, not USB short-packet length. Invalid or padded descriptors are rejected.",
	}}
}

func RunIdentity(ctx context.Context, instance string) (report IdentityReport, result error) {
	report = newIdentityReport()
	defer func() {
		report.USBControlAttempts = len(report.Transfers)
		if result != nil {
			report.Status, report.Error, report.ErrorCode = ErrorStatus(result), result.Error(), errorCode(result)
		}
		if report.Device != nil {
			report.Device.TransportStatus = report.Status
		}
	}()
	devices, err := (probe.Native{}).Enumerate(ctx)
	if err != nil {
		return report, err
	}
	d, path, err := selectDevice(devices, instance)
	if err != nil {
		return report, err
	}
	d.VendorID, d.ProductID, d.SupportedModel = "1EDB", "BE89", true
	report.Device = &d
	interfaceIndex := 0
	for i := range d.Interfaces {
		if d.Interfaces[i].Path == path {
			interfaceIndex = i
		}
	}
	session, err := openNative(ctx, path)
	if err != nil {
		d.Interfaces[interfaceIndex].OpenStatus = "failed"
		d.Interfaces[interfaceIndex].OpenError = err.Error()
		return report, err
	}
	d.Interfaces[interfaceIndex].OpenStatus = "opened_with_application_lock"
	defer func() {
		if err := session.Close(); err != nil {
			d.Interfaces[interfaceIndex].OpenStatus = "close_failed"
			d.Interfaces[interfaceIndex].OpenError = err.Error()
			if result == nil {
				result = err
			}
		} else {
			report.HandleClosed = true
			d.Interfaces[interfaceIndex].OpenStatus = "opened_and_closed_application_lock_released"
		}
	}()
	report.DriverHash = DriverSHA256
	report.DriverAPI, err = session.APIVersion(ctx)
	if err != nil {
		return report, err
	}
	report.Identity, report.Transfers, err = readIdentity(ctx, session)
	if err != nil {
		return report, err
	}
	if report.Identity.KeyCandidate == "" {
		return report, fmt.Errorf("USB serial is unavailable; cannot establish persistent identity")
	}
	report.Status = "identity_read_from_device"
	return report, nil
}
