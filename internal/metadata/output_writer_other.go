//go:build !windows

package metadata

import (
	"context"
	"errors"
)

func ensureOutputWriterAvailable(ctx context.Context) error {
	return errors.New("LUT outputs require the supported Windows transport")
}
