package invitations

import (
	"catatan-keuangan/modules/common"
	groupmembers "catatan-keuangan/modules/group_members"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	// ErrInvitationNotPendingOrExpired returned when a pending invitation was concurrently modified or expired.
	ErrInvitationNotPendingOrExpired = errors.New("undangan tidak dalam status pending atau sudah kadaluarsa")
	// ErrInvitationNotPending returned when an invitation is no longer pending.
	ErrInvitationNotPending = errors.New("undangan tidak dalam status pending")
	// ErrAlreadyGroupMember returned when the user is already an active member of the target group.
	ErrAlreadyGroupMember = errors.New("user already joined this group")
)

type Repository interface {
	SendInvitationGroup(invitation Invitation) (Invitation, error)
	AcceptInvitationGroup(invitation Invitation, member groupmembers.GroupMember) (Invitation, error)
	FindByID(id uuid.UUID) (Invitation, error)
	FindByToken(token string) (Invitation, error)
	FindPreviewByToken(token string) (InvitationPreviewResponse, error)
	FindActivePendingByGroupAndEmail(groupID uuid.UUID, email string) (Invitation, error)
	FindPendingByEmail(email string) ([]PendingInvitationResponse, error)
	FindPendingByGroupID(groupID uuid.UUID) ([]Invitation, error)
	UpdateStatusIfPending(id uuid.UUID, status string, requireNotExpired bool) (Invitation, error)
	EnsureGroupAdmin(groupID, userID uuid.UUID) error
	IsUserAlreadyMember(groupID, userID uuid.UUID) (bool, error)
	IsEmailAlreadyMember(groupID uuid.UUID, email string) (bool, error)
	GetUserEmailByID(userID uuid.UUID) (string, error)
}

type repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *repository {
	return &repository{db}
}

func (r *repository) SendInvitationGroup(invitation Invitation) (Invitation, error) {
	return sendInvitationAtomic(r.db, invitation)
}

func (r *repository) AcceptInvitationGroup(invitation Invitation, member groupmembers.GroupMember) (Invitation, error) {
	var accepted Invitation
	err := r.db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		res := tx.Model(&Invitation{}).
			Where("id = ? AND status = ? AND expired_at > ?", invitation.ID, "pending", now).
			Update("status", "accepted")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrInvitationNotPendingOrExpired
		}

		var existing groupmembers.GroupMember
		err := tx.Where("group_id = ? AND user_id = ?", member.GroupID, member.UserID).First(&existing).Error
		if err == nil {
			if existing.IsActive {
				return ErrAlreadyGroupMember
			}
			if updateErr := tx.Model(&groupmembers.GroupMember{}).
				Where("id = ?", existing.ID).
				Updates(map[string]interface{}{
					"role":      member.Role,
					"joined_at": member.JoinedAt,
					"is_active": true,
				}).Error; updateErr != nil {
				return updateErr
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		} else if err := tx.Create(&member).Error; err != nil {
			return err
		}

		return tx.Where("id = ?", invitation.ID).First(&accepted).Error
	})
	return accepted, err
}

func (r *repository) FindByID(id uuid.UUID) (Invitation, error) {
	var invitation Invitation
	err := r.db.Where("id = ?", id).First(&invitation).Error
	return invitation, err
}

func (r *repository) FindByToken(token string) (Invitation, error) {
	var invitation Invitation
	err := r.db.Where("token = ?", token).First(&invitation).Error
	return invitation, err
}

func (r *repository) FindPreviewByToken(token string) (InvitationPreviewResponse, error) {
	var row InvitationPreviewResponse
	err := r.db.Table("invitations i").
		Select(`i.id, i.group_id, g.name AS group_name, g.type AS group_type,
			CASE
				WHEN g.created_at IS NOT NULL AND g.created_at > TIMESTAMP '1970-01-02' THEN g.created_at
				ELSE i.created_at
			END AS group_created_at,
			(SELECT COUNT(*) FROM group_members gm WHERE gm.group_id = i.group_id AND gm.is_active = true) AS member_count,
			i.inviter_user_id, u.name AS inviter_name, i.invitee_email, i.role, i.status, i.expired_at, i.created_at`).
		Joins("JOIN groups g ON g.id = i.group_id").
		Joins("JOIN users u ON u.id = i.inviter_user_id").
		Where("i.token = ?", token).
		Take(&row).Error
	return row, err
}

func (r *repository) FindActivePendingByGroupAndEmail(groupID uuid.UUID, email string) (Invitation, error) {
	var invitation Invitation
	err := r.db.
		Where("group_id = ? AND LOWER(invitee_email) = LOWER(?) AND status = ? AND expired_at > ?", groupID, email, "pending", time.Now()).
		First(&invitation).Error
	return invitation, err
}

func (r *repository) FindPendingByEmail(email string) ([]PendingInvitationResponse, error) {
	var rows []PendingInvitationResponse
	err := r.db.Table("invitations i").
		Select(`i.id, i.group_id, g.name AS group_name, g.type AS group_type,
			CASE
				WHEN g.created_at IS NOT NULL AND g.created_at > TIMESTAMP '1970-01-02' THEN g.created_at
				ELSE i.created_at
			END AS group_created_at,
			i.inviter_user_id, u.name AS inviter_name, i.invitee_email, i.token, i.role, i.status, i.expired_at, i.created_at`).
		Joins("JOIN groups g ON g.id = i.group_id").
		Joins("JOIN users u ON u.id = i.inviter_user_id").
		Where("LOWER(i.invitee_email) = LOWER(?) AND i.status = ? AND i.expired_at > ?", email, "pending", time.Now()).
		Order("i.created_at DESC").
		Scan(&rows).Error
	return rows, err
}

func (r *repository) FindPendingByGroupID(groupID uuid.UUID) ([]Invitation, error) {
	var list []Invitation
	err := r.db.
		Where("group_id = ? AND status = ? AND expired_at > ?", groupID, "pending", time.Now()).
		Order("created_at DESC").
		Find(&list).Error
	return list, err
}

func (r *repository) UpdateStatusIfPending(id uuid.UUID, status string, requireNotExpired bool) (Invitation, error) {
	var invitation Invitation
	err := r.db.Transaction(func(tx *gorm.DB) error {
		q := tx.Model(&Invitation{}).Where("id = ? AND status = ?", id, "pending")
		if requireNotExpired {
			q = q.Where("expired_at > ?", time.Now())
		}
		res := q.Update("status", status)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			if requireNotExpired {
				return ErrInvitationNotPendingOrExpired
			}
			return ErrInvitationNotPending
		}
		return tx.Where("id = ?", id).First(&invitation).Error
	})
	return invitation, err
}

func (r *repository) EnsureGroupAdmin(groupID, userID uuid.UUID) error {
	return common.EnsureGroupAdmin(r.db, groupID, userID)
}

func (r *repository) IsUserAlreadyMember(groupID, userID uuid.UUID) (bool, error) {
	var count int64
	err := r.db.Model(&groupmembers.GroupMember{}).
		Where("group_id = ? AND user_id = ? AND is_active = true", groupID, userID).
		Count(&count).Error
	return count > 0, err
}

func (r *repository) IsEmailAlreadyMember(groupID uuid.UUID, email string) (bool, error) {
	var count int64
	err := r.db.Table("group_members gm").
		Joins("JOIN users u ON u.id = gm.user_id").
		Where("gm.group_id = ? AND gm.is_active = true AND LOWER(u.email) = LOWER(?)", groupID, email).
		Count(&count).Error
	return count > 0, err
}

func (r *repository) GetUserEmailByID(userID uuid.UUID) (string, error) {
	var email string
	err := r.db.Table("users").Select("email").Where("id = ?", userID).Scan(&email).Error
	return email, err
}
