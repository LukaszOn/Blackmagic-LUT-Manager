//go:build windows

package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
)

func TestProfileMigrationAndAliasRename(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	d := remember(t, s, "Original", "SERIAL-A")
	// Exact legacy layout, without a profiles field.
	legacy, err := json.Marshal(struct {
		Version int      `json:"schema_version"`
		Devices []Device `json:"devices"`
	}{1, []Device{d}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Path(), legacy, 0600); err != nil {
		t.Fatal(err)
	}
	if list, err := s.Profiles(ctx); err != nil || len(list) != 0 {
		t.Fatalf("%v %v", list, err)
	}
	if _, err := s.Resolve(ctx, "Original"); err != nil {
		t.Fatal(err)
	}
	unchanged, _ := os.ReadFile(s.Path())
	if !bytes.Equal(unchanged, legacy) {
		t.Fatal("read migrated on disk")
	}
	if _, err := os.Stat(s.Path() + ".bak"); !os.IsNotExist(err) {
		t.Fatal("read wrote backup")
	}
	p, err := s.CreateProfile(ctx, "SDR monitor", "SDR", d.Alias, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	backup, _ := os.ReadFile(s.Path() + ".bak")
	if !bytes.Equal(backup, legacy) {
		t.Fatal("legacy backup not preserved")
	}
	raw, _ := os.ReadFile(s.Path())
	var current Config
	if err := json.Unmarshal(raw, &current); err != nil || current.SchemaVersion != 2 || len(current.Profiles) != 1 || current.Devices[0] != d {
		t.Fatalf("%+v %v", current, err)
	}
	again, err := s.CreateProfile(ctx, "sdr MONITOR", "SDR", d.Alias, p.LUTSHA256)
	if err != nil || again != p {
		t.Fatalf("%+v %v", again, err)
	}
	after, _ := os.ReadFile(s.Path())
	if !bytes.Equal(raw, after) {
		t.Fatal("idempotent creation changed config")
	}
	if _, err := s.Rename(ctx, d.Alias, "New alias"); err != nil {
		t.Fatal(err)
	}
	reopened, _ := New(s.root)
	b, err := reopened.Profile(ctx, p.Name)
	if err != nil || b.Profile != p || b.Device.Serial != d.Serial || b.Device.Alias != "New alias" {
		t.Fatalf("%+v %v", b, err)
	}
}

func TestProfileConflictsAndCorruption(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	remember(t, s, "A", "SERIAL-A")
	remember(t, s, "B", "SERIAL-B")
	id := strings.Repeat("a", 64)
	if _, err := s.CreateProfile(ctx, "Monitor", "SDR", "A", id); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(s.Path())
	for _, input := range [][4]string{{"Monitor", "HDR", "A", id}, {"monitor", "SDR", "B", id}, {"Monitor", "SDR", "A", strings.Repeat("b", 64)}, {"Other", "SDR", "missing", id}, {"Other", "hdr", "A", id}, {"Other", "SDR", "A", "../bad"}} {
		if _, err := s.CreateProfile(ctx, input[0], input[1], input[2], input[3]); err == nil {
			t.Fatalf("accepted %+v", input)
		}
		after, _ := os.ReadFile(s.Path())
		if !bytes.Equal(before, after) {
			t.Fatal("rejected operation changed file")
		}
	}
	for _, corrupt := range []func(*Config){
		func(c *Config) { c.SchemaVersion = 3 },
		func(c *Config) { c.Profiles[0].DeviceSerial = "MISSING" },
		func(c *Config) { p := c.Profiles[0]; p.Name = "MONITOR"; c.Profiles = append(c.Profiles, p) },
		func(c *Config) { c.Profiles[0].Label = "Auto" },
		func(c *Config) { c.Profiles = nil },
	} {
		var c Config
		if err := json.Unmarshal(before, &c); err != nil {
			t.Fatal(err)
		}
		corrupt(&c)
		raw, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(s.Path(), raw, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Profiles(ctx); err == nil {
			t.Fatal("corrupt config accepted")
		}
		if _, err := s.Rename(ctx, "A", "Renamed"); err == nil {
			t.Fatal("corrupt config overwritten")
		}
		after, _ := os.ReadFile(s.Path())
		if !bytes.Equal(raw, after) {
			t.Fatal("corrupt file modified")
		}
	}
}

func TestConcurrentProfilesAndDeviceChanges(t *testing.T) {
	s := testStore(t)
	remember(t, s, "A", "SERIAL-A")
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			_, err := s.CreateProfile(context.Background(), fmt.Sprintf("Profile %d", i), "SDR", "A", strings.Repeat("a", 64))
			errs <- err
		}(i)
		go func(i int) {
			defer wg.Done()
			_, err := s.Remember(context.Background(), fmt.Sprintf("Device %d", i), fmt.Sprintf("SERIAL-%d", i), "Synthetic device")
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	ps, err := s.Profiles(context.Background())
	if err != nil || len(ps) != 8 {
		t.Fatalf("%d %v", len(ps), err)
	}
	ds, err := s.List(context.Background())
	if err != nil || len(ds) != 9 {
		t.Fatalf("%d %v", len(ds), err)
	}
}
