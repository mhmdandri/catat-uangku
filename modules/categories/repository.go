package categories

import (
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Repository interface {
	Create(category Category) (Category, error)
	GetAllCategories() ([]Category, error)
	FindByID(tx *gorm.DB, id uuid.UUID) (Category, error)
	Delete(tx *gorm.DB, category Category) error
}

type repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *repository {
	return &repository{db}
}

func (r *repository) Create(category Category) (Category, error) {
	err := r.db.Create(&category).Error
	return category, err
}

func (r *repository) GetAllCategories() ([]Category, error) {
	var categories []Category
	err := r.db.Find(&categories).Error
	return categories, err
}

func (r *repository) FindByID(tx *gorm.DB, id uuid.UUID) (Category, error) {
	db := tx
	if db == nil {
		db = r.db
	}
	var category Category
	err := db.First(&category, "id = ?", id).Error
	return category, err
}

func (r *repository) Delete(tx *gorm.DB, category Category) error {
	db := tx
	if db == nil {
		db = r.db
	}
	return db.Delete(&category).Error
}
