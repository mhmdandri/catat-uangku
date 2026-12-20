package notifications

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var ErrNotificationNotFound = errors.New("notifikasi tidak ditemukan")

type InvitationStatusRow struct {
	ID        uuid.UUID
	Status    string
	ExpiredAt time.Time
}

type PendingInvitationRow struct {
	ID            uuid.UUID
	GroupID       uuid.UUID
	GroupName     string
	InviterUserID uuid.UUID
	InviterName   string
	Token         string
	Role          string
	ExpiredAt     time.Time
}

type Repository interface {
	CreateBatch(items []Notification) error
	ListByUser(userID uuid.UUID, unreadOnly bool, page, limit int) ([]Notification, int64, error)
	CountUnread(userID uuid.UUID) (int64, error)
	MarkAsRead(userID, notificationID uuid.UUID, readAt time.Time) (Notification, error)
	MarkAllAsRead(userID uuid.UUID, readAt time.Time) (int64, error)
	MarkEntityAsRead(userID uuid.UUID, entityType string, entityID uuid.UUID, readAt time.Time) error
	Delete(userID, notificationID uuid.UUID) error
	ExistsForUserEntity(userID uuid.UUID, entityType string, entityID uuid.UUID) (bool, error)
	GetInvitationStatuses(ids []uuid.UUID) (map[uuid.UUID]InvitationStatusRow, error)
	GetActiveGroupMemberIDs(groupID uuid.UUID) ([]uuid.UUID, error)
	GetUserNameByID(userID uuid.UUID) (string, error)
	FindUserIDByEmail(email string) (uuid.UUID, bool, error)
	GetGroupNameByID(groupID uuid.UUID) (string, error)
	FindPendingInvitationsByEmail(email string, now time.Time) ([]PendingInvitationRow, error)
}

type repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *repository {
	return &repository{db: db}
}

func (r *repository) CreateBatch(items []Notification) error {
	if len(items) == 0 {
		return nil
	}
	return r.db.CreateInBatches(&items, 100).Error
}

func (r *repository) ListByUser(userID uuid.UUID, unreadOnly bool, page, limit int) ([]Notification, int64, error) {
	q := r.db.Model(&Notification{}).Where("user_id = ?", userID)
	if unreadOnly {
		q = q.Where("read_at IS NULL")
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * limit
	var items []Notification
	if err := q.
		Order("created_at DESC, id DESC").
		Offset(offset).
		Limit(limit).
		Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *repository) CountUnread(userID uuid.UUID) (int64, error) {
	var count int64
	err := r.db.Model(&Notification{}).
		Where("user_id = ? AND read_at IS NULL", userID).
		Count(&count).Error
	return count, err
}

func (r *repository) MarkAsRead(userID, notificationID uuid.UUID, readAt time.Time) (Notification, error) {
	var item Notification
	if err := r.db.Where("id = ? AND user_id = ?", notificationID, userID).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Notification{}, ErrNotificationNotFound
		}
		return Notification{}, err
	}

	if item.ReadAt == nil {
		if err := r.db.Model(&Notification{}).
			Where("id = ? AND user_id = ? AND read_at IS NULL", notificationID, userID).
			Update("read_at", readAt).Error; err != nil {
			return Notification{}, err
		}
		item.ReadAt = &readAt
	}
	return item, nil
}

func (r *repository) MarkAllAsRead(userID uuid.UUID, readAt time.Time) (int64, error) {
	res := r.db.Model(&Notification{}).
		Where("user_id = ? AND read_at IS NULL", userID).
		Update("read_at", readAt)
	return res.RowsAffected, res.Error
}

func (r *repository) MarkEntityAsRead(userID uuid.UUID, entityType string, entityID uuid.UUID, readAt time.Time) error {
	return r.db.Model(&Notification{}).
		Where("user_id = ? AND entity_type = ? AND entity_id = ? AND read_at IS NULL", userID, entityType, entityID).
		Update("read_at", readAt).Error
}

func (r *repository) Delete(userID, notificationID uuid.UUID) error {
	res := r.db.Where("id = ? AND user_id = ?", notificationID, userID).Delete(&Notification{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotificationNotFound
	}
	return nil
}

func (r *repository) ExistsForUserEntity(userID uuid.UUID, entityType string, entityID uuid.UUID) (bool, error) {
	var count int64
	err := r.db.Model(&Notification{}).
		Where("user_id = ? AND entity_type = ? AND entity_id = ?", userID, entityType, entityID).
		Count(&count).Error
	return count > 0, err
}

func (r *repository) GetInvitationStatuses(ids []uuid.UUID) (map[uuid.UUID]InvitationStatusRow, error) {
	result := make(map[uuid.UUID]InvitationStatusRow, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	var rows []InvitationStatusRow
	if err := r.db.Table("invitations").
		Select("id, status, expired_at").
		Where("id IN ?", ids).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.ID] = row
	}
	return result, nil
}

func (r *repository) GetActiveGroupMemberIDs(groupID uuid.UUID) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	err := r.db.Table("group_members").
		Select("user_id").
		Where("group_id = ? AND is_active = true", groupID).
		Scan(&ids).Error
	return ids, err
}

func (r *repository) GetUserNameByID(userID uuid.UUID) (string, error) {
	var name string
	err := r.db.Table("users").Select("name").Where("id = ?", userID).Scan(&name).Error
	return strings.TrimSpace(name), err
}

func (r *repository) FindUserIDByEmail(email string) (uuid.UUID, bool, error) {
	cleaned := strings.TrimSpace(strings.ToLower(email))
	if cleaned == "" {
		return uuid.Nil, false, nil
	}
	var row struct {
		ID uuid.UUID
	}
	err := r.db.Table("users").
		Select("id").
		Where("LOWER(email) = LOWER(?)", cleaned).
		Take(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return uuid.Nil, false, nil
		}
		return uuid.Nil, false, err
	}
	return row.ID, row.ID != uuid.Nil, nil
}

func (r *repository) GetGroupNameByID(groupID uuid.UUID) (string, error) {
	var name string
	err := r.db.Table("groups").Select("name").Where("id = ?", groupID).Scan(&name).Error
	return strings.TrimSpace(name), err
}

func (r *repository) FindPendingInvitationsByEmail(email string, now time.Time) ([]PendingInvitationRow, error) {
	cleaned := strings.TrimSpace(strings.ToLower(email))
	if cleaned == "" {
		return nil, nil
	}
	var rows []PendingInvitationRow
	err := r.db.Table("invitations i").
		Select("i.id, i.group_id, g.name AS group_name, i.inviter_user_id, u.name AS inviter_name, i.token, i.role, i.expired_at").
		Joins("JOIN groups g ON g.id = i.group_id").
		Joins("JOIN users u ON u.id = i.inviter_user_id").
		Where("LOWER(i.invitee_email) = LOWER(?) AND i.status = ? AND i.expired_at > ?", cleaned, "pending", now).
		Order("i.created_at DESC").
		Scan(&rows).Error
	return rows, err
}
