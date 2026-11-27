package startup

import (
	"fmt"
	"golang.org/x/sys/windows/registry"
	"testing"
	"time"
)

func TestStartupIsOptInAndPreservesForeignEntry(t *testing.T) {
	// Isolated key: this test never touches Windows' real Run key.
	path := fmt.Sprintf(`Software\LUTManagerTests\Startup-%d`, time.Now().UnixNano())
	defer registry.DeleteKey(registry.CURRENT_USER, path)
	exe := `C:\Test Folder\LUTManager.exe`
	if on, err := statusAt(path, exe); err != nil || on {
		t.Fatal(on, err)
	}
	if err := setAt(path, exe, true); err != nil {
		t.Fatal(err)
	}
	if on, err := statusAt(path, exe); err != nil || !on {
		t.Fatal(on, err)
	}
	if err := setAt(path, `C:\Other\LUTManager.exe`, false); err == nil {
		t.Fatal("removed foreign startup")
	}
	if err := setAt(path, exe, false); err != nil {
		t.Fatal(err)
	}
	if on, err := statusAt(path, exe); err != nil || on {
		t.Fatal(on, err)
	}
	if _, err := Command(`relative.exe`); err == nil {
		t.Fatal("relative path")
	}
}
