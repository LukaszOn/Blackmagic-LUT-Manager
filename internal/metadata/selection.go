package metadata

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"lutmanager/internal/probe"
)

// Serial is an exact USB string, not a PnP suffix, port, alias or cached key.
// Preserve case: USB strings are not generally case-insensitive identifiers.
type Selector struct {
	InstanceID string
	Serial     string
}

func (s Selector) Validate() error {
	if s.InstanceID != "" && s.Serial != "" {
		return fmt.Errorf("--device and --serial are mutually exclusive")
	}
	if s.Serial != "" {
		if !utf8.ValidString(s.Serial) || len(utf16.Encode([]rune(s.Serial))) > 126 {
			return fmt.Errorf("invalid USB serial length or encoding")
		}
		for _, r := range s.Serial {
			if unicode.IsControl(r) || unicode.IsSpace(r) {
				return fmt.Errorf("serial must not contain whitespace or control characters")
			}
		}
	}
	return nil
}

type SerialCandidate struct {
	InstanceID   string             `json:"instance_id"`
	Serial       string             `json:"usb_serial,omitempty"`
	Status       string             `json:"status"`
	Matched      bool               `json:"matched"`
	HandleClosed bool               `json:"handle_closed"`
	Transfers    []IdentityTransfer `json:"transfers"`
	Error        string             `json:"error,omitempty"`
	ErrorCode    uint32             `json:"error_code,omitempty"`
}

type SerialSelection struct {
	RequestedSerial    string             `json:"requested_serial"`
	Status             string             `json:"status"`
	SelectedInstanceID string             `json:"selected_instance_id,omitempty"`
	SnapshotChecked    bool               `json:"snapshot_checked"`
	Candidates         []SerialCandidate  `json:"candidates"`
	Confirmation       []IdentityTransfer `json:"confirmation"`
	USBControlAttempts int                `json:"usb_control_attempts"`
}

type deviceSession interface {
	Transport
	identityTransport
	APIVersion(context.Context) ([]uint32, error)
	Close() error
}
type selectionBackend interface {
	Enumerate(context.Context) ([]probe.Device, error)
	Open(context.Context, string) (deviceSession, error)
}
type nativeSelectionBackend struct{}

func (nativeSelectionBackend) Enumerate(ctx context.Context) ([]probe.Device, error) {
	return (probe.Native{}).Enumerate(ctx)
}
func (nativeSelectionBackend) Open(ctx context.Context, path string) (deviceSession, error) {
	return openNative(ctx, path)
}

func converterCandidates(devices []probe.Device) []probe.Device {
	var found []probe.Device
	for _, d := range devices {
		vid, pid, ok := probe.ParseUSBID(d.InstanceID)
		if ok && vid == probe.VendorID && pid == probe.ProductID && !strings.EqualFold(d.Service, "usbccgp") {
			found = append(found, d)
		}
	}
	sort.Slice(found, func(i, j int) bool {
		return strings.ToLower(found[i].InstanceID) < strings.ToLower(found[j].InstanceID)
	})
	return found
}

// Snapshot only connection/binding evidence, not transient status or cached
// serial hints. Every candidate must pass the existing transport validation.
func candidateSnapshot(devices []probe.Device) ([]string, error) {
	var keys []string
	candidates := converterCandidates(devices)
	// A composite parent without its converter interface is still a connected
	// but unidentified candidate. Ignoring it could hide a duplicate serial.
	for _, parent := range devices {
		vid, pid, ok := probe.ParseUSBID(parent.InstanceID)
		if !ok || vid != probe.VendorID || pid != probe.ProductID || !strings.EqualFold(parent.Service, "usbccgp") {
			continue
		}
		paired := false
		for _, child := range candidates {
			if strings.EqualFold(child.ParentID, parent.InstanceID) {
				paired = true
				break
			}
		}
		if !paired {
			return nil, fmt.Errorf("%s: USB composite parent is present without a converter interface", parent.InstanceID)
		}
	}
	for _, d := range candidates {
		_, path, err := selectDevice([]probe.Device{d}, d.InstanceID)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", d.InstanceID, err)
		}
		keys = append(keys, strings.ToLower(d.InstanceID)+"|"+strings.ToLower(path))
	}
	return keys, nil
}

// withSerialDevice holds the matching handle and its application lock across
// the whole scan, a second PnP snapshot, identity confirmation and metadata read.
// Never close/reopen by a remembered PnP path between identity and use.
func withSerialDevice(ctx context.Context, backend selectionBackend, serial string, use func(*probe.Device, deviceSession, []uint32, Identity) error) (selection *SerialSelection, result error) {
	selection = &SerialSelection{RequestedSerial: serial, Status: "scanning", Candidates: []SerialCandidate{}, Confirmation: []IdentityTransfer{}}
	var held deviceSession
	var selected *probe.Device
	var api []uint32
	selectedIndex := -1
	defer func() {
		if held != nil {
			err := held.Close()
			c := &selection.Candidates[selectedIndex]
			c.HandleClosed = err == nil
			if err != nil {
				c.Status, c.Error = "close_failed", err.Error()
				result = errors.Join(result, err)
			}
			if selected != nil {
				for i := range selected.Interfaces {
					if selected.Interfaces[i].OpenStatus == "opened_with_application_lock" {
						selected.Interfaces[i].OpenStatus = "opened_and_closed_application_lock_released"
						if err != nil {
							selected.Interfaces[i].OpenStatus = "close_failed"
							selected.Interfaces[i].OpenError = err.Error()
						}
					}
				}
			}
		}
		if result != nil {
			selection.Status = ErrorStatus(result)
		} else {
			selection.Status = "selected_by_usb_serial"
		}
	}()
	if serial == "" {
		return selection, fmt.Errorf("serial must not be empty")
	}
	if err := (Selector{Serial: serial}).Validate(); err != nil {
		return selection, err
	}
	if err := ctx.Err(); err != nil {
		return selection, err
	}
	devices, err := backend.Enumerate(ctx)
	if err != nil {
		return selection, err
	}
	if err := ctx.Err(); err != nil {
		return selection, err
	}
	before, err := candidateSnapshot(devices)
	if err != nil {
		return selection, fmt.Errorf("%w: %w", ErrIdentityUnresolved, err)
	}
	candidates := converterCandidates(devices)
	if len(candidates) == 0 {
		return selection, ErrOffline
	}
	for _, d := range candidates {
		if err := ctx.Err(); err != nil {
			return selection, err
		}
		_, path, _ := selectDevice([]probe.Device{d}, d.InstanceID) // snapshot validated all candidates
		index := len(selection.Candidates)
		selection.Candidates = append(selection.Candidates, SerialCandidate{InstanceID: d.InstanceID, Status: "opening", Transfers: []IdentityTransfer{}})
		c := &selection.Candidates[index]
		session, err := backend.Open(ctx, path)
		if err != nil {
			c.Status, c.Error, c.ErrorCode = ErrorStatus(err), err.Error(), errorCode(err)
			return selection, fmt.Errorf("%w: %s: %w", ErrIdentityUnresolved, d.InstanceID, err)
		}
		currentAPI, readErr := session.APIVersion(ctx)
		var id Identity
		if readErr == nil {
			id, c.Transfers, readErr = readIdentity(ctx, session)
		}
		selection.USBControlAttempts += len(c.Transfers)
		c.Serial = id.USBSerial
		if readErr == nil && id.USBSerial == "" {
			readErr = fmt.Errorf("USB serial unavailable")
		}
		if readErr != nil {
			closeErr := session.Close()
			c.HandleClosed = closeErr == nil
			readErr = errors.Join(readErr, closeErr)
			c.Status, c.Error, c.ErrorCode = ErrorStatus(readErr), readErr.Error(), errorCode(readErr)
			return selection, fmt.Errorf("%w: %s: %w", ErrIdentityUnresolved, d.InstanceID, readErr)
		}
		c.Status, c.Matched = "identity_read_from_device", id.USBSerial == serial
		if c.Matched && held == nil {
			held, selectedIndex, api = session, index, currentAPI
			d.VendorID, d.ProductID, d.SupportedModel = "1EDB", "BE89", true
			selected = &d
			for i := range selected.Interfaces {
				if selected.Interfaces[i].Path == path {
					selected.Interfaces[i].OpenStatus = "opened_with_application_lock"
				}
			}
			continue
		}
		closeErr := session.Close()
		c.HandleClosed = closeErr == nil
		if closeErr != nil {
			c.Status, c.Error = "error", closeErr.Error()
			return selection, fmt.Errorf("%w: close candidate: %w", ErrIdentityUnresolved, closeErr)
		}
		if c.Matched {
			return selection, ErrDuplicateSerial
		}
	}
	// A newly arrived/removed converter could invalidate uniqueness. A changed
	// snapshot aborts this operation; caller may explicitly start a new command.
	devices, err = backend.Enumerate(ctx)
	if err != nil {
		return selection, fmt.Errorf("%w: %w", ErrIdentityUnresolved, err)
	}
	if err := ctx.Err(); err != nil {
		return selection, err
	}
	after, err := candidateSnapshot(devices)
	if err != nil {
		return selection, fmt.Errorf("%w: %w", ErrIdentityUnresolved, err)
	}
	if !reflect.DeepEqual(before, after) {
		return selection, ErrSelectionChanged
	}
	selection.SnapshotChecked = true
	if held == nil {
		return selection, ErrOffline
	}
	id, trace, err := readIdentity(ctx, held)
	selection.Confirmation = trace
	selection.USBControlAttempts += len(trace)
	if err != nil {
		return selection, err
	}
	if id.USBSerial != serial {
		return selection, ErrSelectionChanged
	}
	if err := ctx.Err(); err != nil {
		return selection, err
	}
	selection.SelectedInstanceID = selected.InstanceID
	return selection, use(selected, held, api, id)
}

func RunSelected(ctx context.Context, selector Selector) (Report, error) {
	if err := selector.Validate(); err != nil {
		return Report{}, err
	}
	if selector.Serial == "" {
		return Run(ctx, selector.InstanceID)
	}
	return runSerialRead(ctx, selector.Serial, nativeSelectionBackend{})
}

func runSerialRead(ctx context.Context, serial string, backend selectionBackend) (report Report, result error) {
	report = newMetadataReport()
	report.Selection, result = withSerialDevice(ctx, backend, serial, func(d *probe.Device, session deviceSession, api []uint32, id Identity) error {
		report.Device, report.DriverHash, report.DriverAPI, report.Identity = d, DriverSHA256, api, &id
		var err error
		report.Fields, report.Transfers, err = NewReader(session).ReadAll(ctx)
		return err
	})
	report.USBControlAttempts = report.Selection.USBControlAttempts + len(report.Transfers)
	report.Status = "metadata_read_from_device"
	if result != nil {
		report.Status, report.Error, report.ErrorCode = ErrorStatus(result), result.Error(), errorCode(result)
	}
	if report.Device != nil {
		report.Device.TransportStatus = report.Status
	}
	return report, result
}

func RunIdentitySelected(ctx context.Context, selector Selector) (IdentityReport, error) {
	if err := selector.Validate(); err != nil {
		return IdentityReport{}, err
	}
	if selector.Serial == "" {
		return RunIdentity(ctx, selector.InstanceID)
	}
	return runSerialIdentity(ctx, selector.Serial, nativeSelectionBackend{})
}

func runSerialIdentity(ctx context.Context, serial string, backend selectionBackend) (report IdentityReport, result error) {
	report = newIdentityReport()
	report.Selection, result = withSerialDevice(ctx, backend, serial, func(d *probe.Device, _ deviceSession, api []uint32, id Identity) error {
		report.Device, report.DriverHash, report.DriverAPI, report.Identity = d, DriverSHA256, api, id
		return nil
	})
	report.USBControlAttempts = report.Selection.USBControlAttempts
	for _, c := range report.Selection.Candidates {
		if c.InstanceID == report.Selection.SelectedInstanceID {
			report.HandleClosed = c.HandleClosed
		}
	}
	report.Status = "identity_read_from_device"
	if result != nil {
		report.Status, report.Error, report.ErrorCode = ErrorStatus(result), result.Error(), errorCode(result)
	}
	if report.Device != nil {
		report.Device.TransportStatus = report.Status
	}
	return report, result
}
