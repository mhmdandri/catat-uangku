package auth

import (
	"catatan-keuangan/config"
	"catatan-keuangan/modules/users"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type verifTestUserRepo struct {
	byID    map[uuid.UUID]users.User
	byEmail map[string]users.User
}

func newVerifTestUserRepo() *verifTestUserRepo {
	return &verifTestUserRepo{
		byID:    make(map[uuid.UUID]users.User),
		byEmail: make(map[string]users.User),
	}
}

func (r *verifTestUserRepo) FindAll() ([]users.User, error) { return nil, nil }
func (r *verifTestUserRepo) FindByID(id uuid.UUID) (users.User, error) {
	if u, ok := r.byID[id]; ok {
		return u, nil
	}
	return users.User{}, gorm.ErrRecordNotFound
}
func (r *verifTestUserRepo) FindByEmail(email string) (users.User, error) {
	if u, ok := r.byEmail[strings.ToLower(email)]; ok {
		return u, nil
	}
	return users.User{}, gorm.ErrRecordNotFound
}
func (r *verifTestUserRepo) Create(u users.User) (users.User, error) {
	if u.ID == uuid.Nil {
		u.ID = uuid.New()
	}
	r.byID[u.ID] = u
	r.byEmail[strings.ToLower(u.Email)] = u
	return u, nil
}
func (r *verifTestUserRepo) Update(u users.User) (users.User, error) {
	r.byID[u.ID] = u
	r.byEmail[strings.ToLower(u.Email)] = u
	return u, nil
}
func (r *verifTestUserRepo) Delete(u users.User) (users.User, error) { return u, nil }

type memoryVerificationRepo struct {
	tokens []*EmailVerificationToken
	users  *verifTestUserRepo
}

func (r *memoryVerificationRepo) Create(token EmailVerificationToken) (EmailVerificationToken, error) {
	if token.ID == uuid.Nil {
		token.ID = uuid.New()
	}
	if token.CreatedAt.IsZero() {
		token.CreatedAt = time.Now()
	}
	cp := token
	r.tokens = append(r.tokens, &cp)
	return cp, nil
}

func (r *memoryVerificationRepo) InvalidateUnusedByUserID(userID uuid.UUID) error {
	now := time.Now()
	for _, t := range r.tokens {
		if t.UserID == userID && t.UsedAt == nil {
			t.UsedAt = &now
		}
	}
	return nil
}

func (r *memoryVerificationRepo) LatestByUserID(userID uuid.UUID) (EmailVerificationToken, error) {
	var latest *EmailVerificationToken
	for _, t := range r.tokens {
		if t.UserID == userID {
			if latest == nil || t.CreatedAt.After(latest.CreatedAt) {
				latest = t
			}
		}
	}
	if latest == nil {
		return EmailVerificationToken{}, gorm.ErrRecordNotFound
	}
	return *latest, nil
}

func (r *memoryVerificationRepo) ConsumeAndVerifyEmail(tokenHash string) error {
	now := time.Now()
	for _, t := range r.tokens {
		if t.TokenHash == tokenHash && t.UsedAt == nil && t.ExpiresAt.After(now) {
			t.UsedAt = &now
			u, ok := r.users.byID[t.UserID]
			if !ok {
				return ErrInvalidVerificationToken
			}
			u.EmailVerifiedAt = &now
			r.users.byID[u.ID] = u
			r.users.byEmail[strings.ToLower(u.Email)] = u
			return nil
		}
	}
	return ErrInvalidVerificationToken
}

func (r *memoryVerificationRepo) DeleteByID(id uuid.UUID) error {
	for i, t := range r.tokens {
		if t.ID == id {
			r.tokens = append(r.tokens[:i], r.tokens[i+1:]...)
			return nil
		}
	}
	return nil
}

func TestResendAfterSendFailureHasNoCooldown(t *testing.T) {
	prevCfg := config.Cfg
	t.Cleanup(func() { config.Cfg = prevCfg })
	config.Cfg = &config.Config{
		JWTSecret:   "test-secret-key-at-least-32-characters-long",
		JWTIssuer:   "catatuangku-test",
		JWTAudience: "catatuangku-test",
	}
	t.Setenv("FRONTEND_URL", "https://uangku.mohaproject.tech")

	userRepo := newVerifTestUserRepo()
	verifRepo := &memoryVerificationRepo{users: userRepo}
	mailer := &stubVerificationMailer{err: errors.New("smtp 550")}
	svc := NewService(userRepo, &stubRefreshRepo{}, nil, nil).
		WithEmailVerification(verifRepo, mailer)

	// Register tetap sukses walau email gagal terkirim, dan token tidak tersisa.
	if _, err := svc.Register(context.Background(), users.UserRequest{
		Name: "Cica", Email: "cica@example.com", Password: "password123",
	}); err != nil {
		t.Fatalf("Register error: %v", err)
	}
	if len(verifRepo.tokens) != 0 {
		t.Fatalf("expected failed-send token to be deleted, got %d tokens", len(verifRepo.tokens))
	}

	// Resend langsung boleh (tidak kena cooldown) dan sukses setelah SMTP pulih.
	mailer.err = nil
	if err := svc.ResendVerificationEmail(context.Background(), "cica@example.com"); err != nil {
		t.Fatalf("expected resend to succeed without cooldown, got %v", err)
	}
	if mailer.calls != 2 || len(verifRepo.tokens) != 1 {
		t.Fatalf("expected 2 send attempts and 1 active token, got calls=%d tokens=%d", mailer.calls, len(verifRepo.tokens))
	}
}

type stubVerificationMailer struct {
	lastEmail string
	lastName  string
	lastURL   string
	calls     int
	err       error
}

func (m *stubVerificationMailer) SendEmailVerification(_ context.Context, toEmail, userName, verifyURL string) error {
	m.calls++
	m.lastEmail = toEmail
	m.lastName = userName
	m.lastURL = verifyURL
	return m.err
}

type stubRefreshRepo struct{}

func (s *stubRefreshRepo) Create(rt RefreshToken) (RefreshToken, error) { return rt, nil }
func (s *stubRefreshRepo) FindValidByHash(string) (RefreshToken, error) {
	return RefreshToken{}, gorm.ErrRecordNotFound
}
func (s *stubRefreshRepo) Revoke(uuid.UUID) error            { return nil }
func (s *stubRefreshRepo) RevokeAllByUserID(uuid.UUID) error { return nil }
func (s *stubRefreshRepo) RevokeFamily(uuid.UUID) error      { return nil }
func (s *stubRefreshRepo) Rotate(string, string, time.Duration) (RotateResult, error) {
	return RotateResult{}, ErrInvalidRefreshToken
}

func TestRegisterVerifyEmailAndLoginFlow(t *testing.T) {
	prevCfg := config.Cfg
	t.Cleanup(func() { config.Cfg = prevCfg })
	config.Cfg = &config.Config{
		JWTSecret:   "test-secret-key-at-least-32-characters-long",
		JWTIssuer:   "catatuangku-test",
		JWTAudience: "catatuangku-test",
	}
	t.Setenv("FRONTEND_URL", "https://uangku.mohaproject.tech")

	userRepo := newVerifTestUserRepo()
	verifRepo := &memoryVerificationRepo{users: userRepo}
	mailer := &stubVerificationMailer{}
	svc := NewService(userRepo, &stubRefreshRepo{}, nil, nil).
		WithEmailVerification(verifRepo, mailer)

	// 1. Register creates unverified user and sends verification email
	created, err := svc.Register(context.Background(), users.UserRequest{
		Name:     "Andri Test",
		Email:    "Andri@Example.com",
		Password: "password123",
	})
	if err != nil {
		t.Fatalf("Register error: %v", err)
	}
	if created.Email != "andri@example.com" {
		t.Fatalf("expected normalized lowercase email, got %q", created.Email)
	}
	if created.EmailVerifiedAt != nil {
		t.Fatalf("expected newly registered user to be unverified")
	}
	if mailer.calls != 1 || mailer.lastEmail != "andri@example.com" {
		t.Fatalf("expected 1 verification email to andri@example.com, got calls=%d email=%q", mailer.calls, mailer.lastEmail)
	}

	// 2. Login before verification returns ErrEmailNotVerified
	_, _, _, err = svc.Login(LoginRequest{Email: "andri@example.com", Password: "password123"})
	if !errors.Is(err, ErrEmailNotVerified) {
		t.Fatalf("expected ErrEmailNotVerified, got %v", err)
	}

	// 3. Resend immediately triggers 60s cooldown
	err = svc.ResendVerificationEmail(context.Background(), "andri@example.com")
	if !errors.Is(err, ErrVerificationCooldown) {
		t.Fatalf("expected ErrVerificationCooldown, got %v", err)
	}

	// 4. After cooldown, resend issues a new token and invalidates the old one
	verifRepo.tokens[0].CreatedAt = time.Now().Add(-2 * time.Minute)
	oldParsed, _ := url.Parse(mailer.lastURL)
	oldToken := oldParsed.Query().Get("token")

	if err := svc.ResendVerificationEmail(context.Background(), "andri@example.com"); err != nil {
		t.Fatalf("ResendVerificationEmail after cooldown failed: %v", err)
	}
	if mailer.calls != 2 {
		t.Fatalf("expected 2 emails after resend, got %d", mailer.calls)
	}

	// Old token must fail
	if err := svc.VerifyEmail(oldToken); !errors.Is(err, ErrInvalidVerificationToken) {
		t.Fatalf("expected old token to fail, got %v", err)
	}

	// 5. New token verifies email and cannot be reused
	newParsed, _ := url.Parse(mailer.lastURL)
	newToken := newParsed.Query().Get("token")
	if newToken == "" {
		t.Fatalf("expected token in verify URL: %s", mailer.lastURL)
	}
	if err := svc.VerifyEmail(newToken); err != nil {
		t.Fatalf("VerifyEmail failed: %v", err)
	}
	if err := svc.VerifyEmail(newToken); !errors.Is(err, ErrInvalidVerificationToken) {
		t.Fatalf("expected reused token to fail, got %v", err)
	}

	// 6. Login now succeeds
	access, refresh, loggedIn, err := svc.Login(LoginRequest{Email: "andri@example.com", Password: "password123"})
	if err != nil {
		t.Fatalf("Login after verification failed: %v", err)
	}
	if access == "" || refresh == "" || loggedIn.EmailVerifiedAt == nil {
		t.Fatalf("expected tokens and verified user after login")
	}
}

func TestMailAPIMailerContract(t *testing.T) {
	var receivedAPIKey string
	var receivedBody map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedAPIKey = r.Header.Get("X-API-Key")
		if r.Header.Get("Authorization") != "" {
			t.Errorf("did not expect Authorization header, mail-api uses X-API-Key")
		}
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		var strict struct {
			To        string `json:"to"`
			Subject   string `json:"subject"`
			Text      string `json:"text"`
			HTML      string `json:"html"`
			FromEmail string `json:"from_email"`
			FromName  string `json:"from_name"`
		}
		if err := dec.Decode(&strict); err != nil {
			http.Error(w, "unknown field: "+err.Error(), http.StatusBadRequest)
			return
		}
		receivedBody = map[string]any{
			"to":         strict.To,
			"subject":    strict.Subject,
			"text":       strict.Text,
			"html":       strict.HTML,
			"from_email": strict.FromEmail,
			"from_name":  strict.FromName,
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"success","message":"ok"}`))
	}))
	defer server.Close()

	t.Setenv("MAIL_API_URL", server.URL)
	t.Setenv("MAIL_API_KEY", "secret-key-123")
	t.Setenv("MAIL_FROM_EMAIL", "no-reply@mohaproject.tech")
	t.Setenv("MAIL_FROM_NAME", "Natakas")

	mailer := NewMailAPIMailer()

	if err := mailer.SendPasswordReset(context.Background(), "user@example.com", "https://uangku.mohaproject.tech/auth/reset-password?token=abc"); err != nil {
		t.Fatalf("SendPasswordReset error: %v", err)
	}
	if receivedAPIKey != "secret-key-123" {
		t.Fatalf("expected X-API-Key secret-key-123, got %q", receivedAPIKey)
	}
	if receivedBody["from_email"] != "no-reply@mohaproject.tech" || receivedBody["from_name"] != "Natakas" {
		t.Fatalf("unexpected sender override: %#v", receivedBody)
	}

	if err := mailer.SendEmailVerification(context.Background(), "user@example.com", "Andri", "https://uangku.mohaproject.tech/auth/verify-email?token=xyz"); err != nil {
		t.Fatalf("SendEmailVerification error: %v", err)
	}
	if !strings.Contains(receivedBody["html"].(string), "verify-email?token=xyz") {
		t.Fatalf("expected verify link in html body")
	}
}
