package metadata

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
)

// Separate from the metadata/upload allowlists. Only these two labels and a
// single 00/01 value are admitted; no LUT data, name, reset or other setting.
type outputPackets struct {
	change             *OutputChange
	step               int
	ticket             uint16
	failed, authorized bool
	call               func(context.Context, []byte) (uint32, error)
}

func outputField(output string) (string, error) {
	switch output {
	case "hdmi":
		return "LutHdmiOutEnable", nil
	case "sdi":
		return "LutSdiOutEnable", nil
	default:
		return "", errors.New("Unknown LUT output")
	}
}

func (p *outputPackets) expected() (Request, error) {
	groups := 2
	if p.change != nil {
		groups = 5
	}
	if p.failed || p.step >= groups*3 {
		return Request{}, errors.New("The output transaction has ended or was interrupted")
	}
	group, phase := p.step/3, p.step%3
	write := p.change != nil && group == 2
	output := "hdmi"
	if group == 1 || group == 4 {
		output = "sdi"
	}
	if write {
		output = p.change.Output
	}
	field, err := outputField(output)
	if err != nil {
		return Request{}, err
	}
	switch phase {
	case 0:
		return Request{Type: 0xc0, Code: 10, Length: 2}, nil
	case 1:
		return Request{Type: 0x40, Code: 11, Value: p.ticket, Length: uint16(len(field)), Payload: []byte(field)}, nil
	default:
		if !write {
			return Request{Type: 0xc0, Code: 12, Value: p.ticket, Length: 1}, nil
		}
		if !p.authorized {
			return Request{}, errors.New("Could not confirm the current output state")
		}
		value := byte(0)
		if p.change.Enabled {
			value = 1
		}
		return Request{Type: 0x40, Code: 13, Value: p.ticket, Length: 1, Payload: []byte{value}}, nil
	}
}

func (p *outputPackets) Control(ctx context.Context, req Request) ([]byte, error) {
	want, err := p.expected()
	if err == nil && (req.Type != want.Type || req.Code != want.Code || req.Value != want.Value || req.Length != want.Length || !bytes.Equal(req.Payload, want.Payload)) {
		err = errors.New("The packet does not match the transaction for the selected LUT output")
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil && req.Code == 13 {
		err = p.change.Validate(ctx)
	}
	if err != nil {
		p.failed = true
		return nil, err
	}
	packet := make([]byte, headerSize+int(req.Length))
	packet[0], packet[1], packet[2], packet[3] = req.Type>>7, (req.Type>>5)&3, req.Type&31, req.Code
	binary.LittleEndian.PutUint16(packet[4:], req.Value)
	binary.LittleEndian.PutUint16(packet[8:], req.Length)
	copy(packet[headerSize:], req.Payload)
	if req.Type&0x80 != 0 {
		for i := headerSize; i < len(packet); i++ {
			packet[i] = 0xa5
		}
	}
	n, err := p.call(ctx, packet)
	if err == nil {
		err = ctx.Err()
	}
	if err == nil && int(n) != len(packet) {
		err = fmt.Errorf("Incomplete driver response buffer: %d", n)
	}
	if err != nil {
		p.failed = true
		return nil, err
	}
	p.step++
	if req.Type&0x80 == 0 {
		return nil, nil
	}
	data := append([]byte(nil), packet[headerSize:]...)
	if req.Code == 10 {
		p.ticket = binary.LittleEndian.Uint16(data)
	}
	return data, nil
}
