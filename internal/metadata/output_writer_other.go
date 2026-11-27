//go:build !windows

package metadata

import (
	"context"
	"errors"
)

func ensureOutputWriterAvailable(ctx context.Context) error {
	return errors.New("Wyjścia LUT wymagają sprawdzonego transportu Windows")
}
