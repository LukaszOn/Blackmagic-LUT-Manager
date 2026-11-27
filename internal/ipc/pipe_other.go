//go:build !windows

package ipc

import (
	"context"
	"errors"
)

func Call(context.Context, string, Request) (Response, error) {
	return Response{}, errors.New("IPC requires Windows")
}
