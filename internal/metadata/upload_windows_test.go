//go:build windows

package metadata

import (
	"context"
	"errors"
	"lutmanager/internal/upload"
	"testing"
	"time"
)

func TestNativePhysicalGatePreventsIOCTLEvenWithNoHandle(t *testing.T) {
	s := &nativeSession{}
	if n, err := s.candidateIOCTL(context.Background(), nil); n != 0 || !errors.Is(err, ErrPhysicalUploadLocked) {
		t.Fatal(n, err)
	}
}

func TestNativeSessionNeedsBoundGrantAndReleasesIt(t *testing.T) {
	s := &nativeSession{handle: 1, lock: 1} // Fake handles; no OS call is made.
	p := candidatePlan(t)
	expected := upload.Expectation{Serial: "TARGET", PackedSHA256: p.Snapshot().SHA256, Firmware: "MOCK", ExpiresAt: time.Now().Add(time.Minute)}
	if _, err := s.candidateIOCTL(context.Background(), nil); !errors.Is(err, ErrPhysicalUploadLocked) {
		t.Fatal("ordinary session unlocked", err)
	}
	release, err := s.authorizeCandidate(context.Background(), "TARGET", p, expected)
	if !PhysicalUploadEnabled() {
		if !errors.Is(err, ErrPhysicalUploadLocked) || s.candidateAllowed {
			t.Fatal(err)
		}
		return
	}
	if err != nil || !s.candidateAllowed {
		t.Fatal(err)
	}
	release()
	if s.candidateAllowed {
		t.Fatal("grant survived release")
	}
	expected.Serial = "OTHER"
	if _, err = s.authorizeCandidate(context.Background(), "TARGET", p, expected); err == nil || s.candidateAllowed {
		t.Fatal("mismatched expectation authorized")
	}
}
