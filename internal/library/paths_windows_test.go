//go:build windows

package library

import (
	"path/filepath"
	"testing"
)

func TestDefaultRootUsesLocalAppData(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LocalAppData", dir)
	root, err := DefaultRoot()
	if err != nil || root != filepath.Join(dir, "LUTManager") {
		t.Fatal(root, err)
	}
	t.Setenv("LocalAppData", "relative")
	if _, err := DefaultRoot(); err == nil {
		t.Fatal("accepted relative application data directory")
	}
}

func TestExtendedWindowsPaths(t *testing.T) {
	for source, want := range map[string]string{`C:\Library\file.cube`: `\\?\C:\Library\file.cube`, `\\server\share\file.cube`: `\\?\UNC\server\share\file.cube`, `\\?\C:\Library\file.cube`: `\\?\C:\Library\file.cube`} {
		got, err := extendedPath(source)
		if err != nil || got != want {
			t.Fatalf("%s -> %s (%v), want %s", source, got, err, want)
		}
	}
}
