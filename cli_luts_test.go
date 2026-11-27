package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"lutmanager/internal/library"
	"lutmanager/internal/testfixture"
)

func TestLUTCLIValidateImportList(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "identity.cube")
	root := filepath.Join(dir, "catalogue")
	if err := os.WriteFile(source, []byte(testfixture.Identity33()), 0600); err != nil {
		t.Fatal(err)
	}
	call := func(args ...string) []byte {
		t.Helper()
		var out, errOut bytes.Buffer
		code := run(context.Background(), args, &out, &errOut)
		if code != 0 {
			t.Fatalf("%v: %d %s", args, code, errOut.String())
		}
		return out.Bytes()
	}
	var validation validationResult
	if err := json.Unmarshal(call("luts", "validate", "--file", source), &validation); err != nil {
		t.Fatal(err)
	}
	if validation.HardwareVerified || validation.CandidateBytes != 143748 || validation.PointCount != 35937 || validation.Status != "valid_file_hardware_unverified" {
		t.Fatal(validation)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("validation wrote catalogue")
	}
	var result library.ImportResult
	if err := json.Unmarshal(call("luts", "import", "--file", source, "--alias", "LG OLED", "--library-dir", root), &result); err != nil {
		t.Fatal(err)
	}
	if result.HardwareVerified || result.AlreadyPresent || result.Entry.SHA256 != validation.SourceSHA256 {
		t.Fatal(result)
	}
	var entries []library.Entry
	if err := json.Unmarshal(call("luts", "list", "--library-dir", root), &entries); err != nil || len(entries) != 1 || entries[0].Alias != "LG OLED" {
		t.Fatal(entries, err)
	}
}

func TestLUTCLIRejectsMalformedCommandsAndFiles(t *testing.T) {
	for _, args := range [][]string{{"luts"}, {"luts", "apply"}, {"luts", "validate"}, {"luts", "import", "--file", "x.cube", "extra"}, {"luts", "list", "--file", "x.cube"}, {"luts", "validate", "--file", "x.cube", "--upload"}} {
		var out, errOut bytes.Buffer
		if code := run(context.Background(), args, &out, &errOut); code != 2 || out.Len() != 0 {
			t.Fatalf("%v: %d %s", args, code, out.String())
		}
	}
	path := filepath.Join(t.TempDir(), "invalid.cube")
	if err := os.WriteFile(path, []byte("LUT_3D_SIZE 17\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := run(context.Background(), []string{"luts", "validate", "--file", path}, &out, &errOut); code != 1 || out.Len() != 0 {
		t.Fatal(code, out.String())
	}
}

func TestLUTCLICancelledBeforeImport(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out, errOut bytes.Buffer
	if code := run(ctx, []string{"luts", "import", "--file", "never.cube"}, &out, &errOut); code != 3 {
		t.Fatal(code, errOut.String())
	}
}
