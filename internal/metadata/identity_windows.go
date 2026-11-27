//go:build windows

package metadata

import (
	"context"
	"fmt"
	"os"
)

func (s *nativeSession) identityControl(ctx context.Context, r identityRequest) ([]byte, error) {
	b, err := encodeIdentityPacket(r)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(os.Stderr, "USB identity read: type=0x%02X request=%d value=0x%04X index=0x%04X length=%d\n", r.Type, r.Code, r.Value, r.Index, r.Length)
	n, err := s.ioctl(ctx, controlIOCTL, b, b)
	if err != nil {
		return nil, err
	}
	if int(n) != len(b) {
		return nil, fmt.Errorf("driver response length %d, expected %d", n, len(b))
	}
	return append([]byte(nil), b[headerSize:]...), nil
}
