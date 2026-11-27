//go:build windows

package probe

import (
	"encoding/binary"
	"errors"
	"reflect"
	"syscall"
	"testing"
	"unicode/utf16"
)

func TestDecodeWindowsMultiSZ(t *testing.T) {
	words := utf16.Encode([]rune("Monitor Łódź\x00USB#path\x00\x00ignored\x00"))
	data := make([]byte, len(words)*2)
	for i, word := range words {
		binary.LittleEndian.PutUint16(data[i*2:], word)
	}
	if got := multiString(data); !reflect.DeepEqual(got, []string{"Monitor Łódź", "USB#path"}) {
		t.Fatal(got)
	}
	if firstString(nil) != "" {
		t.Fatal("empty property")
	}
}

func TestPropertyBufferGrowthAndBounds(t *testing.T) {
	calls := 0
	data, err := readBuffer(func(b []byte, required *uint32) (uintptr, error) {
		calls++
		*required = 2048
		if len(b) < 2048 {
			return 0, syscall.ERROR_INSUFFICIENT_BUFFER
		}
		b[0] = 42
		return 1, nil
	})
	if err != nil || calls != 2 || len(data) != 2048 || data[0] != 42 {
		t.Fatalf("%v %d %d", err, calls, len(data))
	}
	_, err = readBuffer(func(b []byte, required *uint32) (uintptr, error) {
		*required = 2 << 20
		return 0, syscall.ERROR_INSUFFICIENT_BUFFER
	})
	if err == nil {
		t.Fatal("unbounded property allocation")
	}
	_, err = readBuffer(func(b []byte, required *uint32) (uintptr, error) { *required = uint32(len(b) + 1); return 1, nil })
	if err == nil {
		t.Fatal("accepted oversized successful result")
	}
	_, err = readBuffer(func(b []byte, required *uint32) (uintptr, error) { return 0, syscall.ERROR_ACCESS_DENIED })
	if !errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		t.Fatal(err)
	}
}
