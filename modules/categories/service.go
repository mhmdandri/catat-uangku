package categories

import (
	"catatan-keuangan/modules/common"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrTransactionExists = errors.New("kategori sudah digunakan pada transaksi tidak bisa dihapus")
	ErrDefaultCategory   = errors.New("kategori bawaan tidak dapat dihapus")
)

type Service interface {
	Create(userID uuid.UUID, categoryRequest CategoryRequest) (Category, error)
	GetAllCategories(userID uuid.UUID, groupID *uuid.UUID) ([]Category, error)
	Delete(userID, id uuid.UUID, groupID *uuid.UUID) (Category, error)
}

type service struct {
	repository Repository
	db         *gorm.DB
}

func NewService(repository Repository, db *gorm.DB) *service {
	return &service{repository, db}
}

func (s *service) Create(userID uuid.UUID, categoryRequest CategoryRequest) (Category, error) {
	category := Category{
		Name:        categoryRequest.Name,
		Type:        categoryRequest.Type,
		Color:       categoryRequest.Color,
		Icon:        categoryRequest.Icon,
		OwnerUserID: &userID,
	}
	var groupID *uuid.UUID
	if categoryRequest.GroupID != nil {
		if err := s.ensureExists("groups", *categoryRequest.GroupID); err != nil {
			return Category{}, err
		}
		if err := common.EnsureGroupMember(s.db, *categoryRequest.GroupID, userID); err != nil {
			return Category{}, err
		}
		groupID = categoryRequest.GroupID
	}
	category.GroupID = groupID
	newCategory, err := s.repository.Create(category)
	return newCategory, err
}

func (s *service) GetAllCategories(userID uuid.UUID, groupID *uuid.UUID) ([]Category, error) {
	var categories []Category

	if groupID != nil {
		if err := common.EnsureGroupMember(s.db, *groupID, userID); err != nil {
			return nil, err
		}
		err := s.db.
			Model(&Category{}).
			Where(
				"categories.group_id = ? OR (categories.group_id IS NULL AND categories.owner_user_id = ?) OR (categories.group_id IS NULL AND categories.owner_user_id IS NULL)",
				*groupID, userID,
			).
			Order("CASE WHEN categories.group_id IS NOT NULL THEN 0 WHEN categories.owner_user_id IS NOT NULL THEN 1 ELSE 2 END ASC").
			Order("CASE WHEN categories.group_id IS NOT NULL OR categories.owner_user_id IS NOT NULL THEN categories.created_at END DESC NULLS LAST").
			Order("categories.created_at ASC").
			Find(&categories).Error
		return categories, err
	}

	err := s.db.
		Model(&Category{}).
		Where(
			"(categories.group_id IS NULL AND categories.owner_user_id = ?) OR (categories.group_id IS NULL AND categories.owner_user_id IS NULL) OR EXISTS (SELECT 1 FROM group_members gm WHERE gm.group_id = categories.group_id AND gm.user_id = ? AND gm.is_active = true)",
			userID, userID,
		).
		Order("CASE WHEN categories.group_id IS NULL AND categories.owner_user_id IS NOT NULL THEN 0 WHEN categories.group_id IS NOT NULL THEN 1 ELSE 2 END ASC").
		Order("CASE WHEN categories.group_id IS NOT NULL OR categories.owner_user_id IS NOT NULL THEN categories.created_at END DESC NULLS LAST").
		Order("categories.created_at ASC").
		Find(&categories).Error
	return categories, err
}

func (s *service) Delete(userID, id uuid.UUID, groupID *uuid.UUID) (Category, error) {
	var deleted Category
	err := s.db.Transaction(func(tx *gorm.DB) error {
		category, err := s.repository.FindByID(tx, id)
		if err != nil {
			return err
		}
		if err := s.ensureCanDelete(tx, category, userID, groupID); err != nil {
			return err
		}
		if err := s.ensureNoTransactions(tx, id); err != nil {
			return err
		}
		if err := s.repository.Delete(tx, category); err != nil {
			return err
		}
		deleted = category
		return nil
	})
	if err != nil {
		return Category{}, err
	}
	return deleted, nil
}

func (s *service) ensureCanDelete(tx *gorm.DB, category Category, userID uuid.UUID, groupID *uuid.UUID) error {
	if category.GroupID == nil && category.OwnerUserID == nil {
		return ErrDefaultCategory
	}

	if category.GroupID != nil {
		if groupID != nil && *category.GroupID != *groupID {
			return common.ErrForbidden
		}
		role, err := common.GetGroupMemberRole(tx, *category.GroupID, userID)
		if err != nil {
			return err
		}
		if category.OwnerUserID != nil {
			if *category.OwnerUserID != userID {
				return common.ErrForbidden
			}
			return nil
		}
		if role != "owner" && role != "admin" {
			return common.ErrForbidden
		}
		return nil
	}

	if groupID != nil {
		return common.ErrForbidden
	}
	if category.OwnerUserID == nil || *category.OwnerUserID != userID {
		return common.ErrForbidden
	}
	return nil
}

func (s *service) ensureNoTransactions(tx *gorm.DB, categoryID uuid.UUID) error {
	var count int64
	if err := tx.Table("transactions").
		Where("category_id = ?", categoryID).
		Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return ErrTransactionExists
	}
	return nil
}

func (s *service) ensureExists(table string, id uuid.UUID) error {
	var count int64
	if err := s.db.Table(table).Where("id = ?", id).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
