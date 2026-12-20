package auth

import (
	"catatan-keuangan/modules/users"
	"context"
	"testing"

	"github.com/google/uuid"
)

type spyPendingInviteSync struct {
	calls     int
	lastUser  uuid.UUID
	lastEmail string
}

func (s *spyPendingInviteSync) SyncPendingInvitationNotifications(userID uuid.UUID, email string) {
	s.calls++
	s.lastUser = userID
	s.lastEmail = email
}

func TestRegisterTriggersPendingInvitationNotificationSync(t *testing.T) {
	userRepo := newVerifTestUserRepo()
	verifRepo := &memoryVerificationRepo{users: userRepo}
	spySync := &spyPendingInviteSync{}

	svc := NewService(userRepo, nil, nil, nil).
		WithEmailVerification(verifRepo, nil).
		WithPendingInvitationNotifier(spySync)

	created, err := svc.Register(context.Background(), users.UserRequest{
		Name:     "User Baru",
		Email:    "Baru@Example.com",
		Password: "password123",
	})
	if err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if spySync.calls != 1 || spySync.lastUser != created.ID || spySync.lastEmail != "baru@example.com" {
		t.Fatalf("expected SyncPendingInvitationNotifications call on register, got %+v", spySync)
	}
}
