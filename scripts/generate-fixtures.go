//go:build ignore

// Run with: go run scripts/generate-fixtures.go
// Generates synthetic software fixtures only; never opens a USB device.
package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"lutmanager/internal/testfixture"
)

func main() {
	if err := generate(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func generate() error {
	dir := filepath.Join("testdata", "generated")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	for name, text := range map[string]string{"identity-33.cube": testfixture.Identity33(), "invalid-size-17.cube": "LUT_3D_SIZE 17\n", "incomplete-33.cube": "LUT_3D_SIZE 33\n0 0 0\n"} {
		path := filepath.Join(dir, name)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if os.IsExist(err) {
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			if !bytes.Equal(data, []byte(text)) {
				return fmt.Errorf("refusing to overwrite changed fixture %s", path)
			}
			continue
		}
		if err != nil {
			return err
		}
		_, writeErr := f.WriteString(text)
		closeErr := f.Close()
		if writeErr != nil {
			return writeErr
		}
		if closeErr != nil {
			return closeErr
		}
		fmt.Println(path)
	}
	return nil
}
