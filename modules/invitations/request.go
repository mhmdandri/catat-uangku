package invitations

import (
	"github.com/google/uuid"
)

type InvitationRequest struct {
	GroupID       uuid.UUID `json:"group_id" binding:"required"`
	InviterUserID uuid.UUID `json:"inviter_user_id" swaggerignore:"true"`
	InviteeEmail  string    `json:"invitee_email" binding:"required,email"`
	Role          string    `json:"role" binding:"required,oneof=admin member"`
}

type AcceptInvitationRequest struct {
	GroupID      *uuid.UUID `json:"group_id"`
	Token        string     `json:"token" binding:"required"`
	InviteeEmail string     `json:"invitee_email" binding:"omitempty,email"`
	UserID       uuid.UUID  `json:"user_id" swaggerignore:"true"`
}

type DeclineInvitationRequest struct {
	Token string `json:"token" binding:"required"`
}
