package upload

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestExpectationBindsExactPlanSerialAndTime(t *testing.T) {
	p := testPlan(t)
	base := Expectation{Serial: "A", PackedSHA256: p.Snapshot().SHA256, Firmware: "MOCK", ExpiresAt: time.Now().Add(time.Minute)}
	if err := base.Validate(context.Background(), "A", p); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*Expectation){func(e *Expectation) { e.Serial = "B" }, func(e *Expectation) { e.PackedSHA256 = strings.Repeat("0", 64) }, func(e *Expectation) { e.Firmware = "" }, func(e *Expectation) { e.ExpiresAt = time.Now().Add(-time.Second) }, func(e *Expectation) { e.ExpiresAt = time.Now().Add(time.Hour) }} {
		e := base
		mutate(&e)
		if err := e.Validate(context.Background(), "A", p); err == nil {
			t.Fatal("invalid expectation accepted", e)
		}
	}
}
