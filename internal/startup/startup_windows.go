// Package startup manages only the current user's opt-in LUT Manager Run entry.
package startup

import (
	"errors"
	"fmt"
	"golang.org/x/sys/windows/registry"
	"path/filepath"
	"strings"
)

const keyPath = `Software\Microsoft\Windows\CurrentVersion\Run`
const valueName = "LUTManager"

func Command(exe string) (string, error) {
	if !filepath.IsAbs(exe) || strings.ContainsAny(exe, "\"\r\n\x00") {
		return "", errors.New("invalid executable path")
	}
	return `"` + exe + `" gui --background`, nil
}
func Status(exe string) (bool, error)    { return statusAt(keyPath, exe) }
func Set(exe string, enabled bool) error { return setAt(keyPath, exe, enabled) }
func statusAt(path, exe string) (bool, error) {
	expected, err := Command(exe)
	if err != nil {
		return false, err
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer k.Close()
	value, _, err := k.GetStringValue(valueName)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !strings.EqualFold(value, expected) {
		return false, fmt.Errorf("wpis autostartu wskazuje inną lokalizację; nie został zmieniony: %s", value)
	}
	return true, nil
}
func setAt(path, exe string, enabled bool) error {
	active, err := statusAt(path, exe)
	if err != nil {
		return err
	}
	if active == enabled {
		return nil
	}
	command, err := Command(exe)
	if err != nil {
		return err
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if enabled {
		return k.SetStringValue(valueName, command)
	}
	return k.DeleteValue(valueName)
}
