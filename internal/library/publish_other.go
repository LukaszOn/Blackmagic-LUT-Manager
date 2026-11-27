//go:build !windows

package library

import "os"

func moveNoReplace(source, destination string) error {
	// Link creation is atomic and fails if destination exists. publish removes the
	// temporary name in its defer; this keeps the portable test backend simple.
	return os.Link(source, destination)
}
