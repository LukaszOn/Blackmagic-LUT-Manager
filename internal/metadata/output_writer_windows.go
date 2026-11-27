//go:build windows

package metadata

import (
	"context"
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

func ensureOutputWriterAvailable(ctx context.Context) error {
	return checkOutputWriter(ctx, func() ([]string, error) {
		h, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
		if err != nil {
			return nil, err
		}
		defer windows.CloseHandle(h)
		entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
		names := []string{}
		for err = windows.Process32First(h, &entry); err == nil; err = windows.Process32Next(h, &entry) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			names = append(names, windows.UTF16ToString(entry.ExeFile[:]))
		}
		if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
			return nil, err
		}
		return names, nil
	})
}
