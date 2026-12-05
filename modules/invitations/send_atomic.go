package invitations

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

var (
	// ErrDuplicatePendingInvitation returned when an active pending invitation already exists for the group and email.
	ErrDuplicatePendingInvitation = errors.New("undangan aktif untuk email ini sudah dikirim")
	// ErrInviteeAlreadyMember returned when the invited email already belongs to an active group member.
	ErrInviteeAlreadyMember = errors.New("user dengan email tersebut sudah menjadi anggota grup")
)

func sendInvitationAtomic(db *gorm.DB, invitation Invitation) (Invitation, error) {
	invitation.InviteeEmail = strings.TrimSpace(strings.ToLower(invitation.InviteeEmail))
	err := db.Transaction(func(tx *gorm.DB) error {
		if tx.Dialector != nil && tx.Dialector.Name() == "postgres" {
			lockKey := fmt.Sprintf("invite:%s:%s", invitation.GroupID, invitation.InviteeEmail)
			if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?))", lockKey).Error; err != nil {
				return err
			}
		}

		var memberCount int64
		if err := tx.Table("group_members gm").
			Joins("JOIN users u ON u.id = gm.user_id").
			Where("gm.group_id = ? AND gm.is_active = true AND LOWER(u.email) = LOWER(?)", invitation.GroupID, invitation.InviteeEmail).
			Count(&memberCount).Error; err != nil {
			return err
		}
		if memberCount > 0 {
			return ErrInviteeAlreadyMember
		}

		now := time.Now()
		if err := tx.Model(&Invitation{}).
			Where("group_id = ? AND LOWER(invitee_email) = LOWER(?) AND status = ? AND expired_at <= ?",
				invitation.GroupID, invitation.InviteeEmail, "pending", now).
			Update("status", "expired").Error; err != nil {
			return err
		}

		var activeCount int64
		if err := tx.Model(&Invitation{}).
			Where("group_id = ? AND LOWER(invitee_email) = LOWER(?) AND status = ? AND expired_at > ?",
				invitation.GroupID, invitation.InviteeEmail, "pending", now).
			Count(&activeCount).Error; err != nil {
			return err
		}
		if activeCount > 0 {
			return ErrDuplicatePendingInvitation
		}

		if err := tx.Create(&invitation).Error; err != nil {
			if isUniqueViolation(err) {
				return ErrDuplicatePendingInvitation
			}
			return err
		}
		return nil
	})
	return invitation, err
}

func isUniqueViolation(err error) bool {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	var pgErr interface{ SQLState() string }
	if errors.As(err, &pgErr) && pgErr.SQLState() == "23505" {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "uq_pending_invitation_group_email") || strings.Contains(msg, "23505")
}
