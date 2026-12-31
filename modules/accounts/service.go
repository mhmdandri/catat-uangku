package accounts

import (
	"errors"
	"strings"
	"unicode/utf8"

	"catatan-keuangan/modules/common"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Service interface {
	Create(userID uuid.UUID, accountRequest AccountRequest) (Account, error)
	FindByID(userID, ID uuid.UUID) (Account, error)
	Update(userID, ID uuid.UUID, accountRequest AccountUpdateRequest) (Account, error)
	Delete(userID, ID uuid.UUID) (Account, error)
	FindByUserID(userID uuid.UUID) ([]Account, error)
}

type service struct {
	repository Repository
	db         *gorm.DB
}

func NewService(repository Repository, db *gorm.DB) *service {
	return &service{repository: repository, db: db}
}

var (
	ErrTransactionExists      = errors.New("akun sudah ada transaksi tidak bisa di hapus")
	ErrInvalidScope           = errors.New("scope tidak valid")
	ErrGroupIDRequired        = errors.New("group_id wajib diisi untuk scope group")
	ErrInvalidAccountName     = errors.New("nama rekening wajib diisi")
	ErrInvalidAccountType     = errors.New("tipe rekening tidak valid")
	ErrInvalidAccountNumber   = errors.New("nomor rekening maksimal 50 karakter")
	ErrDuplicateAccountNumber = errors.New("nomor rekening sudah terdaftar")
)

const maxAccountNumberLength = 50

func normalizeAccountType(raw string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	switch normalized {
	case "bank", "e-wallet", "cash":
		return normalized, nil
	default:
		return "", ErrInvalidAccountType
	}
}

func normalizeAccountNumber(accountType string, raw *string) (*string, error) {
	if accountType == "cash" || raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(trimmed) > maxAccountNumberLength {
		return nil, ErrInvalidAccountNumber
	}
	return &trimmed, nil
}

func isDuplicateKeyError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	var pgErr interface{ SQLState() string }
	if errors.As(err, &pgErr) && pgErr.SQLState() == "23505" {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "23505") ||
		strings.Contains(msg, "duplicate key") ||
		strings.Contains(msg, "unique constraint")
}

func (s *service) Create(userID uuid.UUID, accountRequest AccountRequest) (Account, error) {
	accountRequest.OwnerUserID = userID
	switch accountRequest.Scope {
	case "personal":
		accountRequest.GroupID = nil
	case "group":
		if accountRequest.GroupID == nil {
			return Account{}, ErrGroupIDRequired
		}
		if err := common.EnsureGroupMember(s.db, *accountRequest.GroupID, userID); err != nil {
			return Account{}, err
		}
	default:
		return Account{}, ErrInvalidScope
	}

	name := strings.TrimSpace(accountRequest.Name)
	if name == "" {
		return Account{}, ErrInvalidAccountName
	}

	accountType, err := normalizeAccountType(accountRequest.Type)
	if err != nil {
		return Account{}, err
	}

	number, err := normalizeAccountNumber(accountType, accountRequest.Number)
	if err != nil {
		return Account{}, err
	}

	firstBalance := 0.0
	if accountRequest.FirstBalance != nil {
		firstBalance = *accountRequest.FirstBalance
	}

	account := Account{
		OwnerUserID:  accountRequest.OwnerUserID,
		GroupID:      accountRequest.GroupID,
		Name:         name,
		Type:         accountType,
		Number:       number,
		FirstBalance: firstBalance,
		Currency:     strings.TrimSpace(accountRequest.Currency),
		Scope:        accountRequest.Scope,
		IsShared:     accountRequest.IsShared,
		IsActive:     accountRequest.IsActive,
	}
	newAccount, err := s.repository.Create(account)
	if err != nil {
		if isDuplicateKeyError(err) {
			return Account{}, ErrDuplicateAccountNumber
		}
		return Account{}, err
	}
	return newAccount, nil
}

func (s *service) FindByID(userID, ID uuid.UUID) (Account, error) {
	acc, err := s.repository.FindByID(ID)
	if err != nil {
		return Account{}, err
	}
	if err := s.ensureAccountAccess(acc, userID); err != nil {
		return Account{}, err
	}
	return acc, err
}

func (s *service) Update(userID, ID uuid.UUID, accountRequest AccountUpdateRequest) (Account, error) {
	account, err := s.repository.FindByID(ID)
	if err != nil {
		return Account{}, err
	}
	if err := s.ensureAccountManageAccess(account, userID); err != nil {
		return Account{}, err
	}

	name := strings.TrimSpace(accountRequest.Name)
	if name == "" {
		return Account{}, ErrInvalidAccountName
	}

	accountType, err := normalizeAccountType(accountRequest.Type)
	if err != nil {
		return Account{}, err
	}

	number, err := normalizeAccountNumber(accountType, accountRequest.Number)
	if err != nil {
		return Account{}, err
	}

	account.Name = name
	account.Type = accountType
	account.Number = number
	account.Currency = strings.TrimSpace(accountRequest.Currency)
	account.IsShared = accountRequest.IsShared
	account.IsActive = accountRequest.IsActive

	updated, err := s.repository.Update(account)
	if err != nil {
		if isDuplicateKeyError(err) {
			return Account{}, ErrDuplicateAccountNumber
		}
		return Account{}, err
	}
	return updated, nil
}

func (s *service) Delete(userID, ID uuid.UUID) (Account, error) {
	account, err := s.repository.FindByID(ID)
	if err != nil {
		return Account{}, err
	}
	if err := s.ensureAccountManageAccess(account, userID); err != nil {
		return Account{}, err
	}
	if err := s.ensureNoTransactions(ID); err != nil {
		return Account{}, err
	}
	return s.repository.Delete(account)
}

func (s *service) FindByUserID(userID uuid.UUID) ([]Account, error) {
	userAccount, err := s.repository.FindByUserID(userID)
	if err != nil {
		return nil, err
	}
	return userAccount, err
}

func (s *service) ensureAccountAccess(account Account, userID uuid.UUID) error {
	return common.CanReadAccount(s.db, account.Scope, account.OwnerUserID, account.GroupID, account.IsShared, userID)
}

func (s *service) ensureAccountManageAccess(account Account, userID uuid.UUID) error {
	return common.CanManageAccount(s.db, account.Scope, account.OwnerUserID, account.GroupID, account.IsShared, userID)
}

func (s *service) ensureNoTransactions(accountID uuid.UUID) error {
	var count int64
	if err := s.db.Table("transaction_lines").
		Where("account_id = ?", accountID).
		Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return ErrTransactionExists
	}
	return nil
}
