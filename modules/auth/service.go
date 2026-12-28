package auth

import (
	"catatan-keuangan/config"
	"catatan-keuangan/modules/common"
	userprofile "catatan-keuangan/modules/user_profile"
	"catatan-keuangan/modules/users"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"gorm.io/gorm"
)

const (
	defaultGoogleUserInfoURL     = "https://www.googleapis.com/oauth2/v2/userinfo"
	emailVerificationTokenTTL    = 24 * time.Hour
	emailVerificationResendDelay = 60 * time.Second
	defaultRefreshGraceWindow    = 10 * time.Second
	maxRefreshGraceCacheEntries  = 4096
)

type graceRotationEntry struct {
	rawNewToken string
	expiresAt   time.Time
	userID      uuid.UUID
	cachedUntil time.Time
}

var (
	ErrGoogleOAuthNotConfigured    = errors.New("konfigurasi Google OAuth belum lengkap")
	ErrInvalidGoogleSetupToken     = errors.New("sesi pendaftaran Google tidak valid atau telah kedaluwarsa")
	ErrOAuthEmailAlreadyRegistered = errors.New("akun dengan email ini sudah terdaftar, silakan masuk seperti biasa")
)

type Service interface {
	Login(loginRequest LoginRequest) (string, string, users.User, error)
	Refresh(raw string) (string, string, time.Time, users.User, error)
	Me(userID uuid.UUID) (MeResponse, error)
	Logout(raw string) error
	Register(ctx context.Context, registerRequest users.UserRequest) (users.User, error)
	VerifyEmail(token string) error
	ResendVerificationEmail(ctx context.Context, email string) error
	ForgotPassword(ctx context.Context, email string) error
	ResetPassword(req ResetPasswordRequest) error
	GoogleLoginURL(state string) (string, error)
	GoogleCallback(ctx context.Context, code string, remember bool) (GoogleCallbackResult, error)
	GetGoogleSetupInfo(setupToken string) (GoogleSetupInfoResponse, error)
	CompleteGoogleSetup(setupToken string, req GoogleCompleteRequest) (string, string, bool, users.User, error)
}

type PendingInvitationNotifier interface {
	SyncPendingInvitationNotifications(userID uuid.UUID, email string)
}

type service struct {
	userRepository            users.Repository
	refreshRepository         RefreshRepository
	resetRepository           PasswordResetRepository
	resetMailer               PasswordResetMailer
	verificationRepository    EmailVerificationRepository
	verificationMailer        EmailVerificationMailer
	pendingInvitationNotifier PendingInvitationNotifier
	profileService            userprofile.Service
	googleConfig              *oauth2.Config
	googleUserInfoURL         string
	db                        *gorm.DB
	refreshGraceWindow        time.Duration
	refreshMu                 sync.Mutex
	refreshGraceCache         map[string]graceRotationEntry
	refreshInFlight           map[string]*sync.Mutex
}
type googleUserInfo struct {
	ID            string `json:"id"`
	Email         string `json:"email"`
	VerifiedEmail bool   `json:"verified_email"`
	Name          string `json:"name"`
	GivenName     string `json:"given_name"`
	FamilyName    string `json:"family_name"`
	Picture       string `json:"picture"`
}

func NewService(userRepository users.Repository, refreshRepository RefreshRepository, profileService userprofile.Service, db *gorm.DB) *service {
	var oauthCfg *oauth2.Config
	if config.Cfg != nil {
		oauthCfg = &oauth2.Config{
			ClientID:     config.Cfg.GoogleClientID,
			ClientSecret: config.Cfg.GoogleClientSecret,
			RedirectURL:  config.Cfg.GoogleRedirectURL,
			Scopes:       []string{"openid", "profile", "email"},
			Endpoint:     google.Endpoint,
		}
	}
	var resetRepo PasswordResetRepository
	var verificationRepo EmailVerificationRepository
	if db != nil {
		resetRepo = NewPasswordResetRepository(db)
		verificationRepo = NewEmailVerificationRepository(db)
	}
	mailer := NewMailAPIMailer()
	return &service{
		userRepository:         userRepository,
		refreshRepository:      refreshRepository,
		resetRepository:        resetRepo,
		resetMailer:            mailer,
		verificationRepository: verificationRepo,
		verificationMailer:     mailer,
		profileService:         profileService,
		db:                     db,
		googleConfig:           oauthCfg,
		googleUserInfoURL:      defaultGoogleUserInfoURL,
		refreshGraceWindow:     defaultRefreshGraceWindow,
		refreshGraceCache:      make(map[string]graceRotationEntry),
		refreshInFlight:        make(map[string]*sync.Mutex),
	}
}

func (s *service) WithPasswordReset(repo PasswordResetRepository, mailer PasswordResetMailer) *service {
	s.resetRepository = repo
	s.resetMailer = mailer
	return s
}

func (s *service) WithEmailVerification(repo EmailVerificationRepository, mailer EmailVerificationMailer) *service {
	s.verificationRepository = repo
	s.verificationMailer = mailer
	return s
}

func (s *service) WithPendingInvitationNotifier(notifier PendingInvitationNotifier) *service {
	s.pendingInvitationNotifier = notifier
	return s
}

func (s *service) WithGoogleOAuth(oauthCfg *oauth2.Config, userInfoURL string) *service {
	s.googleConfig = oauthCfg
	if strings.TrimSpace(userInfoURL) != "" {
		s.googleUserInfoURL = strings.TrimSpace(userInfoURL)
	}
	return s
}

func (s *service) validateGoogleConfig() error {
	if s.googleConfig == nil ||
		strings.TrimSpace(s.googleConfig.ClientID) == "" ||
		strings.TrimSpace(s.googleConfig.ClientSecret) == "" ||
		strings.TrimSpace(s.googleConfig.RedirectURL) == "" {
		return ErrGoogleOAuthNotConfigured
	}
	return nil
}

func (s *service) GoogleLoginURL(state string) (string, error) {
	if err := s.validateGoogleConfig(); err != nil {
		return "", err
	}
	if state == "" {
		state = uuid.New().String()
	}
	return s.googleConfig.AuthCodeURL(
		state,
		oauth2.AccessTypeOffline,
		oauth2.SetAuthURLParam("prompt", "select_account"),
	), nil
}

func (s *service) GoogleCallback(ctx context.Context, code string, remember bool) (GoogleCallbackResult, error) {
	if err := s.validateGoogleConfig(); err != nil {
		return GoogleCallbackResult{}, err
	}

	tok, err := s.googleConfig.Exchange(ctx, code)
	if err != nil {
		return GoogleCallbackResult{}, errors.New("gagal tukar code ke token")
	}

	userInfoURL := s.googleUserInfoURL
	if userInfoURL == "" {
		userInfoURL = defaultGoogleUserInfoURL
	}
	client := s.googleConfig.Client(ctx, tok)
	resp, err := client.Get(userInfoURL)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil && resp.Body != nil {
			resp.Body.Close()
		}
		return GoogleCallbackResult{}, errors.New("gagal ambil data user google")
	}
	defer resp.Body.Close()

	var gu googleUserInfo
	if err := json.NewDecoder(resp.Body).Decode(&gu); err != nil {
		return GoogleCallbackResult{}, errors.New("data user google tidak valid")
	}
	email := strings.TrimSpace(strings.ToLower(gu.Email))
	if email == "" {
		return GoogleCallbackResult{}, errors.New("data user google tidak valid")
	}
	if !gu.VerifiedEmail {
		return GoogleCallbackResult{}, errors.New("email google belum terverifikasi")
	}

	user, err := s.userRepository.FindByEmail(email)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			setupToken, tokErr := GenerateGoogleSetupToken(GoogleSetupData{
				GoogleID: gu.ID,
				Email:    email,
				Name:     resolveGoogleDisplayName(gu, email),
				Picture:  sanitizeGooglePictureURL(gu.Picture),
				Remember: remember,
			})
			if tokErr != nil {
				return GoogleCallbackResult{}, errors.New("gagal membuat sesi pendaftaran Google")
			}
			return GoogleCallbackResult{
				NeedsSetup: true,
				SetupToken: setupToken,
			}, nil
		}
		return GoogleCallbackResult{}, err
	}

	if user.EmailVerifiedAt == nil {
		now := time.Now()
		user.EmailVerifiedAt = &now
		if updated, upErr := s.userRepository.Update(user); upErr == nil {
			user = updated
		}
	}

	if s.profileService != nil {
		if _, err := s.profileService.EnsureDefaultProfile(user.ID, user.Name, user.Email); err != nil {
			return GoogleCallbackResult{}, errors.New("gagal membuat profil user")
		}
	}

	access, rawRefresh, err := s.issueAuthTokens(user.ID, remember)
	if err != nil {
		return GoogleCallbackResult{}, err
	}

	return GoogleCallbackResult{
		NeedsSetup:   false,
		AccessToken:  access,
		RefreshToken: rawRefresh,
		User:         user,
	}, nil
}

func (s *service) GetGoogleSetupInfo(setupToken string) (GoogleSetupInfoResponse, error) {
	data, err := ParseGoogleSetupToken(setupToken)
	if err != nil {
		return GoogleSetupInfoResponse{}, err
	}

	existing, err := s.userRepository.FindByEmail(data.Email)
	if err == nil && existing.ID != uuid.Nil {
		return GoogleSetupInfoResponse{}, ErrOAuthEmailAlreadyRegistered
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return GoogleSetupInfoResponse{}, err
	}

	return GoogleSetupInfoResponse{
		Name:    data.Name,
		Email:   data.Email,
		Picture: data.Picture,
	}, nil
}

func (s *service) CompleteGoogleSetup(setupToken string, req GoogleCompleteRequest) (string, string, bool, users.User, error) {
	data, err := ParseGoogleSetupToken(setupToken)
	if err != nil {
		return "", "", false, users.User{}, err
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		return "", "", false, users.User{}, errors.New("nama pengguna wajib diisi")
	}
	if utf8.RuneCountInString(name) > 100 {
		return "", "", false, users.User{}, errors.New("nama pengguna maksimal 100 karakter")
	}
	if len(req.Password) < 6 {
		return "", "", false, users.User{}, errors.New("password minimal 6 karakter")
	}
	if req.Password != req.ConfirmPassword {
		return "", "", false, users.User{}, errors.New("konfirmasi password tidak sama")
	}

	existing, err := s.userRepository.FindByEmail(data.Email)
	if err == nil && existing.ID != uuid.Nil {
		return "", "", false, users.User{}, ErrOAuthEmailAlreadyRegistered
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", "", false, users.User{}, err
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return "", "", false, users.User{}, errors.New("gagal membuat password")
	}

	now := time.Now()
	newUser, err := s.userRepository.Create(users.User{
		Name:            name,
		Email:           data.Email,
		Password:        string(hashed),
		EmailVerifiedAt: &now,
	})
	if err != nil {
		if check, lookupErr := s.userRepository.FindByEmail(data.Email); lookupErr == nil && check.ID != uuid.Nil {
			return "", "", false, users.User{}, ErrOAuthEmailAlreadyRegistered
		}
		return "", "", false, users.User{}, err
	}

	if s.profileService != nil {
		profile, profErr := s.profileService.EnsureDefaultProfile(newUser.ID, newUser.Name, newUser.Email)
		if profErr != nil {
			_, _ = s.userRepository.Delete(newUser)
			return "", "", false, users.User{}, errors.New("gagal membuat profil user")
		}
		if data.Picture != "" && profile.AvatarURL == nil {
			pic := data.Picture
			if updatedProfile, upErr := s.profileService.Update(newUser.ID, userprofile.UpdateProfileRequest{AvatarURL: &pic}); upErr == nil {
				profile = updatedProfile
			}
		}
		newUser.Profile = profile
	}

	access, rawRefresh, err := s.issueAuthTokens(newUser.ID, data.Remember)
	if err != nil {
		return "", "", false, users.User{}, err
	}

	if s.pendingInvitationNotifier != nil {
		s.pendingInvitationNotifier.SyncPendingInvitationNotifications(newUser.ID, newUser.Email)
	}

	return access, rawRefresh, data.Remember, newUser, nil
}

func (s *service) issueAuthTokens(userID uuid.UUID, remember bool) (string, string, error) {
	access, err := GenerateToken(TokenData{UserID: userID, Role: ""})
	if err != nil {
		return "", "", errors.New("gagal membuat access token")
	}

	rawRefresh, hashRefresh, err := generateRefresh()
	if err != nil {
		return "", "", errors.New("gagal membuat refresh token")
	}

	lifespan := 4 * time.Hour
	if remember {
		lifespan = 7 * 24 * time.Hour
	}
	expires := time.Now().Add(lifespan)

	tokenID := uuid.New()
	familyID := tokenID
	if _, err := s.refreshRepository.Create(RefreshToken{
		ID:        tokenID,
		UserID:    userID,
		FamilyID:  &familyID,
		Token:     hashRefresh,
		ExpiresAt: expires,
	}); err != nil {
		return "", "", err
	}

	return access, rawRefresh, nil
}

func resolveGoogleDisplayName(gu googleUserInfo, email string) string {
	if name := strings.TrimSpace(gu.Name); name != "" {
		return truncateRunes(name, 100)
	}
	full := strings.TrimSpace(strings.TrimSpace(gu.GivenName) + " " + strings.TrimSpace(gu.FamilyName))
	if full != "" {
		return truncateRunes(full, 100)
	}
	if local, _, ok := strings.Cut(email, "@"); ok && strings.TrimSpace(local) != "" {
		return truncateRunes(strings.TrimSpace(local), 100)
	}
	return "Pengguna"
}

func sanitizeGooglePictureURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 255 || !strings.HasPrefix(trimmed, "https://") {
		return ""
	}
	return trimmed
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	count := 0
	for i := range s {
		if count == maxRunes {
			return s[:i]
		}
		count++
	}
	return s
}

func generateRefresh() (string, string, error) {
	base := make([]byte, 32)
	if _, err := rand.Read(base); err != nil {
		return "", "", err
	}
	raw := base64.RawURLEncoding.EncodeToString(base)
	sum := sha256.Sum256([]byte(raw))
	return raw, base64.RawURLEncoding.EncodeToString(sum[:]), nil
}

func (s *service) Login(loginRequest LoginRequest) (string, string, users.User, error) {
	email := strings.TrimSpace(strings.ToLower(loginRequest.Email))
	user, err := s.userRepository.FindByEmail(email)
	if err != nil {
		return "", "", users.User{}, errors.New("email atau password salah")
	}
	if bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(loginRequest.Password)) != nil {
		return "", "", users.User{}, errors.New("email atau password salah")
	}
	if user.EmailVerifiedAt == nil {
		return "", "", users.User{}, ErrEmailNotVerified
	}
	access, rawRefresh, err := s.issueAuthTokens(user.ID, loginRequest.RememberMe)
	if err != nil {
		return "", "", users.User{}, err
	}
	return access, rawRefresh, user, nil
}

func hashRaw(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (s *service) lockRefreshHash(hash string) func() {
	s.refreshMu.Lock()
	if s.refreshInFlight == nil {
		s.refreshInFlight = make(map[string]*sync.Mutex)
	}
	m, ok := s.refreshInFlight[hash]
	if !ok {
		if len(s.refreshInFlight) >= maxRefreshGraceCacheEntries {
			s.refreshInFlight = make(map[string]*sync.Mutex)
		}
		m = &sync.Mutex{}
		s.refreshInFlight[hash] = m
	}
	s.refreshMu.Unlock()

	m.Lock()
	return m.Unlock
}

func (s *service) getGraceRotation(oldHash string) (graceRotationEntry, bool) {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	if s.refreshGraceCache == nil {
		return graceRotationEntry{}, false
	}
	entry, ok := s.refreshGraceCache[oldHash]
	if !ok {
		return graceRotationEntry{}, false
	}
	if time.Now().After(entry.cachedUntil) {
		delete(s.refreshGraceCache, oldHash)
		return graceRotationEntry{}, false
	}
	return entry, true
}

func (s *service) putGraceRotation(oldHash string, entry graceRotationEntry) {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	if s.refreshGraceCache == nil {
		s.refreshGraceCache = make(map[string]graceRotationEntry)
	}
	now := time.Now()
	if len(s.refreshGraceCache) >= maxRefreshGraceCacheEntries {
		for k, v := range s.refreshGraceCache {
			if now.After(v.cachedUntil) {
				delete(s.refreshGraceCache, k)
			}
		}
		if len(s.refreshGraceCache) >= maxRefreshGraceCacheEntries {
			s.refreshGraceCache = make(map[string]graceRotationEntry)
		}
	}
	s.refreshGraceCache[oldHash] = entry
}

func (s *service) Refresh(raw string) (string, string, time.Time, users.User, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", time.Time{}, users.User{}, ErrInvalidRefreshToken
	}

	oldHash := hashRaw(trimmed)
	unlock := s.lockRefreshHash(oldHash)
	defer unlock()

	graceWindow := s.refreshGraceWindow
	if graceWindow == 0 {
		graceWindow = defaultRefreshGraceWindow
	}

	newRaw, newHash, err := generateRefresh()
	if err != nil {
		return "", "", time.Time{}, users.User{}, errors.New("gagal membuat refresh token baru")
	}

	rot, err := s.refreshRepository.Rotate(oldHash, newHash, graceWindow)
	if err != nil {
		return "", "", time.Time{}, users.User{}, err
	}

	effectiveRaw := newRaw
	effectiveExp := rot.ExpiresAt
	if rot.UsedGrace {
		cached, ok := s.getGraceRotation(oldHash)
		if !ok || cached.rawNewToken == "" {
			return "", "", time.Time{}, users.User{}, ErrInvalidRefreshToken
		}
		effectiveRaw = cached.rawNewToken
		effectiveExp = cached.expiresAt
	} else {
		s.putGraceRotation(oldHash, graceRotationEntry{
			rawNewToken: newRaw,
			expiresAt:   rot.ExpiresAt,
			userID:      rot.UserID,
			cachedUntil: time.Now().Add(graceWindow),
		})
	}

	user, err := s.userRepository.FindByID(rot.UserID)
	if err != nil {
		return "", "", time.Time{}, users.User{}, err
	}

	access, err := GenerateToken(TokenData{UserID: user.ID, Role: ""})
	if err != nil {
		return "", "", time.Time{}, users.User{}, errors.New("gagal membuat access token")
	}

	return access, effectiveRaw, effectiveExp, user, nil
}

func (s *service) Me(userID uuid.UUID) (MeResponse, error) {
	user, err := s.userRepository.FindByID(userID)
	if err != nil {
		return MeResponse{}, err
	}

	summary, err := s.buildSummary(userID, user.CreatedAt)
	if err != nil {
		return MeResponse{}, err
	}

	profile := user.Profile
	firstName := profile.FirstName
	if firstName == "" {
		firstName = user.Name
	}

	userProfile := MeUserProfile{
		FirstName:      firstName,
		LastName:       stringValue(profile.LastName),
		Phone:          stringValue(profile.Phone),
		Address:        stringValue(profile.Address),
		Bio:            stringValue(profile.Bio),
		AvatarURL:      stringValue(profile.AvatarURL),
		PeriodStartDay: common.NormalizePeriodStartDay(profile.PeriodStartDay),
		BuddyConfig:    stringValue(profile.BuddyConfig),
	}

	return MeResponse{
		Summary:     summary,
		UserProfile: userProfile,
		Data: MeData{
			ID:    user.ID,
			Name:  user.Name,
			Email: user.Email,
		},
	}, nil
}
func (s *service) Logout(raw string) error {
	hash := hashRaw(raw)
	rt, err := s.refreshRepository.FindValidByHash(hash)
	if err != nil {
		return err
	}
	return s.refreshRepository.Revoke(rt.ID)
}

func (s *service) Register(ctx context.Context, registerRequest users.UserRequest) (users.User, error) {
	email := strings.TrimSpace(strings.ToLower(registerRequest.Email))
	name := strings.TrimSpace(registerRequest.Name)

	hashed, err := bcrypt.GenerateFromPassword([]byte(registerRequest.Password), bcrypt.DefaultCost)
	if err != nil {
		return users.User{}, err
	}
	checkUser, _ := s.userRepository.FindByEmail(email)
	if checkUser.ID != uuid.Nil {
		return users.User{}, errors.New("email sudah terdaftar")
	}
	user := users.User{
		Name:     name,
		Email:    email,
		Password: string(hashed),
	}
	newUser, err := s.userRepository.Create(user)
	if err != nil {
		return users.User{}, err
	}
	if s.profileService != nil {
		if profile, err := s.profileService.EnsureDefaultProfile(newUser.ID, newUser.Name, newUser.Email); err == nil {
			newUser.Profile = profile
		} else {
			return users.User{}, errors.New("gagal membuat profil user")
		}
	}

	if err := s.sendVerificationEmailForUser(ctx, newUser); err != nil {
		log.Printf("[auth] gagal mengirim email verifikasi setelah registrasi user=%s: %v", newUser.ID, err)
	}

	if s.pendingInvitationNotifier != nil {
		s.pendingInvitationNotifier.SyncPendingInvitationNotifications(newUser.ID, newUser.Email)
	}

	return newUser, nil
}

func (s *service) sendVerificationEmailForUser(ctx context.Context, user users.User) error {
	if s.verificationRepository == nil {
		return nil
	}
	rawToken, tokenHash, err := generateRefresh()
	if err != nil {
		return errors.New("gagal membuat token verifikasi email")
	}
	if err := s.verificationRepository.InvalidateUnusedByUserID(user.ID); err != nil {
		return err
	}
	created, err := s.verificationRepository.Create(EmailVerificationToken{
		UserID:    user.ID,
		TokenHash: tokenHash,
		ExpiresAt: time.Now().Add(emailVerificationTokenTTL),
	})
	if err != nil {
		return err
	}
	if s.verificationMailer != nil {
		if sendErr := s.verificationMailer.SendEmailVerification(ctx, user.Email, user.Name, buildVerifyEmailURL(rawToken)); sendErr != nil {
			// Email tidak terkirim: hapus token agar cooldown resend tidak aktif
			// dan user bisa langsung mencoba kirim ulang.
			if delErr := s.verificationRepository.DeleteByID(created.ID); delErr != nil {
				log.Printf("[auth] gagal menghapus token verifikasi setelah pengiriman gagal: %v", delErr)
			}
			return sendErr
		}
	}
	return nil
}

func (s *service) VerifyEmail(rawToken string) error {
	token := strings.TrimSpace(rawToken)
	if token == "" || s.verificationRepository == nil {
		return ErrInvalidVerificationToken
	}
	return s.verificationRepository.ConsumeAndVerifyEmail(hashRaw(token))
}

func (s *service) ResendVerificationEmail(ctx context.Context, rawEmail string) error {
	email := strings.TrimSpace(strings.ToLower(rawEmail))
	if email == "" {
		return errors.New("email wajib diisi")
	}
	user, err := s.userRepository.FindByEmail(email)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	if user.EmailVerifiedAt != nil {
		return nil
	}
	if s.verificationRepository != nil {
		latest, err := s.verificationRepository.LatestByUserID(user.ID)
		if err == nil && time.Since(latest.CreatedAt) < emailVerificationResendDelay {
			return ErrVerificationCooldown
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
	}
	return s.sendVerificationEmailForUser(ctx, user)
}

func (s *service) ForgotPassword(ctx context.Context, rawEmail string) error {
	email := strings.TrimSpace(strings.ToLower(rawEmail))
	if email == "" {
		return errors.New("email wajib diisi")
	}
	user, err := s.userRepository.FindByEmail(email)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}

	rawToken, tokenHash, err := generateRefresh()
	if err != nil {
		return errors.New("gagal membuat token reset password")
	}
	if err := s.resetRepository.InvalidateUnusedByUserID(user.ID); err != nil {
		return err
	}
	if _, err := s.resetRepository.Create(PasswordResetToken{
		UserID:    user.ID,
		TokenHash: tokenHash,
		ExpiresAt: time.Now().Add(30 * time.Minute),
	}); err != nil {
		return err
	}

	if s.resetMailer != nil {
		return s.resetMailer.SendPasswordReset(ctx, user.Email, buildResetPasswordURL(rawToken))
	}
	return nil
}

func (s *service) ResetPassword(req ResetPasswordRequest) error {
	token := strings.TrimSpace(req.Token)
	if token == "" {
		return ErrInvalidResetToken
	}
	if len(req.NewPassword) < 6 {
		return errors.New("password baru minimal 6 karakter")
	}
	if req.NewPassword != req.ConfirmPassword {
		return errors.New("konfirmasi password tidak sama")
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		return errors.New("gagal membuat password")
	}
	return s.resetRepository.ConsumeAndUpdatePassword(hashRaw(token), string(hashed))
}

func (s *service) buildSummary(userID uuid.UUID, createdAt time.Time) (MeSummary, error) {
	totalTransaction, err := s.countTransactions(userID)
	if err != nil {
		return MeSummary{}, err
	}

	totalAccount, err := s.countAccounts(userID)
	if err != nil {
		return MeSummary{}, err
	}

	totalGroup, err := s.countGroups(userID)
	if err != nil {
		return MeSummary{}, err
	}

	durationMember := monthsBetween(createdAt, time.Now())

	return MeSummary{
		TotalTransaction: totalTransaction,
		TotalAccount:     totalAccount,
		TotalGroup:       totalGroup,
		DurationMember:   durationMember,
	}, nil
}

func (s *service) countTransactions(userID uuid.UUID) (int64, error) {
	var total int64
	if err := s.db.Table("transactions").
		Where(common.SQLUserVisibleTransactionScope("transactions"), userID, userID, userID).
		Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

func (s *service) countAccounts(userID uuid.UUID) (int64, error) {
	var total int64
	if err := s.db.Table("accounts").
		Joins("LEFT JOIN group_members gm ON gm.group_id = accounts.group_id AND gm.user_id = ? AND gm.is_active = true", userID).
		Where(
			"(accounts.scope = ? AND accounts.owner_user_id = ?) OR (accounts.scope = ? AND gm.user_id IS NOT NULL AND (accounts.is_shared = ? OR accounts.owner_user_id = ?))",
			"personal", userID, "group", true, userID,
		).
		Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

func (s *service) countGroups(userID uuid.UUID) (int64, error) {
	var total int64
	if err := s.db.Table("groups").
		Joins("JOIN group_members ON group_members.group_id = groups.id").
		Where("group_members.user_id = ? AND group_members.is_active = true", userID).
		Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

func stringValue(val *string) string {
	if val == nil {
		return ""
	}
	return *val
}

func monthsBetween(start, end time.Time) int64 {
	if end.Before(start) {
		return 0
	}
	years := end.Year() - start.Year()
	months := int(end.Month()) - int(start.Month())
	total := years*12 + months
	if end.Day() < start.Day() {
		total--
	}
	if total < 0 {
		return 0
	}
	return int64(total)
}
