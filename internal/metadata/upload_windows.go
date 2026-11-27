//go:build windows

package metadata

import (
	"context"
	"lutmanager/internal/upload"
	"time"
)

// Second gate at the driver boundary: ordinary metadata sessions remain locked.
func (s *nativeSession) candidateIOCTL(ctx context.Context, packet []byte) (uint32, error) {
	if !physicalUploadEnabled || !s.candidateAllowed {
		return 0, ErrPhysicalUploadLocked
	}
	return s.ioctlWithLimit(ctx, controlIOCTL, packet, packet, 10*time.Second)
}

// Only the bound operation may unlock this retained session after verifying
// identity and metadata. Ordinary read sessions never receive this grant.
func (s *nativeSession) authorizeCandidate(ctx context.Context, serial string, plan upload.Plan, expected upload.Expectation) (func(), error) {
	if !physicalUploadEnabled || s.handle == 0 || s.lock == 0 {
		return nil, ErrPhysicalUploadLocked
	}
	if err := expected.Validate(ctx, serial, plan); err != nil {
		return nil, err
	}
	s.candidateAllowed = true
	return func() { s.candidateAllowed = false }, nil
}
