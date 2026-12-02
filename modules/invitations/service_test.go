package invitations

import (
	"catatan-keuangan/modules/common"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestValidatePendingInvitation(t *testing.T) {
	groupA := uuid.New()
	groupB := uuid.New()
	now := time.Now()

	base := Invitation{
		ID:           uuid.New(),
		GroupID:      groupA,
		InviteeEmail: "budi@example.com",
		Status:       "pending",
		ExpiredAt:    now.Add(1 * time.Hour),
	}

	if err := validatePendingInvitation(base, nil, "BUDI@example.com", now); err != nil {
		t.Fatalf("expected case-insensitive email and nil expected group to succeed, got %v", err)
	}
	if err := validatePendingInvitation(base, &groupA, "budi@example.com", now); err != nil {
		t.Fatalf("expected matching group to succeed, got %v", err)
	}
	if err := validatePendingInvitation(base, &groupB, "budi@example.com", now); err == nil {
		t.Fatalf("expected mismatch group error")
	}

	accepted := base
	accepted.Status = "accepted"
	if err := validatePendingInvitation(accepted, nil, "budi@example.com", now); err == nil {
		t.Fatalf("expected error for non-pending status")
	}

	expired := base
	expired.ExpiredAt = now.Add(-1 * time.Minute)
	if err := validatePendingInvitation(expired, nil, "budi@example.com", now); err == nil {
		t.Fatalf("expected error for expired invitation")
	}

	if err := validatePendingInvitation(base, nil, "other@example.com", now); !errors.Is(err, common.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for wrong email, got %v", err)
	}
}
