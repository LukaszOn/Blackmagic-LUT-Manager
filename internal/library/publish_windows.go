//go:build windows

package library

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Unlike os.Rename on Windows, MoveFileW cannot replace an existing target.
// Temp and destination are in the same directory (no cross-volume copy).
// https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-movefilew
func moveNoReplace(source, destination string) error {
	fromPath, err := extendedPath(source)
	if err != nil {
		return err
	}
	toPath, err := extendedPath(destination)
	if err != nil {
		return err
	}
	from, err := syscall.UTF16PtrFromString(fromPath)
	if err != nil {
		return err
	}
	to, err := syscall.UTF16PtrFromString(toPath)
	if err != nil {
		return err
	}
	if err := syscall.MoveFile(from, to); err != nil {
		return &os.LinkError{Op: "publish", Old: source, New: destination, Err: err}
	}
	return nil
}

// Direct Win32 calls do not receive Go's automatic extended-length path handling.
func extendedPath(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(absolute, `\\?\`) {
		return absolute, nil
	}
	if strings.HasPrefix(absolute, `\\`) {
		return `\\?\UNC\` + absolute[2:], nil
	}
	return `\\?\` + absolute, nil
}
