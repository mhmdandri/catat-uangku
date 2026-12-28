package auth

import (
	"catatan-keuangan/modules/users"

	"github.com/google/uuid"
)

type MeSummary struct {
	TotalTransaction int64 `json:"totalTransaction"`
	TotalAccount     int64 `json:"totalAccount"`
	TotalGroup       int64 `json:"totalGroup"`
	DurationMember   int64 `json:"durationMember"`
}

type MeUserProfile struct {
	FirstName      string `json:"firstName"`
	LastName       string `json:"lastName"`
	Phone          string `json:"phone"`
	Address        string `json:"address"`
	Bio            string `json:"bio"`
	AvatarURL      string `json:"avatarUrl"`
	PeriodStartDay int    `json:"periodStartDay"`
	BuddyConfig    string `json:"buddyConfig,omitempty"`
}

type MeData struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Email string    `json:"email"`
}

type MeResponse struct {
	Summary     MeSummary     `json:"summary"`
	UserProfile MeUserProfile `json:"userProfile"`
	Data        MeData        `json:"data"`
}

type GoogleSetupInfoResponse struct {
	Name    string `json:"name"`
	Email   string `json:"email"`
	Picture string `json:"picture,omitempty"`
}

type GoogleCallbackResult struct {
	NeedsSetup   bool
	AccessToken  string
	RefreshToken string
	SetupToken   string
	User         users.User
}
