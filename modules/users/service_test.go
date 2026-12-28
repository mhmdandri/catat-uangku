package users

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type stubUserRepo struct {
	users map[uuid.UUID]User
}

func (r *stubUserRepo) FindAll() ([]User, error) {
	out := make([]User, 0, len(r.users))
	for _, u := range r.users {
		out = append(out, u)
	}
	return out, nil
}
func (r *stubUserRepo) FindByID(id uuid.UUID) (User, error) {
	u, ok := r.users[id]
	if !ok {
		return User{}, gorm.ErrRecordNotFound
	}
	return u, nil
}
func (r *stubUserRepo) FindByEmail(email string) (User, error) {
	for _, u := range r.users {
		if strings.EqualFold(u.Email, email) {
			return u, nil
		}
	}
	return User{}, gorm.ErrRecordNotFound
}
func (r *stubUserRepo) Create(u User) (User, error) {
	if u.ID == uuid.Nil {
		u.ID = uuid.New()
	}
	r.users[u.ID] = u
	return u, nil
}
func (r *stubUserRepo) Update(u User) (User, error) {
	r.users[u.ID] = u
	return u, nil
}
func (r *stubUserRepo) Delete(u User) (User, error) {
	delete(r.users, u.ID)
	return u, nil
}

type stubSessionRevoker struct {
	revokedUsers []uuid.UUID
}

func (s *stubSessionRevoker) RevokeAllByUserID(userID uuid.UUID) error {
	s.revokedUsers = append(s.revokedUsers, userID)
	return nil
}

type stubEmailChangeRepo struct {
	tokens map[string]EmailChangeToken
	users  *stubUserRepo
}

func (r *stubEmailChangeRepo) Create(tok EmailChangeToken) (EmailChangeToken, error) {
	if tok.ID == uuid.Nil {
		tok.ID = uuid.New()
	}
	r.tokens[tok.TokenHash] = tok
	return tok, nil
}
func (r *stubEmailChangeRepo) InvalidateUnusedByUserID(userID uuid.UUID) error {
	now := time.Now()
	for k, v := range r.tokens {
		if v.UserID == userID && v.UsedAt == nil {
			v.UsedAt = &now
			r.tokens[k] = v
		}
	}
	return nil
}
func (r *stubEmailChangeRepo) ConsumeAndApplyEmailChange(tokenHash string) (uuid.UUID, error) {
	tok, ok := r.tokens[tokenHash]
	if !ok || tok.UsedAt != nil || !tok.ExpiresAt.After(time.Now()) {
		return uuid.Nil, ErrInvalidEmailChangeToken
	}
	u, err := r.users.FindByID(tok.UserID)
	if err != nil {
		return uuid.Nil, ErrInvalidEmailChangeToken
	}
	now := time.Now()
	tok.UsedAt = &now
	r.tokens[tokenHash] = tok
	u.Email = tok.NewEmail
	u.EmailVerifiedAt = &now
	r.users.users[u.ID] = u
	return u.ID, nil
}

type stubEmailChangeMailer struct {
	lastTo    string
	lastToken string
}

func (m *stubEmailChangeMailer) SendEmailChangeVerification(_ context.Context, toEmail, _, verifyURL string) error {
	m.lastTo = toEmail
	if idx := strings.Index(verifyURL, "token="); idx >= 0 {
		m.lastToken = verifyURL[idx+len("token="):]
	}
	return nil
}

func TestUserJSONNeverExposesPasswordHash(t *testing.T) {
	raw, err := json.Marshal(User{
		ID:       uuid.New(),
		Name:     "Alice",
		Email:    "alice@example.com",
		Password: "$2a$10$supersecrethashvalue",
	})
	if err != nil {
		t.Fatalf("marshal user: %v", err)
	}
	if strings.Contains(string(raw), "supersecrethashvalue") || strings.Contains(string(raw), `"password"`) {
		t.Fatalf("User JSON leaked password hash: %s", string(raw))
	}
}

func TestUpdateUserOnlyUpdatesAllowlistedName(t *testing.T) {
	uid := uuid.New()
	hash, _ := bcrypt.GenerateFromPassword([]byte("old-pass-123"), bcrypt.MinCost)
	repo := &stubUserRepo{
		users: map[uuid.UUID]User{
			uid: {ID: uid, Name: "Old Name", Email: "orig@example.com", Password: string(hash)},
		},
	}
	svc := NewService(repo, nil)

	updated, err := svc.Update(uid, UpdateUserRequest{Name: "New Name"})
	if err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	if updated.Name != "New Name" {
		t.Fatalf("Name = %q, want New Name", updated.Name)
	}
	if updated.Email != "orig@example.com" {
		t.Fatalf("Email must not change on Update, got %q", updated.Email)
	}
	if updated.Password != string(hash) {
		t.Fatalf("Password hash must not change on Update")
	}
}

func TestChangePasswordRevokesSessionsAndHandlesOAuthWithoutLocalPassword(t *testing.T) {
	uid := uuid.New()
	hash, _ := bcrypt.GenerateFromPassword([]byte("old-pass-123"), bcrypt.MinCost)
	oauthUID := uuid.New()

	repo := &stubUserRepo{
		users: map[uuid.UUID]User{
			uid:      {ID: uid, Name: "Alice", Email: "alice@example.com", Password: string(hash)},
			oauthUID: {ID: oauthUID, Name: "OAuthUser", Email: "oauth@example.com", Password: ""},
		},
	}
	revoker := &stubSessionRevoker{}
	svc := NewService(repo, nil).WithSessionRevoker(revoker)

	// OAuth account without local password must be handled gracefully
	err := svc.ChangePassword(oauthUID, ChangePasswordRequest{
		OldPassword:     "anything",
		NewPassword:     "new-pass-456",
		ConfirmPassword: "new-pass-456",
	})
	if !errors.Is(err, ErrOAuthNoLocalPassword) {
		t.Fatalf("expected ErrOAuthNoLocalPassword, got %v", err)
	}

	// Normal password change succeeds and revokes all user sessions
	err = svc.ChangePassword(uid, ChangePasswordRequest{
		OldPassword:     "old-pass-123",
		NewPassword:     "new-pass-456",
		ConfirmPassword: "new-pass-456",
	})
	if err != nil {
		t.Fatalf("ChangePassword failed: %v", err)
	}
	if len(revoker.revokedUsers) != 1 || revoker.revokedUsers[0] != uid {
		t.Fatalf("expected sessions revoked for %s, got %+v", uid, revoker.revokedUsers)
	}
}

func TestEmailChangeRequiresVerificationBeforeApplying(t *testing.T) {
	uid := uuid.New()
	hash, _ := bcrypt.GenerateFromPassword([]byte("pass-123456"), bcrypt.MinCost)
	repo := &stubUserRepo{
		users: map[uuid.UUID]User{
			uid: {ID: uid, Name: "Alice", Email: "old@example.com", Password: string(hash)},
		},
	}
	ecRepo := &stubEmailChangeRepo{tokens: map[string]EmailChangeToken{}, users: repo}
	mailer := &stubEmailChangeMailer{}
	revoker := &stubSessionRevoker{}
	svc := NewService(repo, nil).
		WithSessionRevoker(revoker).
		WithEmailChange(ecRepo, mailer)

	// Request change with wrong password must fail
	if err := svc.RequestEmailChange(context.Background(), uid, RequestEmailChangeRequest{
		NewEmail:        "new@example.com",
		CurrentPassword: "wrong-password",
	}); err == nil {
		t.Fatalf("expected error on wrong current_password")
	}

	// Request change with valid password must NOT change primary email yet
	if err := svc.RequestEmailChange(context.Background(), uid, RequestEmailChangeRequest{
		NewEmail:        "new@example.com",
		CurrentPassword: "pass-123456",
	}); err != nil {
		t.Fatalf("RequestEmailChange failed: %v", err)
	}
	if repo.users[uid].Email != "old@example.com" {
		t.Fatalf("email changed prematurely before verification: %q", repo.users[uid].Email)
	}
	if mailer.lastTo != "new@example.com" || mailer.lastToken == "" {
		t.Fatalf("expected verification email sent to new@example.com with token, got to=%q tok=%q", mailer.lastTo, mailer.lastToken)
	}

	// Confirm change updates email and revokes sessions
	if err := svc.ConfirmEmailChange(mailer.lastToken); err != nil {
		t.Fatalf("ConfirmEmailChange failed: %v", err)
	}
	if repo.users[uid].Email != "new@example.com" {
		t.Fatalf("expected email updated to new@example.com, got %q", repo.users[uid].Email)
	}
	if len(revoker.revokedUsers) != 1 || revoker.revokedUsers[0] != uid {
		t.Fatalf("expected sessions revoked after email change")
	}

	// Reusing token must fail
	if err := svc.ConfirmEmailChange(mailer.lastToken); !errors.Is(err, ErrInvalidEmailChangeToken) {
		t.Fatalf("expected ErrInvalidEmailChangeToken on token reuse, got %v", err)
	}
}
