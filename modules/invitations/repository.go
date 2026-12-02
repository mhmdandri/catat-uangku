package invitations

import (
	groupmembers "catatan-keuangan/modules/group_members"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Repository interface {
	SendInvitationGroup(invitation Invitation) (Invitation, error)
	AcceptInvitationGroup(invitation Invitation, member groupmembers.GroupMember) (Invitation, error)
	FindByID(id uuid.UUID) (Invitation, error)
	FindByToken(token string) (Invitation, error)
	FindActivePendingByGroupAndEmail(groupID uuid.UUID, email string) (Invitation, error)
	FindPendingByEmail(email string) ([]PendingInvitationResponse, error)
	FindPendingByGroupID(groupID uuid.UUID) ([]Invitation, error)
	UpdateStatus(id uuid.UUID, status string) (Invitation, error)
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
	err := r.db.Create(&invitation).Error
	return invitation, err
}

func (r *repository) AcceptInvitationGroup(invitation Invitation, member groupmembers.GroupMember) (Invitation, error) {
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&invitation).Error; err != nil {
			return err
		}
		var existing groupmembers.GroupMember
		err := tx.Where("group_id = ? AND user_id = ?", member.GroupID, member.UserID).First(&existing).Error
		if err == nil {
			if updateErr := tx.Model(&groupmembers.GroupMember{}).
				Where("id = ?", existing.ID).
				Updates(map[string]interface{}{
					"role":      member.Role,
					"joined_at": member.JoinedAt,
					"is_active": true,
				}).Error; updateErr != nil {
				return updateErr
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err := tx.Create(&member).Error; err != nil {
			return err
		}
		return nil
	})
	return invitation, err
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
		Select("i.id, i.group_id, g.name AS group_name, g.type AS group_type, i.inviter_user_id, u.name AS inviter_name, i.invitee_email, i.token, i.role, i.status, i.expired_at, i.created_at").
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

func (r *repository) UpdateStatus(id uuid.UUID, status string) (Invitation, error) {
	var invitation Invitation
	if err := r.db.Model(&Invitation{}).Where("id = ?", id).Update("status", status).Error; err != nil {
		return Invitation{}, err
	}
	err := r.db.Where("id = ?", id).First(&invitation).Error
	return invitation, err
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
