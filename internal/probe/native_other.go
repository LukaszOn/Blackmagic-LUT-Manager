//go:build !windows

package probe

import (
	"context"
	"errors"
)

type Native struct{}

func (Native) Enumerate(context.Context) ([]Device, error) {
	return nil, errors.New("devices probe requires Windows")
}

func (Native) OpenMetadata(context.Context, string) error {
	return errors.New("devices probe requires Windows")
}
