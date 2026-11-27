package upload

import (
	"context"
	"testing"
	"time"
)

func TestSimulatorRunsExactProtocolAndCanBeCancelled(t *testing.T) {
	s := NewSimulator(0)
	e := NewEngine(s.Open)
	p := testPlan(t)
	r, err := e.Run(context.Background(), "DEMO", p, Options{}, nil)
	if err != nil || r.Mode != "simulation" || !r.NameConfirmed || s.Name("DEMO") != "monitor.cube" || s.Name("OTHER") != "" {
		t.Fatal(r, err)
	}
	// Matching names never justify skipping data: the actual LUT may differ.
	r, err = e.Run(context.Background(), "DEMO", p, Options{}, nil)
	if err != nil || r.ValueWriteAttempts != 37 || r.BytesSent != 143748 {
		t.Fatal("name caused upload skip", r, err)
	}
	s = NewSimulator(time.Second)
	e = NewEngine(s.Open)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, err = e.Run(ctx, "DEMO", p, Options{}, func(p Progress) {
		if p.State == "uploading" {
			cancel()
		}
	})
	if err == nil || r.State != "cancelled" || r.ValueWriteAttempts != 0 || s.Name("DEMO") != "" {
		t.Fatal(r, err)
	}
}
