package metadata

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"lutmanager/internal/lut"
	"lutmanager/internal/testfixture"
	"lutmanager/internal/upload"
	"strings"
	"testing"
	"time"
)

func candidatePlan(t *testing.T) upload.Plan {
	t.Helper()
	cube, err := lut.Parse(context.Background(), strings.NewReader(testfixture.Identity33()))
	if err != nil {
		t.Fatal(err)
	}
	p, err := upload.Prepare(context.Background(), cube, "candidate.cube")
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func TestNativePreflightRetainsIdentityAndClosesAllHandles(t *testing.T) {
	b, _, sessions := selectionFixture("OTHER", "TARGET")
	r, err := runNativeCandidate(context.Background(), "TARGET", candidatePlan(t), true, b, nil)
	if err != nil || !r.PreflightPassed || !r.HandleClosed || r.WritesEnabled || r.SettingWrites != 0 || r.USBControlAttempts != 29 || r.Status != "preflight_passed_write_locked" || r.Identity.USBSerial != "TARGET" {
		t.Fatal(r, err)
	}
	if sessions[0].closes != 1 || sessions[1].closes != 1 || sessions[0].active || sessions[1].active || len(sessions[0].metadata.requests) != 0 || len(sessions[1].metadata.requests) != 9 {
		t.Fatal(sessions)
	}
	for _, req := range sessions[1].metadata.requests {
		if err := validateRequest(req); err != nil {
			t.Fatal("unsafe preflight", req, err)
		}
	}
}
func TestNativePreflightFailsBeforeWriteOnIdentityOrCloseProblems(t *testing.T) {
	for _, kind := range []string{"duplicate", "changed", "metadata", "close", "invalid-plan"} {
		t.Run(kind, func(t *testing.T) {
			b, _, s := selectionFixture("TARGET")
			p := candidatePlan(t)
			switch kind {
			case "duplicate":
				b, _, s = selectionFixture("TARGET", "TARGET")
			case "changed":
				s[0].afterScanSerial = "OTHER"
			case "metadata":
				s[0].metadata.failAt = 2
			case "close":
				s[0].closeError = errors.New("MOCK close")
			case "invalid-plan":
				p = upload.Plan{}
			}
			r, err := runNativeCandidate(context.Background(), "TARGET", p, true, b, nil)
			if err == nil || r.PreflightPassed || r.SettingWrites != 0 || r.WritesEnabled {
				t.Fatal(r, err)
			}
			if kind == "invalid-plan" && b.enumerations != 0 {
				t.Fatal("invalid plan reached hardware enumeration")
			}
		})
	}
	if r, err := RunNativeUpload(context.Background(), "TARGET", candidatePlan(t), nil); !errors.Is(err, ErrPhysicalUploadLocked) || r.SettingWrites != 0 || r.Selection != nil {
		t.Fatal(r, err)
	}
}

type packetSession struct {
	packets candidatePackets
	closed  bool
}

func (s *packetSession) Inspect(context.Context) (upload.Target, error) {
	return upload.Target{VID: 0x1edb, PID: 0xbe89, Model: upload.Model, Serial: "TARGET", Firmware: "MOCK", DriverVerified: true, IdentityVerified: true}, nil
}
func (s *packetSession) Close() error { s.closed = true; return nil }
func (s *packetSession) Control(ctx context.Context, r upload.Request) (upload.Reply, error) {
	return s.packets.control(ctx, r)
}

func TestCandidateNativePacketsAndDriverCountHonesty(t *testing.T) {
	p := candidatePlan(t)
	snap := p.Snapshot()
	var payload []byte
	field := ""
	ticket := uint16(0)
	calls := 0
	s := &packetSession{packets: candidatePackets{plan: snap}}
	s.packets.call = func(_ context.Context, b []byte) (uint32, error) {
		calls++
		if len(b) < 20 || b[1] != 2 || b[2] != 0 || binary.LittleEndian.Uint16(b[6:]) != 0 || !bytes.Equal(b[10:20], make([]byte, 10)) {
			t.Fatal("wrong native header", b[:20])
		}
		switch b[3] {
		case 10:
			ticket++
			binary.LittleEndian.PutUint16(b[20:], ticket)
		case 11:
			field = string(b[20:])
		case 13:
			if field == "LutData" {
				payload = append(payload, b[20:]...)
			} else if field != "LutName" || !bytes.Equal(b[20:], []byte(snap.Name)) {
				t.Fatal("unexpected write")
			}
		case 12:
			copy(b[20:], append([]byte(snap.Name), 0))
		default:
			t.Fatal("unexpected native request", b[3])
		}
		return uint32(len(b)), nil
	}
	e := upload.NewEngine(func(context.Context, string) (upload.Session, error) { return s, nil })
	r, err := e.Run(context.Background(), "TARGET", p, upload.Options{}, nil)
	if err != nil || r.State != "name_confirmed" || r.BytesSent != 0 || r.BytesAcknowledged != 143748 || !r.NameConfirmed || r.HardwareVerified || calls != 44 || !s.closed || !bytes.Equal(payload, snap.Data) {
		t.Fatal(r, err)
	}
}
func TestCandidatePacketRejectsTamperingAndShortDriverReply(t *testing.T) {
	p := candidatePlan(t)
	for _, kind := range []string{"reset", "system", "wrong-payload", "wrong-ticket", "short"} {
		calls := 0
		packets := candidatePackets{plan: p.Snapshot(), step: 2, ticket: 0x1234, call: func(_ context.Context, b []byte) (uint32, error) { calls++; return uint32(len(b) - 1), nil }}
		r := upload.Request{Type: 0x40, Code: 13, Value: 0x1234, Length: 4096, Payload: append([]byte(nil), p.Snapshot().Data[:4096]...)}
		switch kind {
		case "reset":
			r.Code = 20
		case "system":
			r.Type = 0x21
		case "wrong-payload":
			r.Payload[0]++
		case "wrong-ticket":
			r.Value++
		}
		if _, err := packets.control(context.Background(), r); err == nil {
			t.Fatal(kind)
		}
		if kind != "short" && calls != 0 {
			t.Fatal("tampering reached driver", kind)
		}
		if _, err := packets.control(context.Background(), r); err == nil || (kind == "short" && calls != 1) {
			t.Fatal("retried failed packet", kind)
		}
	}
}

type ioctlFakeDevice struct {
	deviceSession
	raw func(context.Context, []byte) (uint32, error)
}

func (d ioctlFakeDevice) candidateIOCTL(ctx context.Context, b []byte) (uint32, error) {
	return d.raw(ctx, b)
}

type ioctlFakeBackend struct {
	selectionBackend
	raw func(context.Context, []byte) (uint32, error)
}

func (b ioctlFakeBackend) Open(ctx context.Context, path string) (deviceSession, error) {
	s, err := b.selectionBackend.Open(ctx, path)
	if err != nil {
		return nil, err
	}
	return ioctlFakeDevice{s, b.raw}, nil
}

func TestNativeCandidateFullMockPipelineClosesRetainedHandleOnce(t *testing.T) {
	b, _, sessions := selectionFixture("TARGET")
	p := candidatePlan(t)
	ticket := uint16(0)
	field := ""
	calls := 0
	raw := func(_ context.Context, packet []byte) (uint32, error) {
		calls++
		switch packet[3] {
		case 10:
			ticket++
			binary.LittleEndian.PutUint16(packet[20:], ticket)
		case 11:
			field = string(packet[20:])
		case 13:
			if field != "LutData" && field != "LutName" {
				t.Fatal("other field")
			}
		case 12:
			copy(packet[20:], append([]byte(p.Info().Name), 0))
		}
		return uint32(len(packet)), nil
	}
	r, err := runNativeCandidate(context.Background(), "TARGET", p, false, ioctlFakeBackend{b, raw}, nil)
	if err != nil || r.Status != "name_confirmed" || r.SettingWrites != 37 || r.Upload == nil || r.Upload.BytesSent != 0 || r.Upload.BytesAcknowledged != 143748 || !r.Upload.NameConfirmed || !r.HandleClosed || calls != 44 || sessions[0].closes != 1 || sessions[0].active {
		t.Fatal(r, err)
	}
}

func TestBoundNativeCandidateRejectsChangedStateBeforeWrite(t *testing.T) {
	p := candidatePlan(t)
	for _, kind := range []string{"firmware", "old-name", "serial", "hash", "expired"} {
		b, _, s := selectionFixture("TARGET")
		e := upload.Expectation{Serial: "TARGET", PackedSHA256: p.Snapshot().SHA256, Firmware: "MOCK device 0", PreviousLUT: "MOCK device 0", ExpiresAt: time.Now().Add(time.Minute)}
		switch kind {
		case "firmware":
			e.Firmware = "different"
		case "old-name":
			e.PreviousLUT = "different"
		case "serial":
			e.Serial = "OTHER"
		case "hash":
			e.PackedSHA256 = "bad"
		case "expired":
			e.ExpiresAt = time.Now().Add(-time.Second)
		}
		r, err := runBoundNativeCandidate(context.Background(), "TARGET", p, false, b, nil, &e)
		if err == nil || r.SettingWrites != 0 || r.Upload != nil {
			t.Fatal(kind, r, err)
		}
		if s[0].active {
			t.Fatal("unclosed rejected session")
		}
	}
	if r, err := RunNativeUploadTest(context.Background(), "TARGET", p, upload.Expectation{}, nil); err == nil || r.Selection != nil || r.SettingWrites != 0 {
		t.Fatal(err)
	}
}
