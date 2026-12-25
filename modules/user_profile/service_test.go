package userprofile

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type memProfileRepo struct {
	profiles map[uuid.UUID]UserProfile
}

func (r *memProfileRepo) GetProfileByUserID(userID uuid.UUID) (UserProfile, error) {
	prof, ok := r.profiles[userID]
	if !ok {
		return UserProfile{}, gorm.ErrRecordNotFound
	}
	return prof, nil
}

func (r *memProfileRepo) Create(profile UserProfile) (UserProfile, error) {
	r.profiles[profile.UserID] = profile
	return profile, nil
}

func (r *memProfileRepo) Update(profile UserProfile) (UserProfile, error) {
	r.profiles[profile.UserID] = profile
	return profile, nil
}

func TestDeleteAvatar(t *testing.T) {
	userID := uuid.New()
	avatar := "/uploads/avatars/sample.png"
	repo := &memProfileRepo{
		profiles: map[uuid.UUID]UserProfile{
			userID: {
				ID:        1,
				UserID:    userID,
				FirstName: "Andri",
				AvatarURL: &avatar,
			},
		},
	}
	svc := NewService(repo)

	updated, prev, err := svc.DeleteAvatar(userID)
	if err != nil {
		t.Fatalf("DeleteAvatar failed: %v", err)
	}
	if prev != avatar {
		t.Fatalf("expected prev avatar %q, got %q", avatar, prev)
	}
	if updated.AvatarURL != nil {
		t.Fatalf("expected AvatarURL nil after delete, got %v", *updated.AvatarURL)
	}

	// Second call on already-empty avatar should be a safe no-op
	updated2, prev2, err := svc.DeleteAvatar(userID)
	if err != nil {
		t.Fatalf("second DeleteAvatar failed: %v", err)
	}
	if prev2 != "" || updated2.AvatarURL != nil {
		t.Fatalf("expected empty prev and nil AvatarURL, got prev=%q avatar=%v", prev2, updated2.AvatarURL)
	}

	// Missing profile returns gorm.ErrRecordNotFound wrapped
	if _, _, err := svc.DeleteAvatar(uuid.New()); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expected ErrRecordNotFound, got %v", err)
	}
}
