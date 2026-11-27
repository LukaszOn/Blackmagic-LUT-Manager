//go:build windows

package registry

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestEditDeleteProfilePreservesOtherBindingsAndRejectsStaleEditors(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	d := remember(t, s, "Monitor", "SERIAL-A")
	p, err := s.CreateProfile(ctx, "SDR", "SDR", d.Alias, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateProfile(ctx, "Other", "HDR", d.Alias, strings.Repeat("b", 64))
	if err != nil {
		t.Fatal(err)
	}
	version := p.UpdatedAt.Format(time.RFC3339Nano)
	before, _ := os.ReadFile(s.Path())
	if _, err := s.UpdateProfile(ctx, p.Name, version, "other", "SDR", d.Alias, p.LUTSHA256); err == nil {
		t.Fatal("duplicate name accepted")
	}
	after, _ := os.ReadFile(s.Path())
	if string(before) != string(after) {
		t.Fatal("failed edit changed config")
	}
	edited, err := s.UpdateProfile(ctx, p.Name, version, "OLED PQ", "HDR", d.Alias, strings.Repeat("c", 64))
	if err != nil {
		t.Fatal(err)
	}
	if edited.CreatedAt != p.CreatedAt || edited.Label != "HDR" || edited.LUTSHA256 == p.LUTSHA256 {
		t.Fatal(edited)
	}
	if err := s.DeleteProfile(ctx, edited.Name, version); err == nil {
		t.Fatal("stale deletion accepted")
	}
	if _, err := s.UpdateProfile(ctx, edited.Name, version, "Stale", "SDR", d.Alias, p.LUTSHA256); err == nil {
		t.Fatal("stale edit accepted")
	}
	if err := s.DeleteProfile(ctx, edited.Name, edited.UpdatedAt.Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	list, err := s.Profiles(ctx)
	if err != nil || len(list) != 1 || list[0].Profile != other {
		t.Fatalf("%v %v", list, err)
	}
	devices, _ := s.List(ctx)
	if len(devices) != 1 || devices[0] != d {
		t.Fatal("devices changed")
	}
}

func TestDiscoveredNamesAreUniqueAndAliasesSurviveRediscovery(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	a, err := s.RememberDiscovered(ctx, "SERIAL-A", "BiDirectional 12G")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.RememberDiscovered(ctx, "SERIAL-B", "BiDirectional 12G")
	if err != nil {
		t.Fatal(err)
	}
	if a.Alias == b.Alias {
		t.Fatal("name collision")
	}
	if _, err = s.Rename(ctx, a.Alias, "OLED"); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(s.Path())
	again, err := s.RememberDiscovered(ctx, a.Serial, "Changed name")
	if err != nil || again.Alias != "OLED" {
		t.Fatal(again, err)
	}
	after, _ := os.ReadFile(s.Path())
	if string(before) != string(after) {
		t.Fatal("rediscovery rewrote config")
	}
}
