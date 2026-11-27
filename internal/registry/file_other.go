//go:build !windows

package registry

import (
	"context"
	"errors"
	"os"
)

// This Windows application does not promise portable registry writes.
func lock(context.Context, string) (func() error, error) {
	return nil, errors.New("registry writes require Windows")
}
func replace(string, string) error             { return errors.New("registry writes require Windows") }
func openConfig(path string) (*os.File, error) { return os.Open(path) }
