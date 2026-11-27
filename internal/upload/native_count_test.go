package upload

import (
	"context"
	"testing"
)

type bufferCountSession struct{ *fakeSession }

func (s bufferCountSession) Control(ctx context.Context, r Request) (Reply, error) {
	reply, err := s.fakeSession.Control(ctx, r)
	reply.CountEvidence = DriverBufferCount
	return reply, err
}
func TestDriverBufferCountNeverBecomesConfirmedUSBBytes(t *testing.T) {
	f := bufferCountSession{sessionFixture()}
	f.target.Simulated = false
	e := NewEngine(func(context.Context, string) (Session, error) { return f, nil })
	r, err := e.Run(context.Background(), "A", testPlan(t), Options{}, nil)
	if err != nil || r.State != "name_confirmed" || r.BytesSent != 0 || r.BytesAcknowledged != 143748 || !r.NameConfirmed || r.HardwareVerified || !r.HandleClosed {
		t.Fatal(r, err)
	}
}

func TestDriverBufferCountStillStopsAtEveryActualFailure(t *testing.T) {
	for failure := 1; failure <= 44; failure++ {
		f := bufferCountSession{sessionFixture()}
		f.failAt = failure
		r, err := NewEngine(func(context.Context, string) (Session, error) { return f, nil }).Run(context.Background(), "A", testPlan(t), Options{}, nil)
		if err == nil || r.NameConfirmed || r.HardwareVerified || len(f.requests) != failure || !r.HandleClosed {
			t.Fatal(failure, r, err)
		}
		if failure >= 3 && r.State != "unverified" {
			t.Fatal(failure, r)
		}
	}
}
func TestPlanSnapshotIsIndependentAndRejectsMutation(t *testing.T) {
	p := testPlan(t)
	s := p.Snapshot()
	copyPlan, err := FromSnapshot(context.Background(), s)
	if err != nil || copyPlan.Info() != p.Info() {
		t.Fatal(err)
	}
	s.Data[0]++
	if p.Snapshot().SHA256 != copyPlan.Snapshot().SHA256 {
		t.Fatal("snapshot modified plan")
	}
	if _, err := FromSnapshot(context.Background(), s); err == nil {
		t.Fatal("mutation accepted")
	}
	s = p.Snapshot()
	s.Data = s.Data[:len(s.Data)-1]
	if _, err := FromSnapshot(context.Background(), s); err == nil {
		t.Fatal("truncated snapshot accepted")
	}
}
