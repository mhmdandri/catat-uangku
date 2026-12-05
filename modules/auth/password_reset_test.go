package auth

import (
	"catatan-keuangan/modules/users"
	"context"
	"errors"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type stubUserRepo struct {
	mu    sync.Mutex
	users map[string]users.User
}

func (r *stubUserRepo) FindAll() ([]users.User, error) { return nil, nil }
func (r *stubUserRepo) FindByID(id uuid.UUID) (users.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, u := range r.users {
		if u.ID == id {
			return u, nil
		}
	}
	return users.User{}, gorm.ErrRecordNotFound
}
func (r *stubUserRepo) FindByEmail(email string) (users.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, u := range r.users {
		if u.Email == email {
			return u, nil
		}
	}
	return users.User{}, gorm.ErrRecordNotFound
}
func (r *stubUserRepo) Create(u users.User) (users.User, error) { return u, nil }
func (r *stubUserRepo) Update(u users.User) (users.User, error) { return u, nil }
func (r *stubUserRepo) Delete(u users.User) (users.User, error) { return u, nil }

type memResetRepo struct {
	mu     sync.Mutex
	tokens map[string]PasswordResetToken
	users  *stubUserRepo
}

func newMemResetRepo(u *stubUserRepo) *memResetRepo {
	return &memResetRepo{
		tokens: make(map[string]PasswordResetToken),
		users:  u,
	}
}

func (r *memResetRepo) Create(tok PasswordResetToken) (PasswordResetToken, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if tok.ID == uuid.Nil {
		tok.ID = uuid.New()
	}
	r.tokens[tok.TokenHash] = tok
	return tok, nil
}

func (r *memResetRepo) InvalidateUnusedByUserID(userID uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	for k, tok := range r.tokens {
		if tok.UserID == userID && tok.UsedAt == nil {
			tok.UsedAt = &now
			r.tokens[k] = tok
		}
	}
	return nil
}

func (r *memResetRepo) ConsumeAndUpdatePassword(tokenHash, passwordHash string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	tok, ok := r.tokens[tokenHash]
	if !ok || tok.UsedAt != nil || !tok.ExpiresAt.After(now) {
		return ErrInvalidResetToken
	}
	tok.UsedAt = &now
	r.tokens[tokenHash] = tok

	r.users.mu.Lock()
	defer r.users.mu.Unlock()
	for email, u := range r.users.users {
		if u.ID == tok.UserID {
			u.Password = passwordHash
			r.users.users[email] = u
			return nil
		}
	}
	return ErrInvalidResetToken
}

type captureMailer struct {
	sentTo  string
	sentURL string
	calls   int
}

func (m *captureMailer) SendPasswordReset(_ context.Context, toEmail, resetURL string) error {
	m.calls++
	m.sentTo = toEmail
	m.sentURL = resetURL
	return nil
}

func TestForgotAndResetPasswordFlow(t *testing.T) {
	userID := uuid.New()
	origHash, _ := bcrypt.GenerateFromPassword([]byte("oldpass123"), bcrypt.MinCost)
	uRepo := &stubUserRepo{
		users: map[string]users.User{
			"budi@example.com": {
				ID:       userID,
				Name:     "Budi",
				Email:    "budi@example.com",
				Password: string(origHash),
			},
		},
	}
	rRepo := newMemResetRepo(uRepo)
	mailer := &captureMailer{}
	svc := NewService(uRepo, nil, nil, nil).WithPasswordReset(rRepo, mailer)

	// Unknown email must succeed silently without calling mailer
	if err := svc.ForgotPassword(context.Background(), "unknown@example.com"); err != nil {
		t.Fatalf("expected nil for unknown email, got %v", err)
	}
	if mailer.calls != 0 {
		t.Fatalf("expected 0 mailer calls for unknown email, got %d", mailer.calls)
	}

	// Known email generates hashed token and passes raw token in reset URL
	if err := svc.ForgotPassword(context.Background(), "BUDI@example.com"); err != nil {
		t.Fatalf("ForgotPassword failed: %v", err)
	}
	if mailer.calls != 1 || mailer.sentTo != "budi@example.com" {
		t.Fatalf("expected 1 mailer call to budi@example.com, got calls=%d to=%q", mailer.calls, mailer.sentTo)
	}
	parsed, err := url.Parse(mailer.sentURL)
	if err != nil {
		t.Fatalf("invalid reset URL %q: %v", mailer.sentURL, err)
	}
	rawToken := parsed.Query().Get("token")
	if rawToken == "" {
		t.Fatalf("expected token query param in %q", mailer.sentURL)
	}
	if _, storedPlain := rRepo.tokens[rawToken]; storedPlain {
		t.Fatalf("raw token must not be stored unhashed")
	}

	// Mismatched passwords must fail without consuming token
	if err := svc.ResetPassword(ResetPasswordRequest{
		Token:           rawToken,
		NewPassword:     "newpass123",
		ConfirmPassword: "different123",
	}); err == nil {
		t.Fatalf("expected password mismatch error")
	}

	// Valid reset succeeds and updates password
	if err := svc.ResetPassword(ResetPasswordRequest{
		Token:           rawToken,
		NewPassword:     "newpass123",
		ConfirmPassword: "newpass123",
	}); err != nil {
		t.Fatalf("ResetPassword failed: %v", err)
	}
	updatedUser := uRepo.users["budi@example.com"]
	if err := bcrypt.CompareHashAndPassword([]byte(updatedUser.Password), []byte("newpass123")); err != nil {
		t.Fatalf("expected password hash to match new password, got %v", err)
	}

	// Replay with same token must fail with ErrInvalidResetToken
	if err := svc.ResetPassword(ResetPasswordRequest{
		Token:           rawToken,
		NewPassword:     "another123",
		ConfirmPassword: "another123",
	}); !errors.Is(err, ErrInvalidResetToken) {
		t.Fatalf("expected ErrInvalidResetToken on replay, got %v", err)
	}
}

func TestResetPasswordConcurrentReplayOnlySucceedsOnce(t *testing.T) {
	userID := uuid.New()
	uRepo := &stubUserRepo{
		users: map[string]users.User{
			"budi@example.com": {ID: userID, Email: "budi@example.com"},
		},
	}
	rRepo := newMemResetRepo(uRepo)
	mailer := &captureMailer{}
	svc := NewService(uRepo, nil, nil, nil).WithPasswordReset(rRepo, mailer)

	if err := svc.ForgotPassword(context.Background(), "budi@example.com"); err != nil {
		t.Fatalf("ForgotPassword failed: %v", err)
	}
	parsed, _ := url.Parse(mailer.sentURL)
	rawToken := parsed.Query().Get("token")

	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, 5)
	for i := 0; i < 5; i++ {
		idx := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[idx] = svc.ResetPassword(ResetPasswordRequest{
				Token:           rawToken,
				NewPassword:     "newpass123",
				ConfirmPassword: "newpass123",
			})
		}()
	}
	close(start)
	wg.Wait()

	success := 0
	for _, err := range errs {
		if err == nil {
			success++
		} else if !errors.Is(err, ErrInvalidResetToken) {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if success != 1 {
		t.Fatalf("expected exactly 1 success in concurrent reset, got %d", success)
	}
}
