package invitations

import (
	"time"

	"github.com/google/uuid"
)

type PendingInvitationResponse struct {
	ID            uuid.UUID `json:"id"`
	GroupID       uuid.UUID `json:"group_id"`
	GroupName     string    `json:"group_name"`
	GroupType     string    `json:"group_type"`
	InviterUserID uuid.UUID `json:"inviter_user_id"`
	InviterName   string    `json:"inviter_name"`
	InviteeEmail  string    `json:"invitee_email"`
	Token         string    `json:"token"`
	Role          string    `json:"role"`
	Status        string    `json:"status"`
	ExpiredAt     time.Time `json:"expired_at"`
	CreatedAt     time.Time `json:"created_at"`
}
