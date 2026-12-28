package common

import (
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var ErrForbidden = errors.New("forbidden")

// SQLClauseExcludeOtherNonSharedGroupAccount mengecualikan transaksi yang terhubung
// dengan akun grup non-shared milik anggota lain (M03 #3 Opsi A: privasi penuh).
// Parameter: (txTableAlias, userID).
func SQLNotUsingOtherPrivateGroupAccount(txAlias string) string {
	return `NOT EXISTS (
		SELECT 1
		FROM transaction_lines tl_priv
		JOIN accounts a_priv ON a_priv.id = tl_priv.account_id
		WHERE tl_priv.transaction_id = ` + txAlias + `.id
		  AND a_priv.scope = 'group'
		  AND a_priv.is_shared = false
		  AND a_priv.owner_user_id <> ?
	)`
}

// SQLUserVisibleTransactionScope menyaring transaksi milik user:
// transaksi personal milik user, ATAU transaksi grup milik user di mana user masih anggota aktif (M03 #5 Opsi A).
// Membutuhkan 3 argumen UUID berurutan: userID, userID, userID.
func SQLUserVisibleTransactionScope(txAlias string) string {
	return `(
		(` + txAlias + `.scope = 'personal' AND ` + txAlias + `.created_by_user_id = ?)
		OR (
			` + txAlias + `.scope = 'group'
			AND ` + txAlias + `.created_by_user_id = ?
			AND EXISTS (
				SELECT 1 FROM group_members gm_vis
				WHERE gm_vis.group_id = ` + txAlias + `.group_id
				  AND gm_vis.user_id = ?
				  AND gm_vis.is_active = true
			)
		)
	)`
}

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

// EvaluateAccountRead menerapkan authorization matrix baca akun (M03).
// activeRole adalah role membership aktif user pada groupID ("owner", "admin", "member"), atau "" jika bukan anggota aktif.
func EvaluateAccountRead(scope string, ownerUserID uuid.UUID, groupID *uuid.UUID, isShared bool, requesterID uuid.UUID, activeRole string) bool {
	switch scope {
	case "personal":
		return ownerUserID == requesterID
	case "group":
		if groupID == nil || activeRole == "" {
			return false
		}
		return ownerUserID == requesterID || isShared
	default:
		return false
	}
}

// EvaluateAccountManage menerapkan authorization matrix ubah/hapus akun (M03 #1 & #2).
// - Personal: hanya owner.
// - Group non-shared: hanya owner yang masih anggota aktif.
// - Group shared: owner akun, group owner, atau group admin (member biasa ditolak).
func EvaluateAccountManage(scope string, ownerUserID uuid.UUID, groupID *uuid.UUID, isShared bool, requesterID uuid.UUID, activeRole string) bool {
	switch scope {
	case "personal":
		return ownerUserID == requesterID
	case "group":
		if groupID == nil || activeRole == "" {
			return false
		}
		if ownerUserID == requesterID {
			return true
		}
		return isShared && (activeRole == "owner" || activeRole == "admin")
	default:
		return false
	}
}

func CanReadAccount(db *gorm.DB, scope string, ownerUserID uuid.UUID, groupID *uuid.UUID, isShared bool, requesterID uuid.UUID) error {
	if scope == "personal" {
		if EvaluateAccountRead(scope, ownerUserID, nil, isShared, requesterID, "") {
			return nil
		}
		return ErrForbidden
	}
	if scope != "group" || groupID == nil {
		return ErrForbidden
	}
	role, err := GetGroupMemberRole(db, *groupID, requesterID)
	if err != nil {
		return err
	}
	if !EvaluateAccountRead(scope, ownerUserID, groupID, isShared, requesterID, role) {
		return ErrForbidden
	}
	return nil
}

func CanManageAccount(db *gorm.DB, scope string, ownerUserID uuid.UUID, groupID *uuid.UUID, isShared bool, requesterID uuid.UUID) error {
	if scope == "personal" {
		if EvaluateAccountManage(scope, ownerUserID, nil, isShared, requesterID, "") {
			return nil
		}
		return ErrForbidden
	}
	if scope != "group" || groupID == nil {
		return ErrForbidden
	}
	role, err := GetGroupMemberRole(db, *groupID, requesterID)
	if err != nil {
		return err
	}
	if !EvaluateAccountManage(scope, ownerUserID, groupID, isShared, requesterID, role) {
		return ErrForbidden
	}
	return nil
}
