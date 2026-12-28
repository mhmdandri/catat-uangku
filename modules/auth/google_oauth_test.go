package auth

import (
	"catatan-keuangan/config"
	userprofile "catatan-keuangan/modules/user_profile"
	"catatan-keuangan/modules/users"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/oauth2"
	"gorm.io/gorm"
)

type memUserRepo struct {
	mu    sync.Mutex
	users map[string]users.User
}

func newMemUserRepo(initial ...users.User) *memUserRepo {
	m := &memUserRepo{users: make(map[string]users.User)}
	for _, u := range initial {
		m.users[u.Email] = u
	}
	return m
}

func (r *memUserRepo) FindAll() ([]users.User, error) { return nil, nil }
func (r *memUserRepo) FindByID(id uuid.UUID) (users.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, u := range r.users {
		if u.ID == id {
			return u, nil
		}
	}
	return users.User{}, gorm.ErrRecordNotFound
}
func (r *memUserRepo) FindByEmail(email string) (users.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, u := range r.users {
		if k == email || u.Email == email {
			return u, nil
		}
	}
	return users.User{}, gorm.ErrRecordNotFound
}
func (r *memUserRepo) Create(u users.User) (users.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if u.ID == uuid.Nil {
		u.ID = uuid.New()
	}
	if _, exists := r.users[u.Email]; exists {
		return users.User{}, gorm.ErrDuplicatedKey
	}
	u.CreatedAt = time.Now()
	r.users[u.Email] = u
	return u, nil
}
func (r *memUserRepo) Update(u users.User) (users.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.users[u.Email] = u
	return u, nil
}
func (r *memUserRepo) Delete(u users.User) (users.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.users, u.Email)
	return u, nil
}

type memRefreshRepo struct {
	mu     sync.Mutex
	tokens []RefreshToken
}

func (r *memRefreshRepo) Create(rt RefreshToken) (RefreshToken, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if rt.ID == uuid.Nil {
		rt.ID = uuid.New()
	}
	r.tokens = append(r.tokens, rt)
	return rt, nil
}
func (r *memRefreshRepo) Revoke(uuid.UUID) error            { return nil }
func (r *memRefreshRepo) RevokeAllByUserID(uuid.UUID) error { return nil }
func (r *memRefreshRepo) RevokeFamily(uuid.UUID) error      { return nil }
func (r *memRefreshRepo) Rotate(string, string, time.Duration) (RotateResult, error) {
	return RotateResult{}, ErrInvalidRefreshToken
}
func (r *memRefreshRepo) FindValidByHash(hash string) (RefreshToken, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, rt := range r.tokens {
		if rt.Token == hash {
			return rt, nil
		}
	}
	return RefreshToken{}, gorm.ErrRecordNotFound
}

type memProfileSvc struct {
	mu       sync.Mutex
	profiles map[uuid.UUID]userprofile.UserProfile
}

func newMemProfileSvc() *memProfileSvc {
	return &memProfileSvc{profiles: make(map[uuid.UUID]userprofile.UserProfile)}
}

func (p *memProfileSvc) GetProfileByUserID(userID uuid.UUID) (userprofile.UserProfile, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	prof, ok := p.profiles[userID]
	if !ok {
		return userprofile.UserProfile{}, gorm.ErrRecordNotFound
	}
	return prof, nil
}
func (p *memProfileSvc) Create(prof userprofile.UserProfile) (userprofile.UserProfile, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	prof.ID = int64(len(p.profiles) + 1)
	p.profiles[prof.UserID] = prof
	return prof, nil
}
func (p *memProfileSvc) Update(userID uuid.UUID, req userprofile.UpdateProfileRequest) (userprofile.UserProfile, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	prof, ok := p.profiles[userID]
	if !ok {
		return userprofile.UserProfile{}, gorm.ErrRecordNotFound
	}
	if req.AvatarURL != nil {
		prof.AvatarURL = req.AvatarURL
	}
	p.profiles[userID] = prof
	return prof, nil
}
func (p *memProfileSvc) EnsureDefaultProfile(userID uuid.UUID, name, email string) (userprofile.UserProfile, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if prof, ok := p.profiles[userID]; ok {
		return prof, nil
	}
	prof := userprofile.UserProfile{
		ID:        int64(len(p.profiles) + 1),
		UserID:    userID,
		FirstName: name,
		Email:     email,
	}
	p.profiles[userID] = prof
	return prof, nil
}
func (p *memProfileSvc) UpdateAvatar(userID uuid.UUID, avatarPath string) (userprofile.UserProfile, error) {
	return userprofile.UserProfile{}, nil
}
func (p *memProfileSvc) DeleteAvatar(userID uuid.UUID) (userprofile.UserProfile, string, error) {
	return userprofile.UserProfile{}, "", nil
}

func withTestJWTConfig(t *testing.T) {
	t.Helper()
	prev := config.Cfg
	t.Cleanup(func() { config.Cfg = prev })
	config.Cfg = &config.Config{
		JWTSecret:   "test-jwt-secret-key-at-least-32-chars",
		JWTIssuer:   "catat-uangku-test",
		JWTAudience: "catat-uangku-client",
	}
}

func TestGoogleLoginURLValidation(t *testing.T) {
	withTestJWTConfig(t)
	uRepo := newMemUserRepo()
	svc := NewService(uRepo, &memRefreshRepo{}, newMemProfileSvc(), nil)

	if _, err := svc.GoogleLoginURL("state123"); !errors.Is(err, ErrGoogleOAuthNotConfigured) {
		t.Fatalf("expected ErrGoogleOAuthNotConfigured when config empty, got %v", err)
	}

	svc.WithGoogleOAuth(&oauth2.Config{
		ClientID:     "cid-123",
		ClientSecret: "csec-456",
		RedirectURL:  "http://localhost:8080/api/v1/auth/google/callback",
		Endpoint: oauth2.Endpoint{
			AuthURL: "https://accounts.google.com/o/oauth2/v2/auth",
		},
	}, "")

	rawURL, err := svc.GoogleLoginURL("state-abc")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("invalid url: %v", err)
	}
	q := parsed.Query()
	if q.Get("client_id") != "cid-123" || q.Get("state") != "state-abc" || q.Get("prompt") != "select_account" {
		t.Fatalf("unexpected query params: %v", q)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func mockGoogleHTTPClient(userInfo googleUserInfo) *http.Client {
	return &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/token":
				body, _ := json.Marshal(map[string]any{
					"access_token": "google-access-token",
					"token_type":   "Bearer",
					"expires_in":   3600,
				})
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(string(body))),
				}, nil
			case "/userinfo":
				body, _ := json.Marshal(userInfo)
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(string(body))),
				}, nil
			default:
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Body:       io.NopCloser(strings.NewReader("not found")),
				}, nil
			}
		}),
	}
}

func TestGoogleCallbackFirstTimeRedirectsToSetupAndCompletes(t *testing.T) {
	withTestJWTConfig(t)

	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, mockGoogleHTTPClient(googleUserInfo{
		ID:            "google-uid-1",
		Email:         "NewUser@Gmail.com",
		VerifiedEmail: true,
		Name:          "Andri Pratama",
		Picture:       "https://lh3.googleusercontent.com/a/photo",
	}))

	uRepo := newMemUserRepo()
	rtRepo := &memRefreshRepo{}
	profSvc := newMemProfileSvc()
	svc := NewService(uRepo, rtRepo, profSvc, nil).WithGoogleOAuth(&oauth2.Config{
		ClientID:     "cid",
		ClientSecret: "csec",
		RedirectURL:  "http://localhost:8080/api/v1/auth/google/callback",
		Endpoint: oauth2.Endpoint{
			AuthURL:  "https://accounts.google.test/auth",
			TokenURL: "https://oauth2.google.test/token",
		},
	}, "https://openidconnect.google.test/userinfo")

	// First time OAuth login must NOT create user immediately, must require setup
	res, err := svc.GoogleCallback(ctx, "auth-code", true)
	if err != nil {
		t.Fatalf("GoogleCallback failed: %v", err)
	}
	if !res.NeedsSetup || res.SetupToken == "" {
		t.Fatalf("expected NeedsSetup=true with SetupToken, got %+v", res)
	}
	if len(uRepo.users) != 0 {
		t.Fatalf("expected 0 users before setup completion, got %d", len(uRepo.users))
	}

	// Setup info endpoint returns Google display name & normalized email
	info, err := svc.GetGoogleSetupInfo(res.SetupToken)
	if err != nil {
		t.Fatalf("GetGoogleSetupInfo failed: %v", err)
	}
	if info.Name != "Andri Pratama" || info.Email != "newuser@gmail.com" {
		t.Fatalf("unexpected setup info: %+v", info)
	}

	// Normal access token must NOT be accepted as setup token
	normalToken, _ := GenerateToken(TokenData{UserID: uuid.New()})
	if _, err := svc.GetGoogleSetupInfo(normalToken); !errors.Is(err, ErrInvalidGoogleSetupToken) {
		t.Fatalf("expected ErrInvalidGoogleSetupToken for regular JWT, got %v", err)
	}

	// Completing setup creates user with chosen username and password, then issues auth tokens
	access, refresh, remember, createdUser, err := svc.CompleteGoogleSetup(res.SetupToken, GoogleCompleteRequest{
		Name:            "andri_custom",
		Password:        "Rahasia123",
		ConfirmPassword: "Rahasia123",
	})
	if err != nil {
		t.Fatalf("CompleteGoogleSetup failed: %v", err)
	}
	if access == "" || refresh == "" || !remember {
		t.Fatalf("expected tokens and remember=true, got access=%q refresh=%q remember=%v", access, refresh, remember)
	}
	if createdUser.Name != "andri_custom" || createdUser.Email != "newuser@gmail.com" {
		t.Fatalf("unexpected created user: %+v", createdUser)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(createdUser.Password), []byte("Rahasia123")); err != nil {
		t.Fatalf("expected chosen password hash to match: %v", err)
	}

	// Profile should be created with Google avatar
	prof, err := profSvc.GetProfileByUserID(createdUser.ID)
	if err != nil || prof.AvatarURL == nil || *prof.AvatarURL != "https://lh3.googleusercontent.com/a/photo" {
		t.Fatalf("expected profile with Google avatar, got prof=%+v err=%v", prof, err)
	}

	// Re-using setup token after registration must fail as already registered
	if _, err := svc.GetGoogleSetupInfo(res.SetupToken); !errors.Is(err, ErrOAuthEmailAlreadyRegistered) {
		t.Fatalf("expected ErrOAuthEmailAlreadyRegistered after completion, got %v", err)
	}

	// Subsequent Google OAuth login logs directly in without setup
	res2, err := svc.GoogleCallback(ctx, "auth-code-2", false)
	if err != nil {
		t.Fatalf("second GoogleCallback failed: %v", err)
	}
	if res2.NeedsSetup || res2.AccessToken == "" || res2.RefreshToken == "" {
		t.Fatalf("expected direct login on second OAuth login, got %+v", res2)
	}
	if res2.User.ID != createdUser.ID {
		t.Fatalf("expected existing user ID %s, got %s", createdUser.ID, res2.User.ID)
	}
}

func TestGoogleCallbackExistingRegisteredUserLogsInDirectly(t *testing.T) {
	withTestJWTConfig(t)

	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, mockGoogleHTTPClient(googleUserInfo{
		ID:            "g-existing",
		Email:         "existing@gmail.com",
		VerifiedEmail: true,
		Name:          "Existing Google Name",
	}))

	existingUser := users.User{
		ID:       uuid.New(),
		Name:     "Existing Local User",
		Email:    "existing@gmail.com",
		Password: "hashed-password",
	}
	uRepo := newMemUserRepo(existingUser)
	rtRepo := &memRefreshRepo{}
	svc := NewService(uRepo, rtRepo, newMemProfileSvc(), nil).WithGoogleOAuth(&oauth2.Config{
		ClientID:     "cid",
		ClientSecret: "csec",
		RedirectURL:  "http://localhost:8080/api/v1/auth/google/callback",
		Endpoint: oauth2.Endpoint{
			AuthURL:  "https://accounts.google.test/auth",
			TokenURL: "https://oauth2.google.test/token",
		},
	}, "https://openidconnect.google.test/userinfo")

	res, err := svc.GoogleCallback(ctx, "code", false)
	if err != nil {
		t.Fatalf("GoogleCallback failed: %v", err)
	}
	if res.NeedsSetup {
		t.Fatalf("expected NeedsSetup=false for existing user")
	}
	if res.AccessToken == "" || res.RefreshToken == "" || res.User.ID != existingUser.ID {
		t.Fatalf("unexpected login result: %+v", res)
	}
}
