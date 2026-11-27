package upload

import (
	"context"
	"lutmanager/internal/lut"
	"lutmanager/internal/testfixture"
	"strings"
	"testing"
)

func testPlan(t *testing.T) Plan {
	t.Helper()
	cube, err := lut.Parse(context.Background(), strings.NewReader(testfixture.Identity33()))
	if err != nil {
		t.Fatal(err)
	}
	p, err := Prepare(context.Background(), cube, "monitor.cube")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPlanSnapshotAndValidation(t *testing.T) {
	cube, err := lut.Parse(context.Background(), strings.NewReader(testfixture.Identity33()))
	if err != nil {
		t.Fatal(err)
	}
	p, err := Prepare(context.Background(), cube, "monitor.cube")
	if err != nil {
		t.Fatal(err)
	}
	cube.Points[0] = lut.RGB{1, 1, 1}
	if p.data[0] != 0 || p.Info().Bytes != 143748 || p.Info().Chunks != 36 || p.Info().HardwareVerified {
		t.Fatal(p.Info())
	}
	for _, name := range []string{"", "x\x00.cube", "../monitor.cube", `C:\monitor.cube`, strings.Repeat("ą", 32), " x.cube"} {
		if _, err := Prepare(context.Background(), cube, name); err == nil {
			t.Fatal("bad name accepted", name)
		}
	}
	if _, err := Prepare(context.Background(), nil, "x.cube"); err == nil {
		t.Fatal("nil cube accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Prepare(ctx, cube, "x.cube"); err == nil {
		t.Fatal("cancelled prepare accepted")
	}
}
