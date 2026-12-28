package auth

import (
	"catatan-keuangan/config"
	"catatan-keuangan/modules/users"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type rotatingMemRefreshRepo struct {
	mu     sync.Mutex
	byHash map[string]*RefreshToken
	byID   map[uuid.UUID]*RefreshToken
}

func newRotatingMemRefreshRepo() *rotatingMemRefreshRepo {
	return &rotatingMemRefreshRepo{
		byHash: make(map[string]*RefreshToken),
		byID:   make(map[uuid.UUID]*RefreshToken),
	}
}

func (r *rotatingMemRefreshRepo) Create(rt RefreshToken) (RefreshToken, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if rt.ID == uuid.Nil {
		rt.ID = uuid.New()
	}
	if rt.FamilyID == nil {
		fid := rt.ID
		rt.FamilyID = &fid
	}
	cp := rt
	r.byHash[cp.Token] = &cp
	r.byID[cp.ID] = &cp
	return cp, nil
}

func (r *rotatingMemRefreshRepo) Revoke(id uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if rt, ok := r.byID[id]; ok {
		now := time.Now()
		rt.RevokedAt = &now
	}
	return nil
}

func (r *rotatingMemRefreshRepo) RevokeAllByUserID(userID uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	for _, rt := range r.byID {
		if rt.UserID == userID && rt.RevokedAt == nil {
			rt.RevokedAt = &now
		}
	}
	return nil
}

func (r *rotatingMemRefreshRepo) RevokeFamily(familyID uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.revokeFamilyLocked(familyID, time.Now())
	return nil
}

func (r *rotatingMemRefreshRepo) revokeFamilyLocked(familyID uuid.UUID, now time.Time) {
	for _, rt := range r.byID {
		if rt.ID == familyID || (rt.FamilyID != nil && *rt.FamilyID == familyID) {
			if rt.RevokedAt == nil {
				rt.RevokedAt = &now
			}
		}
	}
}

func (r *rotatingMemRefreshRepo) FindValidByHash(hash string) (RefreshToken, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rt, ok := r.byHash[hash]
	if !ok || rt.RevokedAt != nil || !rt.ExpiresAt.After(time.Now()) {
		return RefreshToken{}, gorm.ErrRecordNotFound
	}
	return *rt, nil
}

func (r *rotatingMemRefreshRepo) Rotate(oldHash, newHash string, graceWindow time.Duration) (RotateResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	old, ok := r.byHash[oldHash]
	if !ok || !old.ExpiresAt.After(now) {
		return RotateResult{}, ErrInvalidRefreshToken
	}
	familyID := old.ID
	if old.FamilyID != nil && *old.FamilyID != uuid.Nil {
		familyID = *old.FamilyID
	}

	if old.UsedAt != nil {
		if graceWindow > 0 && now.Sub(*old.UsedAt) <= graceWindow && old.ReplacedByID != nil {
			if rep, exists := r.byID[*old.ReplacedByID]; exists && rep.RevokedAt == nil && rep.ExpiresAt.After(now) {
				return RotateResult{
					UserID:       old.UserID,
					ExpiresAt:    old.ExpiresAt,
					FamilyID:     familyID,
					UsedGrace:    true,
					ReplacedByID: old.ReplacedByID,
				}, nil
			}
		}
		r.revokeFamilyLocked(familyID, now)
		return RotateResult{FamilyID: familyID, Reused: true}, ErrRefreshTokenReused
	}

	if old.RevokedAt != nil {
		r.revokeFamilyLocked(familyID, now)
		return RotateResult{FamilyID: familyID, Reused: true}, ErrRefreshTokenReused
	}

	newID := uuid.New()
	oldID := old.ID
	next := &RefreshToken{
		ID:          newID,
		UserID:      old.UserID,
		FamilyID:    &familyID,
		Token:       newHash,
		ExpiresAt:   old.ExpiresAt,
		RotatedFrom: &oldID,
		CreatedAt:   now,
	}
	old.UsedAt = &now
	old.RevokedAt = &now
	old.ReplacedByID = &newID
	old.FamilyID = &familyID

	r.byHash[newHash] = next
	r.byID[newID] = next

	return RotateResult{
		UserID:    old.UserID,
		ExpiresAt: old.ExpiresAt,
		FamilyID:  familyID,
	}, nil
}

func setupRotationTestService(t *testing.T) (*service, *rotatingMemRefreshRepo, users.User) {
	t.Helper()
	prevCfg := config.Cfg
	t.Cleanup(func() { config.Cfg = prevCfg })
	config.Cfg = &config.Config{
		JWTSecret:   "test-secret-key-at-least-32-characters-long",
		JWTIssuer:   "catatuangku-test",
		JWTAudience: "catatuangku-test",
	}

	now := time.Now()
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	uRepo := newVerifTestUserRepo()
	u, _ := uRepo.Create(users.User{
		Name:            "Tester",
		Email:           "tester@example.com",
		Password:        string(hash),
		EmailVerifiedAt: &now,
	})
	rtRepo := newRotatingMemRefreshRepo()
	svc := NewService(uRepo, rtRepo, nil, nil)
	return svc, rtRepo, u
}

func TestRefreshRotatesTokenAndDetectsReuseAfterGraceWindow(t *testing.T) {
	svc, rtRepo, _ := setupRotationTestService(t)
	svc.refreshGraceWindow = 50 * time.Millisecond

	_, rt1, _, err := svc.Login(LoginRequest{Email: "tester@example.com", Password: "password123", RememberMe: true})
	if err != nil {
		t.Fatalf("Login failed: %v", err)
	}

	// 1. First refresh must return a NEW refresh token
	acc1, rt2, exp2, _, err := svc.Refresh(rt1)
	if err != nil {
		t.Fatalf("Refresh failed: %v", err)
	}
	if acc1 == "" || rt2 == "" || rt2 == rt1 {
		t.Fatalf("expected new rotated refresh token, got rt2 == rt1 (%v)", rt2 == rt1)
	}
	if time.Until(exp2) < 6*24*time.Hour {
		t.Fatalf("expected remember_me 7d expiry preserved, got %v", time.Until(exp2))
	}

	// 2. Wait past grace window, then reuse rt1 -> must fail AND revoke the entire family (including rt2)
	time.Sleep(80 * time.Millisecond)
	if _, _, _, _, err := svc.Refresh(rt1); !errors.Is(err, ErrRefreshTokenReused) {
		t.Fatalf("expected ErrRefreshTokenReused on old token replay, got %v", err)
	}

	// 3. Now rt2 (same family) must also be revoked!
	if _, _, _, _, err := svc.Refresh(rt2); err == nil {
		t.Fatalf("expected rt2 in compromised family to be rejected after reuse detection")
	}

	// Sanity check: stored token is hashed, never raw
	if _, rawStored := rtRepo.byHash[rt2]; rawStored {
		t.Fatalf("raw refresh token must never be stored in DB")
	}
}

func TestConcurrentRefreshWithinGraceWindowDoesNotLogoutUser(t *testing.T) {
	svc, _, _ := setupRotationTestService(t)
	svc.refreshGraceWindow = 2 * time.Second

	_, rt1, _, err := svc.Login(LoginRequest{Email: "tester@example.com", Password: "password123"})
	if err != nil {
		t.Fatalf("Login failed: %v", err)
	}

	const tabs = 5
	start := make(chan struct{})
	var wg sync.WaitGroup
	tokens := make([]string, tabs)
	errs := make([]error, tabs)

	for i := 0; i < tabs; i++ {
		idx := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, nextRT, _, _, err := svc.Refresh(rt1)
			tokens[idx] = nextRT
			errs[idx] = err
		}()
	}
	close(start)
	wg.Wait()

	var rotated string
	for i := 0; i < tabs; i++ {
		if errs[i] != nil {
			t.Fatalf("concurrent tab %d failed unexpectedly: %v", i, errs[i])
		}
		if tokens[i] == "" || tokens[i] == rt1 {
			t.Fatalf("tab %d did not receive rotated token", i)
		}
		if rotated == "" {
			rotated = tokens[i]
		} else if tokens[i] != rotated {
			t.Fatalf("concurrent tabs received divergent tokens: %q vs %q", tokens[i], rotated)
		}
	}

	// Subsequent refresh with the rotated token must succeed
	if _, rt3, _, _, err := svc.Refresh(rotated); err != nil || rt3 == rotated {
		t.Fatalf("subsequent refresh after concurrent burst failed: err=%v same=%v", err, rt3 == rotated)
	}
}

func TestMultiDeviceLogoutOnlyRevokesOwnSession(t *testing.T) {
	svc, _, _ := setupRotationTestService(t)

	_, deviceA, _, err := svc.Login(LoginRequest{Email: "tester@example.com", Password: "password123"})
	if err != nil {
		t.Fatalf("device A login: %v", err)
	}
	_, deviceB, _, err := svc.Login(LoginRequest{Email: "tester@example.com", Password: "password123"})
	if err != nil {
		t.Fatalf("device B login: %v", err)
	}

	if err := svc.Logout(deviceA); err != nil {
		t.Fatalf("logout device A: %v", err)
	}
	if _, _, _, _, err := svc.Refresh(deviceA); err == nil {
		t.Fatalf("device A must be invalidated after logout")
	}
	if _, _, _, _, err := svc.Refresh(deviceB); err != nil {
		t.Fatalf("device B must stay active when device A logs out: %v", err)
	}
}
