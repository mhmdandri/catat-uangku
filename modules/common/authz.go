package common

import (
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var ErrForbidden = errors.New("forbidden")

func EnsureGroupMember(db *gorm.DB, groupID, userID uuid.UUID) error {
	_, err := GetGroupMemberRole(db, groupID, userID)
	return err
}

func GetGroupMemberRole(db *gorm.DB, groupID, userID uuid.UUID) (string, error) {
	var role string
	err := db.Table("group_members").
		Select("role").
		Where("group_id = ? AND user_id = ? AND is_active = true", groupID, userID).
		Limit(1).
		Scan(&role).Error
	if err != nil {
		return "", err
	}
	if role == "" {
		return "", ErrForbidden
	}
	return role, nil
}

func EnsureGroupAdmin(db *gorm.DB, groupID, userID uuid.UUID) error {
	role, err := GetGroupMemberRole(db, groupID, userID)
	if err != nil {
		return err
	}
	if role != "owner" && role != "admin" {
		return ErrForbidden
	}
	return nil
}

func EnsureGroupOwner(db *gorm.DB, groupID, userID uuid.UUID) error {
	role, err := GetGroupMemberRole(db, groupID, userID)
	if err != nil {
		return err
	}
	if role != "owner" {
		return ErrForbidden
	}
	return nil
}
