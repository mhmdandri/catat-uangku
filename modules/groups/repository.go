package groups

import (
	groupmembers "catatan-keuangan/modules/group_members"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Repository interface {
	Create(group Group) (Group, error)
	FindByID(ID uuid.UUID) (Group, error)
	FindGroupByUserID(userID uuid.UUID) ([]Group, error)
	Update(ID uuid.UUID, name, groupType string, periodStartDay *int) error
	Delete(ID uuid.UUID) error
	FindActiveMember(groupID, userID uuid.UUID) (groupmembers.GroupMember, error)
	DeactivateMember(groupID, userID uuid.UUID) error
}

type repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *repository {
	return &repository{db}
}

func (r *repository) Create(group Group) (Group, error) {
	err := r.db.Create(&group).Error
	return group, err
}

func (r *repository) FindByID(ID uuid.UUID) (Group, error) {
	var group Group
	err := r.db.
		Preload("GroupMembers", func(db *gorm.DB) *gorm.DB {
			return db.Where("is_active = ?", true).Order("joined_at ASC")
		}).
		First(&group, "id = ?", ID).Error
	if err != nil {
		return group, err
	}
	groupsSlice := []Group{group}
	if err := r.enrichMemberUsers(groupsSlice); err != nil {
		return group, err
	}
	return groupsSlice[0], nil
}

func (r *repository) FindGroupByUserID(userID uuid.UUID) ([]Group, error) {
	var groups []Group
	err := r.db.
		Preload("GroupMembers", func(db *gorm.DB) *gorm.DB {
			return db.Where("is_active = ?", true).Order("joined_at ASC")
		}).
		Joins("JOIN group_members ON group_members.group_id = groups.id").
		Where("group_members.user_id = ? AND group_members.is_active = true", userID).
		Distinct("groups.*").
		Order("groups.created_at DESC").
		Find(&groups).Error
	if err != nil {
		return nil, err
	}
	if err := r.enrichMemberUsers(groups); err != nil {
		return nil, err
	}
	return groups, nil
}

func (r *repository) Update(ID uuid.UUID, name, groupType string, periodStartDay *int) error {
	updates := map[string]interface{}{
		"name": name,
		"type": groupType,
	}
	if periodStartDay != nil {
		updates["period_start_day"] = *periodStartDay
	}
	return r.db.Model(&Group{}).
		Where("id = ?", ID).
		Updates(updates).Error
}

func (r *repository) Delete(ID uuid.UUID) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`
			UPDATE categories
			SET group_id = NULL
			WHERE group_id = ?
			  AND owner_user_id IS NOT NULL
			  AND EXISTS (
				SELECT 1 FROM transactions t
				WHERE t.category_id = categories.id
				  AND t.scope = 'personal'
			  )
		`, ID).Error; err != nil {
			return err
		}
		return tx.Delete(&Group{}, "id = ?", ID).Error
	})
}

func (r *repository) FindActiveMember(groupID, userID uuid.UUID) (groupmembers.GroupMember, error) {
	var member groupmembers.GroupMember
	err := r.db.
		Where("group_id = ? AND user_id = ? AND is_active = true", groupID, userID).
		First(&member).Error
	return member, err
}

func (r *repository) DeactivateMember(groupID, userID uuid.UUID) error {
	return r.db.Model(&groupmembers.GroupMember{}).
		Where("group_id = ? AND user_id = ? AND is_active = true", groupID, userID).
		Update("is_active", false).Error
}

func (r *repository) enrichMemberUsers(groups []Group) error {
	userIDSet := make(map[uuid.UUID]struct{})
	for _, g := range groups {
		for _, m := range g.GroupMembers {
			userIDSet[m.UserID] = struct{}{}
		}
	}
	if len(userIDSet) == 0 {
		return nil
	}

	userIDs := make([]uuid.UUID, 0, len(userIDSet))
	for id := range userIDSet {
		userIDs = append(userIDs, id)
	}

	type userRow struct {
		ID    uuid.UUID
		Name  string
		Email string
	}
	var rows []userRow
	if err := r.db.Table("users").
		Select("id, name, email").
		Where("id IN ?", userIDs).
		Scan(&rows).Error; err != nil {
		return err
	}

	byID := make(map[uuid.UUID]userRow, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}

	for gi := range groups {
		for mi := range groups[gi].GroupMembers {
			if u, ok := byID[groups[gi].GroupMembers[mi].UserID]; ok {
				groups[gi].GroupMembers[mi].UserName = u.Name
				groups[gi].GroupMembers[mi].UserEmail = u.Email
			}
		}
	}
	return nil
}
