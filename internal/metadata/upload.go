package metadata

import (
	"context"
	"errors"
	"fmt"
	"lutmanager/internal/probe"
	"lutmanager/internal/upload"
	"sync"
	"time"
)

// Capability enabled by the user's explicit approval of manual uploads.
// Every native session still starts locked; only a bound, confirmed operation
// can authorize that session after fresh identity and metadata checks.
const physicalUploadEnabled = true

var ErrPhysicalUploadLocked = errors.New("LUT upload requires confirmation of the file and converter")

func PhysicalUploadEnabled() bool { return physicalUploadEnabled }

type NativeUploadReport struct {
	WorkerPID           int                `json:"worker_pid,omitempty"`
	SchemaVersion       int                `json:"schema_version"`
	CapturedAt          time.Time          `json:"captured_at"`
	Operation           string             `json:"operation"`
	Mode                string             `json:"mode"`
	Status              string             `json:"status"`
	Serial              string             `json:"serial"`
	Plan                upload.PlanInfo    `json:"plan"`
	PackedSHA256        string             `json:"packed_sha256"`
	WritesEnabled       bool               `json:"writes_enabled"`
	PreflightPassed     bool               `json:"preflight_passed"`
	HandleClosed        bool               `json:"handle_closed"`
	USBControlAttempts  int                `json:"usb_control_attempts"`
	SettingWrites       int                `json:"setting_writes"`
	DriverCountEvidence string             `json:"driver_count_evidence"`
	Device              *probe.Device      `json:"device,omitempty"`
	Selection           *SerialSelection   `json:"selection,omitempty"`
	Identity            *Identity          `json:"identity,omitempty"`
	DriverHash          string             `json:"driver_sha256,omitempty"`
	DriverAPI           []uint32           `json:"driver_api_range,omitempty"`
	Fields              []Field            `json:"fields"`
	Transfers           []Transfer         `json:"transfers"`
	Confirmation        []IdentityTransfer `json:"confirmation"`
	Upload              *upload.Result     `json:"upload,omitempty"`
	Error               string             `json:"error,omitempty"`
}

// The selector and engine both own Close paths. This decorator makes the same
// retained handle close exactly once; it does not close/reopen after selection.
type candidateDevice struct {
	deviceSession
	once     sync.Once
	closeErr error
}

func (s *candidateDevice) Close() error {
	s.once.Do(func() { s.closeErr = s.deviceSession.Close() })
	return s.closeErr
}

type candidateBackend struct{ selectionBackend }

func (b candidateBackend) Open(ctx context.Context, path string) (deviceSession, error) {
	s, err := b.selectionBackend.Open(ctx, path)
	if err != nil {
		return nil, err
	}
	return &candidateDevice{deviceSession: s}, nil
}

type candidateAdapter struct {
	device       deviceSession
	target       upload.Target
	packets      candidatePackets
	allow        bool
	confirmation []IdentityTransfer
	expected     *upload.Expectation
	plan         upload.Plan
}

func (s *candidateAdapter) Inspect(ctx context.Context) (upload.Target, error) {
	if s.expected != nil {
		if err := s.expected.Validate(ctx, s.target.Serial, s.plan); err != nil {
			return s.target, err
		}
	}
	id, trace, err := readIdentity(ctx, s.device)
	s.confirmation = trace
	if err != nil {
		return s.target, err
	}
	if id.USBSerial != s.target.Serial || id.USBSerialStatus != "read_from_usb_descriptor" {
		return s.target, ErrSelectionChanged
	}
	return s.target, nil
}
func (s *candidateAdapter) Close() error { return s.device.Close() }
func (s *candidateAdapter) Control(ctx context.Context, r upload.Request) (upload.Reply, error) {
	if !s.allow {
		return upload.Reply{}, ErrPhysicalUploadLocked
	}
	return s.packets.control(ctx, r)
}

type candidateIOCTL interface {
	candidateIOCTL(context.Context, []byte) (uint32, error)
}

func CheckNativeUpload(ctx context.Context, serial string, plan upload.Plan) (NativeUploadReport, error) {
	return runNativeCandidate(ctx, serial, plan, true, nativeSelectionBackend{}, nil)
}
func RunNativeUpload(ctx context.Context, serial string, plan upload.Plan, progress func(upload.Progress)) (NativeUploadReport, error) {
	return NativeUploadReport{SchemaVersion: 1, Mode: "real", Operation: "upload", Status: "write_locked", Serial: serial, Error: ErrPhysicalUploadLocked.Error()}, ErrPhysicalUploadLocked
}
func RunNativeUploadTest(ctx context.Context, serial string, plan upload.Plan, expected upload.Expectation, progress func(upload.Progress)) (NativeUploadReport, error) {
	if !physicalUploadEnabled {
		return NativeUploadReport{SchemaVersion: 1, Mode: "real", Operation: "upload", Status: "write_locked", Serial: serial, Error: ErrPhysicalUploadLocked.Error()}, ErrPhysicalUploadLocked
	}
	return runBoundNativeCandidate(ctx, serial, plan, false, nativeSelectionBackend{}, progress, &expected)
}
func runNativeCandidate(ctx context.Context, serial string, plan upload.Plan, preflight bool, backend selectionBackend, progress func(upload.Progress)) (report NativeUploadReport, result error) {
	return runBoundNativeCandidate(ctx, serial, plan, preflight, backend, progress, nil)
}
func runBoundNativeCandidate(ctx context.Context, serial string, plan upload.Plan, preflight bool, backend selectionBackend, progress func(upload.Progress), expected *upload.Expectation) (report NativeUploadReport, result error) {
	report = NativeUploadReport{SchemaVersion: 1, CapturedAt: time.Now().UTC(), Mode: "real", Operation: "preflight", Status: "error", Serial: serial, Plan: plan.Info(), PackedSHA256: plan.Snapshot().SHA256, DriverCountEvidence: upload.DriverBufferCount, Fields: []Field{}, Transfers: []Transfer{}, Confirmation: []IdentityTransfer{}}
	if !preflight {
		report.Operation = "upload"
		report.WritesEnabled = physicalUploadEnabled
	}
	// Reject malformed/empty snapshots and serials before enumeration or opening.
	if _, err := upload.FromSnapshot(ctx, plan.Snapshot()); err != nil {
		report.Error = err.Error()
		return report, err
	}
	if serial == "" {
		report.Error = "The serial number cannot be empty"
		return report, errors.New(report.Error)
	}
	if expected != nil {
		if err := expected.Validate(ctx, serial, plan); err != nil {
			report.Error = err.Error()
			return report, err
		}
	}
	report.Selection, result = withSerialDevice(ctx, candidateBackend{backend}, serial, func(d *probe.Device, session deviceSession, api []uint32, id Identity) error {
		report.Device, report.Identity, report.DriverAPI, report.DriverHash = d, &id, api, DriverSHA256
		if len(api) != 2 || api[0] != 5 || api[1] != 0 {
			return errors.New("Niepotwierdzony interfejs API sterownika")
		}
		var err error
		report.Fields, report.Transfers, err = NewReader(session).ReadAll(ctx)
		if err != nil {
			return err
		}
		firmware := ""
		for _, f := range report.Fields {
			if f.Name == "ReleaseVersion" && f.Status == "read_from_device" {
				firmware = f.Value
			}
		}
		if firmware == "" {
			return errors.New("Could not read the firmware version")
		}
		if expected != nil {
			previous := ""
			for _, f := range report.Fields {
				if f.Name == "LutName" {
					previous = f.Value
				}
			}
			if expected.Firmware != firmware || expected.PreviousLUT != previous {
				return errors.New("The converter state changed after test confirmation. The write was rejected.")
			}
		}
		adapter := &candidateAdapter{device: session, target: upload.Target{VID: 0x1edb, PID: 0xbe89, Serial: serial, Model: d.Description, Firmware: firmware, IdentityVerified: true, DriverVerified: true}, allow: !preflight, packets: candidatePackets{plan: plan.Snapshot()}}
		adapter.expected = expected
		adapter.plan = plan
		if preflight {
			_, err := adapter.Inspect(ctx)
			report.Confirmation = adapter.confirmation
			return err
		}
		wrapped := session.(*candidateDevice)
		if auth, ok := wrapped.deviceSession.(interface {
			authorizeCandidate(context.Context, string, upload.Plan, upload.Expectation) (func(), error)
		}); ok {
			if expected == nil {
				return ErrPhysicalUploadLocked
			}
			release, err := auth.authorizeCandidate(ctx, serial, plan, *expected)
			if err != nil {
				return err
			}
			defer release()
		}
		raw, ok := wrapped.deviceSession.(candidateIOCTL)
		if !ok {
			return errors.New("The write adapter is unavailable")
		}
		adapter.packets.call = raw.candidateIOCTL
		engine := upload.NewEngine(func(context.Context, string) (upload.Session, error) { return adapter, nil })
		u, err := engine.Run(ctx, serial, plan, upload.Options{}, progress)
		report.Upload = &u
		report.SettingWrites = adapter.packets.writeAttempts
		report.Confirmation = adapter.confirmation
		return err
	})
	if report.Selection != nil {
		report.USBControlAttempts = report.Selection.USBControlAttempts + len(report.Transfers) + len(report.Confirmation)
		report.HandleClosed = len(report.Selection.Candidates) > 0
		for _, c := range report.Selection.Candidates {
			if !c.HandleClosed {
				report.HandleClosed = false
			}
		}
	}
	if report.Upload != nil {
		report.USBControlAttempts += report.Upload.ControlAttempts
	}
	if result != nil {
		report.Status = ErrorStatus(result)
		report.Error = result.Error()
		if report.SettingWrites > 0 {
			report.Status = "unverified"
		}
		return report, result
	}
	if !report.HandleClosed {
		result = fmt.Errorf("Session closure could not be confirmed")
		report.Error = result.Error()
		return report, result
	}
	report.PreflightPassed = true
	report.Status = "preflight_passed_write_locked"
	if !preflight && report.Upload != nil {
		report.Status = report.Upload.State
	}
	return report, nil
}
