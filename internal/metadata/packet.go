package metadata

import (
	"encoding/binary"
	"fmt"
)

const controlIOCTL = 0x222080
const apiVersionIOCTL = 0x222000
const headerSize = 20

// Wire layout independently derived from the installed DLL and driver.
// Evidence, hashes and RVA offsets: docs/windows-transport-research.md.
func encodePacket(req Request) ([]byte, error) {
	if err := validateRequest(req); err != nil {
		return nil, err
	}
	b := make([]byte, headerSize+int(req.Length))
	b[0], b[1], b[2], b[3] = req.Type>>7, (req.Type>>5)&3, req.Type&31, req.Code
	binary.LittleEndian.PutUint16(b[4:6], req.Value)
	// wIndex is always zero. Bytes 10..19 are zero and are not interpreted
	// by the inspected driver control handler. Do not invent timeout fields.
	binary.LittleEndian.PutUint16(b[8:10], req.Length)
	copy(b[headerSize:], req.Payload)
	return b, nil
}

func decodePacket(req Request, b []byte, returned uint32) ([]byte, error) {
	if len(b) != headerSize+int(req.Length) || int(returned) != len(b) {
		return nil, fmt.Errorf("driver response length %d, expected %d", returned, headerSize+int(req.Length))
	}
	// This driver reports the requested length, not the USB short-packet length.
	// Keep that limitation visible: zero padding must not count as LUT validation.
	if req.Type&0x80 == 0 {
		return nil, nil
	}
	return append([]byte(nil), b[headerSize:]...), nil
}
