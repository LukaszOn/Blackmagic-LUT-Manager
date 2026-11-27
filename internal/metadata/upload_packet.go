package metadata

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"lutmanager/internal/upload"
)

// A second, plan-bound boundary; the ordinary metadata allowlist is unchanged.
// Every packet must be the next exact frame of the validated LUT transaction.
type candidatePackets struct {
	plan          upload.Snapshot
	step          int
	ticket        uint16
	failed        bool
	call          func(context.Context, []byte) (uint32, error)
	writeAttempts int
}

func (p *candidatePackets) expected() (upload.Request, error) {
	if p.failed || p.step >= 44 {
		return upload.Request{}, errors.New("The LUT upload session has ended or was interrupted")
	}
	r := upload.Request{Value: p.ticket}
	switch {
	case p.step == 0 || p.step == 38 || p.step == 41:
		r = upload.Request{Type: 0xc0, Code: 10, Length: 2}
	case p.step == 1:
		r.Type = 0x40
		r.Code = 11
		r.Payload = []byte("LutData")
	case p.step >= 2 && p.step <= 37:
		r.Type = 0x40
		r.Code = 13
		offset := (p.step - 2) * upload.ChunkBytes
		r.Payload = p.plan.Data[offset:min(offset+upload.ChunkBytes, len(p.plan.Data))]
	case p.step == 39 || p.step == 42:
		r.Type = 0x40
		r.Code = 11
		r.Payload = []byte("LutName")
	case p.step == 40:
		r.Type = 0x40
		r.Code = 13
		r.Payload = []byte(p.plan.Name)
	case p.step == 43:
		r.Type = 0xc0
		r.Code = 12
		r.Length = 255
	}
	if len(r.Payload) > 0 {
		r.Length = uint16(len(r.Payload))
	}
	return r, nil
}
func (p *candidatePackets) control(ctx context.Context, r upload.Request) (upload.Reply, error) {
	want, err := p.expected()
	if err != nil {
		return upload.Reply{}, err
	}
	if r.Type != want.Type || r.Code != want.Code || r.Value != want.Value || r.Index != 0 || r.Length != want.Length || !bytes.Equal(r.Payload, want.Payload) {
		p.failed = true
		return upload.Reply{}, errors.New("The packet does not match the next step of the prepared LUT upload")
	}
	if err := ctx.Err(); err != nil {
		p.failed = true
		return upload.Reply{}, err
	}
	b := make([]byte, headerSize+int(r.Length))
	b[0], b[1], b[2], b[3] = r.Type>>7, (r.Type>>5)&3, r.Type&31, r.Code
	binary.LittleEndian.PutUint16(b[4:], r.Value)
	binary.LittleEndian.PutUint16(b[8:], r.Length)
	copy(b[headerSize:], r.Payload)
	if r.Code == 13 {
		p.writeAttempts++
	}
	n, err := p.call(ctx, b)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		p.failed = true
		return upload.Reply{}, err
	}
	if int(n) != len(b) {
		p.failed = true
		return upload.Reply{}, fmt.Errorf("Rozmiar odpowiedzi sterownika %d zamiast %d", n, len(b))
	}
	reply := upload.Reply{Transferred: int(r.Length), CountEvidence: upload.DriverBufferCount}
	if r.Type&0x80 != 0 {
		reply.Data = append([]byte(nil), b[headerSize:]...)
		if r.Code == 10 {
			p.ticket = binary.LittleEndian.Uint16(reply.Data)
		}
	}
	p.step++
	return reply, nil
}
