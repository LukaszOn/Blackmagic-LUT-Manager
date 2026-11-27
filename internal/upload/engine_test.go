package upload

import (
	"bytes"
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

type fakeSession struct {
	target                       Target
	requests                     []Request
	ticket                       uint16
	field, name, readOverride    string
	data                         []byte
	failAt, shortAt, badTicketAt int
	closed                       int
	closeError                   error
	blockAt                      int
}

func sessionFixture() *fakeSession {
	return &fakeSession{target: Target{VID: 0x1edb, PID: 0xbe89, Serial: "A", Model: Model, Firmware: "MOCK", IdentityVerified: true, DriverVerified: true, Simulated: true}}
}
func (f *fakeSession) Inspect(ctx context.Context) (Target, error) { return f.target, ctx.Err() }
func (f *fakeSession) Close() error                                { f.closed++; return f.closeError }
func (f *fakeSession) Control(ctx context.Context, r Request) (Reply, error) {
	r.Payload = append([]byte(nil), r.Payload...)
	f.requests = append(f.requests, r)
	n := len(f.requests)
	if n == f.blockAt {
		<-ctx.Done()
		return Reply{}, ctx.Err()
	}
	if n == f.failAt {
		return Reply{}, errors.New("MOCK disconnected")
	}
	if r.Index != 0 {
		return Reply{}, errors.New("index must stay zero")
	}
	if n == f.shortAt {
		return Reply{Transferred: int(r.Length) - 1}, nil
	}
	if r.Type == 0xc0 && r.Code == 10 {
		if n == f.badTicketAt {
			return Reply{Data: []byte{1}, Transferred: 1}, nil
		}
		f.ticket++
		b := []byte{byte(f.ticket), byte(f.ticket >> 8)}
		return Reply{Data: b, Transferred: 2}, nil
	}
	if r.Type == 0x40 && r.Code == 11 && r.Value == f.ticket {
		f.field = string(r.Payload)
		return Reply{Transferred: len(r.Payload)}, nil
	}
	if r.Type == 0x40 && r.Code == 13 && r.Value == f.ticket {
		switch f.field {
		case "LutData":
			f.data = append(f.data, r.Payload...)
		case "LutName":
			f.name = string(r.Payload)
		default:
			return Reply{}, errors.New("wrong write field")
		}
		return Reply{Transferred: len(r.Payload)}, nil
	}
	if r.Type == 0xc0 && r.Code == 12 && r.Value == f.ticket && f.field == "LutName" {
		name := f.name
		if f.readOverride != "" {
			name = f.readOverride
		}
		b := append([]byte(name), 0)
		return Reply{Data: b, Transferred: len(b)}, nil
	}
	return Reply{}, errors.New("unexpected request")
}
func engineFixture(f *fakeSession) *Engine {
	return NewEngine(func(context.Context, string) (Session, error) { return f, nil })
}

func TestFullTransactionChunksTicketsProgressAndHonestVerification(t *testing.T) {
	f := sessionFixture()
	p := testPlan(t)
	var updates []Progress
	r, err := engineFixture(f).Run(context.Background(), "A", p, Options{}, func(p Progress) { updates = append(updates, p) })
	if err != nil || r.Mode != "simulation" || r.State != "name_confirmed" || !r.NameConfirmed || r.HardwareVerified || !r.HandleClosed || r.BytesSent != 143748 || r.ValueWriteAttempts != 37 || r.ControlAttempts != 44 || f.closed != 1 {
		t.Fatal(r, err)
	}
	if !bytes.Equal(f.data, p.data) || f.name != "monitor.cube" {
		t.Fatal("wrong bytes or name")
	}
	if len(f.requests) != 44 || f.requests[1].Type != 0x40 || f.requests[1].Code != 11 || string(f.requests[1].Payload) != "LutData" {
		t.Fatal("wrong prefix")
	}
	for i := 0; i < 36; i++ {
		req := f.requests[2+i]
		want := 4096
		if i == 35 {
			want = 388
		}
		if req.Type != 0x40 || req.Code != 13 || req.Value != 1 || int(req.Length) != want || len(req.Payload) != want {
			t.Fatal(i, req)
		}
	}
	if string(f.requests[39].Payload) != "LutName" || f.requests[40].Value != 2 || string(f.requests[40].Payload) != "monitor.cube" || f.requests[43].Value != 3 || f.requests[43].Length != 255 {
		t.Fatal("wrong name/readback transaction")
	}
	last := -1
	for _, p := range updates {
		if p.Percent < last || p.Percent > 100 || p.Sent > p.Total {
			t.Fatal(p)
		}
		last = p.Percent
	}
	if updates[len(updates)-1].Percent != 100 {
		t.Fatal(updates)
	}
}

func TestStopAtEveryFailedTransferAndNeverRetry(t *testing.T) {
	p := testPlan(t)
	for failure := 1; failure <= 44; failure++ {
		f := sessionFixture()
		f.failAt = failure
		r, err := engineFixture(f).Run(context.Background(), "A", p, Options{}, nil)
		if err == nil || len(f.requests) != failure || f.closed != 1 || !r.HandleClosed || r.NameConfirmed || r.HardwareVerified {
			t.Fatal(failure, r, err)
		}
		want := "error"
		if failure >= 3 {
			want = "unverified"
		}
		if r.State != want {
			t.Fatal(failure, r)
		}
	}
}

func TestShortTransferBadTicketMismatchCloseAndTimeout(t *testing.T) {
	p := testPlan(t)
	for _, kind := range []string{"short", "ticket", "mismatch", "close", "timeout", "late-ticket"} {
		t.Run(kind, func(t *testing.T) {
			f := sessionFixture()
			opts := Options{}
			switch kind {
			case "short":
				f.shortAt = 3
			case "ticket":
				f.badTicketAt = 1
			case "late-ticket":
				f.badTicketAt = 39
			case "mismatch":
				f.readOverride = "different.cube"
			case "close":
				f.closeError = errors.New("MOCK close failure")
			case "timeout":
				f.blockAt = 3
				opts.TransferTimeout = 10 * time.Millisecond
			}
			r, err := engineFixture(f).Run(context.Background(), "A", p, opts, nil)
			want := "unverified"
			if kind == "ticket" {
				want = "error"
			}
			if err == nil || r.State != want || r.HardwareVerified || f.closed != 1 {
				t.Fatal(r, err)
			}
			if kind == "timeout" && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(err)
			}
			if (kind == "short" || kind == "timeout") && (len(f.requests) != 3 || r.BytesSent != 0 || r.ValueWriteAttempts != 1) {
				t.Fatal(r)
			}
		})
	}
}

func TestTargetMustMatchBeforeFirstControlRequest(t *testing.T) {
	p := testPlan(t)
	for _, change := range []func(*Target){func(t *Target) { t.VID = 1 }, func(t *Target) { t.PID = 1 }, func(t *Target) { t.Serial = "B" }, func(t *Target) { t.Model = "Other" }, func(t *Target) { t.Firmware = "" }, func(t *Target) { t.IdentityVerified = false }, func(t *Target) { t.DriverVerified = false }} {
		f := sessionFixture()
		change(&f.target)
		r, err := engineFixture(f).Run(context.Background(), "A", p, Options{}, nil)
		if err == nil || len(f.requests) != 0 || r.ValueWriteAttempts != 0 || f.closed != 1 {
			t.Fatal(r, err)
		}
	}
	f := sessionFixture()
	if _, err := engineFixture(f).Run(context.Background(), "A", Plan{}, Options{}, nil); err == nil || f.closed != 0 {
		t.Fatal(err)
	}
}

type heldSession struct {
	*fakeSession
	entered, release chan struct{}
}

func TestCancelledBeforeStartAndFailedCloseBlockOpening(t *testing.T) {
	p := testPlan(t)
	opens := 0
	f := sessionFixture()
	f.closeError = errors.New("MOCK close failed")
	e := NewEngine(func(context.Context, string) (Session, error) { opens++; return f, nil })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r, err := e.Run(ctx, "A", p, Options{}, nil); !errors.Is(err, context.Canceled) || opens != 0 || r.ControlAttempts != 0 {
		t.Fatal(r, err)
	}
	if _, err := e.Run(context.Background(), "A", p, Options{}, nil); err == nil || opens != 1 {
		t.Fatal(err)
	}
	if r, err := e.Run(context.Background(), "A", p, Options{}, nil); err == nil || opens != 1 || r.ControlAttempts != 0 {
		t.Fatal("session reopened after failed close", r, err)
	}
}

func (s *heldSession) Inspect(ctx context.Context) (Target, error) {
	close(s.entered)
	select {
	case <-s.release:
		return s.target, nil
	case <-ctx.Done():
		return s.target, ctx.Err()
	}
}
func TestPerDeviceQueueCancellationAndIndependentDevices(t *testing.T) {
	p := testPlan(t)
	first := &heldSession{sessionFixture(), make(chan struct{}), make(chan struct{})}
	var aOpens atomic.Int32
	e := NewEngine(func(_ context.Context, serial string) (Session, error) {
		if serial == "A" {
			aOpens.Add(1)
			return first, nil
		}
		f := sessionFixture()
		f.target.Serial = serial
		return f, nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := e.Run(ctx, "A", p, Options{}, nil); done <- err }()
	select {
	case <-first.entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	queueCtx, cancelQueue := context.WithCancel(ctx)
	queued := make(chan error, 1)
	go func() {
		_, err := e.Run(queueCtx, "A", p, Options{}, func(p Progress) {
			if p.State == "queued" {
				cancelQueue()
			}
		})
		queued <- err
	}()
	select {
	case err := <-queued:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if aOpens.Load() != 1 {
		t.Fatal("second same-device session opened")
	}
	if r, err := e.Run(ctx, "B", p, Options{}, nil); err != nil || !r.NameConfirmed {
		t.Fatal("other device blocked", r, err)
	}
	close(first.release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
