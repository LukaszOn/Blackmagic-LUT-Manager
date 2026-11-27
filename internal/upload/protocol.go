package upload

import (
	"bytes"
	"encoding/binary"
	"errors"
	"unicode"
	"unicode/utf8"
)

type transfer func(Request) (Reply, error)

// Only two write selectors exist. No reset, configuration, firmware, output
// enable or general-purpose settings write is exposed by this package.
func selectField(call transfer, field string) (uint16, error) {
	if field != "LutData" && field != "LutName" {
		return 0, errors.New("Pole poza zakresem zapisu LUT")
	}
	reply, err := call(Request{Type: 0xc0, Code: 10, Length: 2})
	if err != nil {
		return 0, err
	}
	if len(reply.Data) != 2 {
		return 0, errors.New("Invalid LUT ticket")
	}
	ticket := binary.LittleEndian.Uint16(reply.Data)
	_, err = call(Request{Type: 0x40, Code: 11, Value: ticket, Length: uint16(len(field)), Payload: []byte(field)})
	return ticket, err
}
func sendField(call transfer, field string, data []byte, sent func(int, Reply)) error {
	ticket, err := selectField(call, field)
	if err != nil {
		return err
	}
	for offset := 0; offset < len(data); offset += ChunkBytes {
		end := min(offset+ChunkBytes, len(data))
		chunk := data[offset:end]
		reply, err := call(Request{Type: 0x40, Code: 13, Value: ticket, Length: uint16(len(chunk)), Payload: chunk})
		if err != nil {
			return err
		}
		if sent != nil {
			sent(len(chunk), reply)
		}
	}
	return nil
}
func readName(call transfer) (string, error) {
	ticket, err := selectField(call, "LutName")
	if err != nil {
		return "", err
	}
	reply, err := call(Request{Type: 0xc0, Code: 12, Value: ticket, Length: 255})
	if err != nil {
		return "", err
	}
	b := reply.Data
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	} else if len(b) == 255 {
		return "", errors.New("The LUT name may be truncated")
	}
	if !utf8.Valid(b) {
		return "", errors.New("The LUT name is not valid UTF-8")
	}
	for _, c := range string(b) {
		if unicode.IsControl(c) {
			return "", errors.New("Niepoprawna nazwa LUT-a")
		}
	}
	return string(b), nil
}
