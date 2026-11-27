//go:build windows

package profiles

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lutmanager/internal/library"
	"lutmanager/internal/registry"
	"lutmanager/internal/testfixture"
)

func fixture(t *testing.T) (Service, library.ImportResult) {
	t.Helper()
	root := t.TempDir()
	store, err := registry.New(filepath.Join(root, "config"))
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.New(filepath.Join(root, "library"))
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "synthetic.cube")
	if err := os.WriteFile(source, []byte(testfixture.Identity33()), 0600); err != nil {
		t.Fatal(err)
	}
	lut, err := lib.Import(context.Background(), source, "")
	if err != nil {
		t.Fatal(err)
	}
	return Service{store, lib}, lut
}

func TestEditReplacesOnlyBindingAndKeepsBothLUTFiles(t *testing.T) {
	s, first := fixture(t)
	ctx := context.Background()
	d, err := s.Store.Remember(ctx, "Monitor", "SERIAL", "Synthetic 12G")
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Create(ctx, "SDR", "SDR", d.Alias, first.Entry.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "replacement.cube")
	if err := os.WriteFile(file, []byte(testfixture.Identity33()+"\n# replacement\n"), 0600); err != nil {
		t.Fatal(err)
	}
	second, err := s.Library.Import(ctx, file, "Replacement")
	if err != nil {
		t.Fatal(err)
	}
	updated, err := s.Update(ctx, p.Name, p.UpdatedAt.Format(time.RFC3339Nano), "HDR PQ", "HDR", d.Alias, second.Entry.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	checked, err := s.Check(ctx, updated.Name)
	if err != nil || checked.LUT.SHA256 != second.Entry.SHA256 || checked.SettingWrites != 0 {
		t.Fatal(checked, err)
	}
	if err := s.Store.DeleteProfile(ctx, updated.Name, updated.UpdatedAt.Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{first.Entry.SHA256, second.Entry.SHA256} {
		if _, err := s.Library.Validate(ctx, id); err != nil {
			t.Fatal("deletion removed LUT", err)
		}
	}
}

func TestThreeSyntheticDeviceBindingsRemainDistinct(t *testing.T) {
	s, lut := fixture(t)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		alias, serial := fmt.Sprintf("Monitor %d", i), fmt.Sprintf("SYNTHETIC-%d", i)
		if _, err := s.Store.Remember(ctx, alias, serial, "Synthetic 12G"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Create(ctx, alias, "SDR", alias, lut.Entry.SHA256); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Store.Rename(ctx, "Monitor 1", "Renamed monitor"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		c, err := s.Check(ctx, fmt.Sprintf("Monitor %d", i))
		if err != nil {
			t.Fatal(err)
		}
		if c.Binding.Device.Serial != fmt.Sprintf("SYNTHETIC-%d", i) || c.LUT.SHA256 != lut.Entry.SHA256 || c.HardwareVerified || c.USBControlTransfers != 0 || c.SettingWrites != 0 || c.DeviceStatus != "not_checked" || c.Status != "local_profile_valid_device_unchecked" {
			t.Fatalf("%+v", c)
		}
		if i == 1 && c.Binding.Device.Alias != "Renamed monitor" {
			t.Fatal("stale alias")
		}
	}
}

func TestInvalidLUTNeverCreatesOrValidatesProfile(t *testing.T) {
	for _, remove := range []bool{false, true} {
		s, lut := fixture(t)
		ctx := context.Background()
		if _, err := s.Store.Remember(ctx, "Monitor", "SYNTHETIC", "Synthetic 12G"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Create(ctx, "Existing", "SDR", "Monitor", lut.Entry.SHA256); err != nil {
			t.Fatal(err)
		}
		before, _ := os.ReadFile(s.Store.Path())
		var err error
		if remove {
			err = os.Remove(lut.CubePath)
		} else {
			err = os.WriteFile(lut.CubePath, []byte("tampered"), 0600)
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Check(ctx, "Existing"); err == nil {
			t.Fatal("bad LUT validated")
		}
		if _, err := s.Create(ctx, "New", "SDR", "Monitor", lut.Entry.SHA256); err == nil {
			t.Fatal("bad LUT bound")
		}
		after, _ := os.ReadFile(s.Store.Path())
		if !bytes.Equal(before, after) {
			t.Fatal("failed validation modified config")
		}
	}
}

func TestProfileCancellationAndUnknownAliasDoNotCreateConfig(t *testing.T) {
	s, lut := fixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Create(ctx, "SDR", "SDR", "Missing", lut.Entry.SHA256); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := s.Check(ctx, "Missing"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := s.Create(context.Background(), "SDR", "SDR", "Missing", lut.Entry.SHA256); err == nil {
		t.Fatal("missing alias accepted")
	}
	if _, err := os.Stat(s.Store.Path()); !os.IsNotExist(err) {
		t.Fatal("failed creation wrote config")
	}
}
