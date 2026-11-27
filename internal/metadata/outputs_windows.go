//go:build windows

package metadata

import (
	"context"
	"time"
)

// Only the dedicated outputPackets transaction calls this method. Ordinary
// Control remains restricted to the original metadata allowlist.
func (s *nativeSession) outputPacket(ctx context.Context, b []byte) (uint32, error) {
	if len(b) >= headerSize && b[3] == 13 {
		if err := ensureOutputWriterAvailable(ctx); err != nil {
			return 0, err
		}
	}
	return s.ioctlWithLimit(ctx, controlIOCTL, b, b, 3*time.Second)
}
