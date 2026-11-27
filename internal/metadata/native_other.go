//go:build !windows

package metadata

import (
	"context"
	"fmt"
)

type nativeSession struct{}

func nativeErrorStatus(error) string { return "error" }

func openNative(context.Context, string) (*nativeSession, error) {
	return nil, fmt.Errorf("devices read requires Windows amd64")
}
func (*nativeSession) Close() error { return nil }
func (*nativeSession) APIVersion(context.Context) ([]uint32, error) {
	return nil, fmt.Errorf("Windows required")
}
func (*nativeSession) Control(context.Context, Request) ([]byte, error) {
	return nil, fmt.Errorf("Windows required")
}
func (*nativeSession) identityControl(context.Context, identityRequest) ([]byte, error) {
	return nil, fmt.Errorf("Windows required")
}
