package auth

import (
	"catatan-keuangan/config"
	"crypto/sha256"
	"errors"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const googleSetupPurpose = "oauth_setup"

type TokenData struct {
	UserID uuid.UUID
	Role   string
}

type GoogleSetupData struct {
	GoogleID string
	Email    string
	Name     string
	Picture  string
	Remember bool
}

type googleSetupClaims struct {
	Purpose  string `json:"purpose"`
	Email    string `json:"email"`
	Name     string `json:"name"`
	Picture  string `json:"picture,omitempty"`
	Remember bool   `json:"remember"`
	jwt.RegisteredClaims
}

func GenerateToken(data TokenData) (string, error) {
	claims := jwt.MapClaims{
		"iss":  config.Cfg.JWTIssuer,
		"aud":  config.Cfg.JWTAudience,
		"sub":  data.UserID.String(),
		"role": data.Role,
		"exp":  time.Now().Add(15 * time.Minute).Unix(),
		"iat":  time.Now().Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(config.Cfg.JWTSecret))
}

func oauthSetupSigningKey() ([]byte, error) {
	if config.Cfg == nil || strings.TrimSpace(config.Cfg.JWTSecret) == "" {
		return nil, errors.New("konfigurasi JWT secret belum diset")
	}
	sum := sha256.Sum256([]byte(config.Cfg.JWTSecret + "|oauth_setup"))
	return sum[:], nil
}

func oauthSetupAudience() string {
	if config.Cfg != nil && strings.TrimSpace(config.Cfg.JWTAudience) != "" {
		return config.Cfg.JWTAudience + ":oauth-setup"
	}
	return "oauth-setup"
}

func oauthSetupIssuer() string {
	if config.Cfg != nil {
		return config.Cfg.JWTIssuer
	}
	return ""
}

func GenerateGoogleSetupToken(data GoogleSetupData) (string, error) {
	key, err := oauthSetupSigningKey()
	if err != nil {
		return "", err
	}
	now := time.Now()
	claims := googleSetupClaims{
		Purpose:  googleSetupPurpose,
		Email:    strings.TrimSpace(strings.ToLower(data.Email)),
		Name:     strings.TrimSpace(data.Name),
		Picture:  strings.TrimSpace(data.Picture),
		Remember: data.Remember,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    oauthSetupIssuer(),
			Subject:   data.GoogleID,
			Audience:  jwt.ClaimStrings{oauthSetupAudience()},
			ExpiresAt: jwt.NewNumericDate(now.Add(30 * time.Minute)),
			IssuedAt:  jwt.NewNumericDate(now),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(key)
}

func ParseGoogleSetupToken(tokenStr string) (GoogleSetupData, error) {
	trimmed := strings.TrimSpace(tokenStr)
	if trimmed == "" {
		return GoogleSetupData{}, ErrInvalidGoogleSetupToken
	}
	key, err := oauthSetupSigningKey()
	if err != nil {
		return GoogleSetupData{}, err
	}

	claims := &googleSetupClaims{}
	opts := []jwt.ParserOption{
		jwt.WithAllAudiences(oauthSetupAudience()),
		jwt.WithExpirationRequired(),
	}
	if iss := oauthSetupIssuer(); iss != "" {
		opts = append(opts, jwt.WithIssuer(iss))
	}

	parsed, err := jwt.ParseWithClaims(trimmed, claims, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("metode signing tidak valid")
		}
		return key, nil
	}, opts...)
	if err != nil || !parsed.Valid || claims.Purpose != googleSetupPurpose {
		return GoogleSetupData{}, ErrInvalidGoogleSetupToken
	}

	email := strings.TrimSpace(strings.ToLower(claims.Email))
	if email == "" {
		return GoogleSetupData{}, ErrInvalidGoogleSetupToken
	}

	return GoogleSetupData{
		GoogleID: claims.Subject,
		Email:    email,
		Name:     strings.TrimSpace(claims.Name),
		Picture:  strings.TrimSpace(claims.Picture),
		Remember: claims.Remember,
	}, nil
}
