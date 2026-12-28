package users

import (
	"catatan-keuangan/modules/mailer"
	userprofile "catatan-keuangan/modules/user_profile"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const emailChangeTokenTTL = 30 * time.Minute

var (
	ErrOAuthNoLocalPassword = errors.New("akun ini terhubung dengan Google dan belum memiliki password lokal; gunakan fitur lupa password untuk mengatur password")
)

type SessionRevoker interface {
	RevokeAllByUserID(userID uuid.UUID) error
}

type EmailChangeMailer interface {
	SendEmailChangeVerification(ctx context.Context, toEmail, userName, verifyURL string) error
}

type Service interface {
	FindAll() ([]User, error)
	FindByID(ID uuid.UUID) (User, error)
	Create(userRequest UserRequest) (User, error)
	Update(ID uuid.UUID, userRequest UpdateUserRequest) (User, error)
	Delete(ID uuid.UUID) (User, error)
	ChangePassword(userID uuid.UUID, req ChangePasswordRequest) error
	RequestEmailChange(ctx context.Context, userID uuid.UUID, req RequestEmailChangeRequest) error
	ConfirmEmailChange(rawToken string) error
}

type service struct {
	repository      Repository
	profileService  userprofile.Service
	sessionRevoker  SessionRevoker
	emailChangeRepo EmailChangeRepository
	emailMailer     EmailChangeMailer
}

func NewService(repository Repository, profileService userprofile.Service) *service {
	return &service{repository: repository, profileService: profileService}
}

func (s *service) WithSessionRevoker(revoker SessionRevoker) *service {
	s.sessionRevoker = revoker
	return s
}

func (s *service) WithEmailChange(repo EmailChangeRepository, m EmailChangeMailer) *service {
	s.emailChangeRepo = repo
	s.emailMailer = m
	return s
}

func (s *service) FindAll() ([]User, error) {
	return s.repository.FindAll()
}

func (s *service) FindByID(ID uuid.UUID) (User, error) {
	return s.repository.FindByID(ID)
}

func (s *service) Create(userRequest UserRequest) (User, error) {
	hashPassword, err := bcrypt.GenerateFromPassword([]byte(userRequest.Password), bcrypt.DefaultCost)
	if err != nil {
		return User{}, errors.New("gagal membuat password")
	}
	user := User{
		Name:     strings.TrimSpace(userRequest.Name),
		Email:    strings.TrimSpace(strings.ToLower(userRequest.Email)),
		Password: string(hashPassword),
	}
	newUser, err := s.repository.Create(user)
	if err != nil {
		return User{}, err
	}
	if s.profileService != nil {
		profile, err := s.profileService.EnsureDefaultProfile(newUser.ID, newUser.Name, newUser.Email)
		if err != nil {
			return User{}, err
		}
		newUser.Profile = profile
	}
	return newUser, nil
}

// Update hanya memperbarui field allowlist (Name). Email dan password tidak boleh diubah lewat sini.
func (s *service) Update(ID uuid.UUID, userRequest UpdateUserRequest) (User, error) {
	user, err := s.repository.FindByID(ID)
	if err != nil {
		return User{}, err
	}
	name := strings.TrimSpace(userRequest.Name)
	if name == "" {
		return User{}, errors.New("nama tidak boleh kosong")
	}
	if utf8.RuneCountInString(name) > 100 {
		return User{}, errors.New("nama maksimal 100 karakter")
	}
	user.Name = name
	return s.repository.Update(user)
}

func (s *service) Delete(ID uuid.UUID) (User, error) {
	user, err := s.repository.FindByID(ID)
	if err != nil {
		return User{}, err
	}
	if s.sessionRevoker != nil {
		_ = s.sessionRevoker.RevokeAllByUserID(ID)
	}
	return s.repository.Delete(user)
}

func hasLocalBcryptPassword(storedHash string) bool {
	trimmed := strings.TrimSpace(storedHash)
	if trimmed == "" {
		return false
	}
	_, err := bcrypt.Cost([]byte(trimmed))
	return err == nil
}

func (s *service) ChangePassword(userID uuid.UUID, req ChangePasswordRequest) error {
	user, err := s.repository.FindByID(userID)
	if err != nil {
		return err
	}
	if !hasLocalBcryptPassword(user.Password) {
		return ErrOAuthNoLocalPassword
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.OldPassword)); err != nil {
		return errors.New("password lama salah")
	}
	if len(req.NewPassword) < 6 {
		return errors.New("password baru minimal 6 karakter")
	}
	if req.NewPassword != req.ConfirmPassword {
		return errors.New("konfirmasi password tidak sama")
	}
	if req.NewPassword == req.OldPassword {
		return errors.New("password baru tidak boleh sama dengan password lama")
	}
	hashPassword, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		return errors.New("gagal membuat password")
	}
	user.Password = string(hashPassword)
	if _, err := s.repository.Update(user); err != nil {
		return err
	}
	if s.sessionRevoker != nil {
		if err := s.sessionRevoker.RevokeAllByUserID(userID); err != nil {
			return err
		}
	}
	return nil
}

func (s *service) RequestEmailChange(ctx context.Context, userID uuid.UUID, req RequestEmailChangeRequest) error {
	if s.emailChangeRepo == nil {
		return errors.New("layanan perubahan email belum tersedia")
	}

	user, err := s.repository.FindByID(userID)
	if err != nil {
		return err
	}
	if !hasLocalBcryptPassword(user.Password) {
		return ErrOAuthNoLocalPassword
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.CurrentPassword)); err != nil {
		return errors.New("password saat ini salah")
	}

	newEmail := strings.TrimSpace(strings.ToLower(req.NewEmail))
	if newEmail == "" || strings.EqualFold(newEmail, user.Email) {
		return errors.New("email baru harus berbeda dari email saat ini")
	}

	existing, err := s.repository.FindByEmail(newEmail)
	if err == nil && existing.ID != uuid.Nil {
		return ErrEmailAlreadyInUse
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}

	rawToken, tokenHash, err := generateOpaqueToken()
	if err != nil {
		return errors.New("gagal membuat token verifikasi email baru")
	}

	if err := s.emailChangeRepo.InvalidateUnusedByUserID(userID); err != nil {
		return err
	}
	if _, err := s.emailChangeRepo.Create(EmailChangeToken{
		UserID:    userID,
		NewEmail:  newEmail,
		TokenHash: tokenHash,
		ExpiresAt: time.Now().Add(emailChangeTokenTTL),
	}); err != nil {
		return err
	}

	if s.emailMailer != nil {
		verifyURL := fmt.Sprintf(
			"%s/auth/verify-email-change?token=%s",
			mailer.FrontendBaseURL(),
			url.QueryEscape(rawToken),
		)
		return s.emailMailer.SendEmailChangeVerification(ctx, newEmail, user.Name, verifyURL)
	}
	return nil
}

func (s *service) ConfirmEmailChange(rawToken string) error {
	trimmed := strings.TrimSpace(rawToken)
	if trimmed == "" || s.emailChangeRepo == nil {
		return ErrInvalidEmailChangeToken
	}
	sum := sha256.Sum256([]byte(trimmed))
	tokenHash := base64.RawURLEncoding.EncodeToString(sum[:])

	userID, err := s.emailChangeRepo.ConsumeAndApplyEmailChange(tokenHash)
	if err != nil {
		return err
	}
	if s.sessionRevoker != nil && userID != uuid.Nil {
		_ = s.sessionRevoker.RevokeAllByUserID(userID)
	}
	return nil
}

func generateOpaqueToken() (string, string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	raw := base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(raw))
	return raw, base64.RawURLEncoding.EncodeToString(sum[:]), nil
}
