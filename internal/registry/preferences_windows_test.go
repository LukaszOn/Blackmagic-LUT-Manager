package registry

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestPreferencesDefaultsPersistenceAndCorruption(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s, _ := New(root)
	p, err := s.Preferences(ctx)
	if err != nil || !p.AutoRefresh || p.CloseToTray {
		t.Fatalf("defaults: %+v %v", p, err)
	}
	if _, err = os.Stat(filepath.Join(root, "preferences.json")); !os.IsNotExist(err) {
		t.Fatal("read wrote preferences")
	}
	if err = s.SetPreferences(ctx, false, true); err != nil {
		t.Fatal(err)
	}
	again, _ := New(root)
	p, err = again.Preferences(ctx)
	if err != nil || p.AutoRefresh || !p.CloseToTray {
		t.Fatalf("reload: %+v %v", p, err)
	}
	for _, bad := range []string{`{"schema_version":2}`, `{"schema_version":1,"schema_version":1}`, `{"schema_version":1,"unexpected":true}`, `{broken`} {
		path := filepath.Join(root, "preferences.json")
		os.WriteFile(path, []byte(bad), 0600)
		if err = s.SetPreferences(ctx, true, false); err == nil {
			t.Fatal("overwrote invalid preferences")
		}
		actual, _ := os.ReadFile(path)
		if string(actual) != bad {
			t.Fatal("corruption changed")
		}
	}
}
