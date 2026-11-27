package metadata

import (
	"context"
	"errors"
	"testing"
)

func TestOutputWriterRejectsConvertersSetupAndUnknownProcessState(t *testing.T) {
	for _, names := range [][]string{{"Blackmagic Converters Setup.exe"}, {"other.exe", "BLACKMAGIC CONVERTERS SETUP.EXE"}} {
		err := checkOutputWriter(context.Background(), func() ([]string, error) { return names, nil })
		if !errors.Is(err, ErrOutputWriterConflict) || ErrorStatus(err) != "busy" {
			t.Fatalf("open Setup accepted: %v", err)
		}
	}
	if err := checkOutputWriter(context.Background(), func() ([]string, error) {
		return nil, errors.New("snapshot unavailable")
	}); err == nil {
		t.Fatal("unknown process state accepted")
	}
	if err := checkOutputWriter(context.Background(), func() ([]string, error) {
		return []string{"LUTManager.exe", "Other Setup.exe"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := checkOutputWriter(ctx, func() ([]string, error) {
		t.Fatal("enumeration after cancellation")
		return nil, nil
	}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
