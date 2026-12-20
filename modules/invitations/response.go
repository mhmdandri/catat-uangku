package invitations

import (
	"time"

	"github.com/google/uuid"
)

type PendingInvitationResponse struct {
	ID             uuid.UUID `gorm:"column:id" json:"id"`
	GroupID        uuid.UUID `gorm:"column:group_id" json:"group_id"`
	GroupName      string    `gorm:"column:group_name" json:"group_name"`
	GroupType      string    `gorm:"column:group_type" json:"group_type"`
	GroupCreatedAt time.Time `gorm:"column:group_created_at" json:"group_created_at"`
	InviterUserID  uuid.UUID `gorm:"column:inviter_user_id" json:"inviter_user_id"`
	InviterName    string    `gorm:"column:inviter_name" json:"inviter_name"`
	InviteeEmail   string    `gorm:"column:invitee_email" json:"invitee_email"`
	Token          string    `gorm:"column:token" json:"token"`
	Role           string    `gorm:"column:role" json:"role"`
	Status         string    `gorm:"column:status" json:"status"`
	ExpiredAt      time.Time `gorm:"column:expired_at" json:"expired_at"`
	CreatedAt      time.Time `gorm:"column:created_at" json:"created_at"`
}

type InvitationPreviewResponse struct {
	ID             uuid.UUID `gorm:"column:id" json:"id"`
	GroupID        uuid.UUID `gorm:"column:group_id" json:"group_id"`
	GroupName      string    `gorm:"column:group_name" json:"group_name"`
	GroupType      string    `gorm:"column:group_type" json:"group_type"`
	GroupCreatedAt time.Time `gorm:"column:group_created_at" json:"group_created_at"`
	MemberCount    int64     `gorm:"column:member_count" json:"member_count"`
	InviterUserID  uuid.UUID `gorm:"column:inviter_user_id" json:"inviter_user_id"`
	InviterName    string    `gorm:"column:inviter_name" json:"inviter_name"`
	InviteeEmail   string    `gorm:"column:invitee_email" json:"invitee_email"`
	Role           string    `gorm:"column:role" json:"role"`
	Status         string    `gorm:"column:status" json:"status"`
	ExpiredAt      time.Time `gorm:"column:expired_at" json:"expired_at"`
	CreatedAt      time.Time `gorm:"column:created_at" json:"created_at"`
}
