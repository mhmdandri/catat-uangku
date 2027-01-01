package transactions

import (
	"catatan-keuangan/modules/accounts"
	"catatan-keuangan/modules/attachments"
	"catatan-keuangan/modules/categories"
	"catatan-keuangan/modules/common"
	"catatan-keuangan/modules/notifications"
	transactionlines "catatan-keuangan/modules/transaction_lines"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var ErrTransactionsNotFound = errors.New("transactions not found")

type TransferResult struct {
	ExpenseTransaction Transactions `json:"expense_transaction"`
	IncomeTransaction  Transactions `json:"income_transaction"`
}

type PaginatedGroupTransactionsResult struct {
	Transactions []Transactions        `json:"transactions"`
	Summary      TransactionSummary    `json:"summary"`
	Pagination   TransactionPagination `json:"pagination"`
}

type Service interface {
	Create(userID uuid.UUID, transactionReq TransactionRequest) (Transactions, error)
	CreateTransfer(userID uuid.UUID, req TransferRequest) (TransferResult, error)
	GetTransferByTransactionID(userID, ID uuid.UUID) (TransferResult, error)
	UpdateTransfer(userID, ID uuid.UUID, req TransferRequest) (TransferResult, error)
	FindByID(userID, ID uuid.UUID) (Transactions, error)
	FindAll(userID uuid.UUID, startDate, endDate time.Time) ([]Transactions, error)
	Delete(userID, ID uuid.UUID) error
	Update(userID, ID uuid.UUID, transactionReq TransactionRequest) (Transactions, error)
	GetTransactionByAccountID(userID, accountID uuid.UUID, startDate, endDate time.Time) ([]Transactions, error)
	GetTransactionByUserID(userID uuid.UUID, startDate, endDate time.Time) ([]Transactions, error)
	GetTransactionByUserIDPaginated(userID uuid.UUID, startDate, endDate time.Time, txType, scope, search string, page, limit int) (PaginatedGroupTransactionsResult, error)
	GetTransactionByGroupID(userID, groupID uuid.UUID, startDate, endDate time.Time) ([]Transactions, error)
	GetTransactionByGroupIDPaginated(userID, groupID uuid.UUID, startDate, endDate time.Time, txType, search string, page, limit int) (PaginatedGroupTransactionsResult, error)
	AuthorizeAttachmentRead(userID, transactionID uuid.UUID) error
	AuthorizeAttachmentWrite(userID, transactionID uuid.UUID) error
}
type Notifier interface {
	NotifyGroupTransactionCreated(groupID, txID, actorID uuid.UUID, title, txType string, amount float64, currency string)
	NotifyGroupTransferCreated(params notifications.GroupTransferNotifyParams)
	NotifyGroupTransactionUpdated(params notifications.GroupTransactionUpdatedParams)
	NotifyGroupTransactionDeleted(groupID, txID, actorID uuid.UUID, title, txType string, amount float64, currency string)
}

type service struct {
	repository        Repository
	db                *gorm.DB
	attachmentService attachments.Service
	categoryRepo      categories.Repository
	notifier          Notifier
}

func NewService(repository Repository, db *gorm.DB, attachmentSvc attachments.Service, categoryRepo categories.Repository) *service {
	return &service{
		repository:        repository,
		db:                db,
		attachmentService: attachmentSvc,
		categoryRepo:      categoryRepo,
	}
}

func (s *service) WithNotifier(n Notifier) *service {
	s.notifier = n
	return s
}

func extractTransactionCurrency(trx Transactions) string {
	for _, line := range trx.TransactionLines {
		if cur := strings.TrimSpace(line.Accounts.Currency); cur != "" {
			return cur
		}
	}
	return "IDR"
}

func (s *service) Create(userID uuid.UUID, transactionRequest TransactionRequest) (Transactions, error) {
	var newTransaction Transactions
	var timeNow = time.Now().In(common.JakartaLocation())
	err := s.db.Transaction(func(tx *gorm.DB) error {
		groupID, err := s.resolveGroupID(tx, transactionRequest.Scope, transactionRequest.GroupID)
		if err != nil {
			return err
		}
		if groupID != nil {
			if err := common.EnsureGroupMember(tx, *groupID, userID); err != nil {
				return err
			}
		}
		if err := s.ensureCategoryAccess(tx, transactionRequest.CategoryID, userID, groupID); err != nil {
			return err
		}
		account, err := s.getAccountForUser(tx, transactionRequest.AccountID, userID)
		if err != nil {
			return err
		}
		if err := s.ensureAccountScope(account, transactionRequest.Scope, groupID); err != nil {
			return err
		}
		if transactionRequest.TotalAmount <= 0 {
			return errors.New("total_amount harus lebih besar dari 0")
		}

		transaction := Transactions{
			GroupID:         groupID,
			CategoryID:      transactionRequest.CategoryID,
			CreatedByUserID: userID,
			Title:           transactionRequest.Title,
			Date:            timeNow,
			Type:            transactionRequest.Type,
			TotalAmount:     transactionRequest.TotalAmount,
			Scope:           transactionRequest.Scope,
			Description:     transactionRequest.Description,
		}
		txRepo := NewRepository(tx)
		createdTransaction, err := txRepo.Create(transaction)
		if err != nil {
			return err
		}
		SavedAtt, err := s.attachmentService.SaveFiles(tx, createdTransaction.ID, transactionRequest.Attachments)
		if err != nil {
			return err
		}
		createdTransaction.Attachments = SavedAtt
		var debit float64 = 0
		var credit float64 = 0
		switch transaction.Type {
		case "income":
			credit = transaction.TotalAmount
		case "expense":
			debit = transaction.TotalAmount
		}
		createTransactionLine := transactionlines.TransactionLine{
			TransactionID: createdTransaction.ID,
			AccountID:     transactionRequest.AccountID,
			Debit:         debit,
			Credit:        credit,
			Note:          transaction.Description,
		}
		if err := tx.Create(&createTransactionLine).Error; err != nil {
			return err
		}
		if err := tx.
			Preload("Category").
			Preload("TransactionLines").
			Preload("TransactionLines.Accounts").
			Preload("Attachments").
			First(&createdTransaction, "id = ?", createdTransaction.ID).Error; err != nil {
			return err
		}

		newTransaction = createdTransaction
		return nil
	})
	if err != nil {
		return newTransaction, err
	}
	if s.notifier != nil && newTransaction.Scope == "group" && newTransaction.GroupID != nil {
		s.notifier.NotifyGroupTransactionCreated(
			*newTransaction.GroupID,
			newTransaction.ID,
			userID,
			newTransaction.Title,
			newTransaction.Type,
			newTransaction.TotalAmount,
			extractTransactionCurrency(newTransaction),
		)
	}
	return newTransaction, nil
}

func (s *service) Delete(userID, ID uuid.UUID) error {
	transaction, err := s.repository.FindByID(ID)
	if err != nil {
		return err
	}
	if err := s.ensureTransactionWriteAccess(s.db, transaction, userID); err != nil {
		return err
	}
	if transaction.IsTransfer && s.db != nil {
		var deletedLegs []Transactions
		err := s.db.Transaction(func(tx *gorm.DB) error {
			txRepo := NewRepository(tx)
			existing, err := txRepo.FindByID(ID)
			if err != nil {
				return err
			}
			if err := s.ensureTransactionWriteAccess(tx, existing, userID); err != nil {
				return err
			}
			paired, err := s.findPairedTransferTransaction(tx, existing)
			if err != nil {
				return err
			}
			if paired != nil {
				if err := s.ensureTransactionWriteAccess(tx, *paired, userID); err != nil {
					return err
				}
				if err := txRepo.Delete(paired.ID); err != nil {
					return err
				}
			}
			if err := txRepo.Delete(existing.ID); err != nil {
				return err
			}
			deletedLegs = append(deletedLegs, existing)
			if paired != nil {
				deletedLegs = append(deletedLegs, *paired)
			}
			return nil
		})
		if err != nil {
			return err
		}
		if s.notifier != nil {
			notifiedGroups := make(map[uuid.UUID]struct{})
			for _, leg := range deletedLegs {
				if leg.Scope == "group" && leg.GroupID != nil {
					if _, exists := notifiedGroups[*leg.GroupID]; exists {
						continue
					}
					notifiedGroups[*leg.GroupID] = struct{}{}
					s.notifier.NotifyGroupTransactionDeleted(
						*leg.GroupID,
						leg.ID,
						userID,
						leg.Title,
						leg.Type,
						leg.TotalAmount,
						extractTransactionCurrency(leg),
					)
				}
			}
		}
		return nil
	}
	if err := s.repository.Delete(ID); err != nil {
		return err
	}
	if s.notifier != nil && transaction.Scope == "group" && transaction.GroupID != nil {
		s.notifier.NotifyGroupTransactionDeleted(
			*transaction.GroupID,
			transaction.ID,
			userID,
			transaction.Title,
			transaction.Type,
			transaction.TotalAmount,
			extractTransactionCurrency(transaction),
		)
	}
	return nil
}

func (s *service) Update(userID, ID uuid.UUID, transactionReq TransactionRequest) (Transactions, error) {
	var updated Transactions
	var notifyEvents []notifications.GroupTransactionUpdatedParams
	err := s.db.Transaction(func(tx *gorm.DB) error {
		txRepo := NewRepository(tx)
		existingTransaction, err := txRepo.FindByID(ID)
		if err != nil {
			return err
		}
		if err := s.ensureTransactionWriteAccess(tx, existingTransaction, userID); err != nil {
			return err
		}
		oldScope := existingTransaction.Scope
		oldTitle := existingTransaction.Title
		oldAmount := existingTransaction.TotalAmount
		var oldGroupID *uuid.UUID
		if existingTransaction.GroupID != nil {
			cp := *existingTransaction.GroupID
			oldGroupID = &cp
		}

		groupID, err := s.resolveGroupID(tx, transactionReq.Scope, transactionReq.GroupID)
		if err != nil {
			return err
		}
		if groupID != nil {
			if err := common.EnsureGroupMember(tx, *groupID, userID); err != nil {
				return err
			}
		}
		if transactionReq.TotalAmount <= 0 || math.IsNaN(transactionReq.TotalAmount) || math.IsInf(transactionReq.TotalAmount, 0) {
			return errors.New("total_amount harus lebih besar dari 0")
		}

		// Jika transaksi merupakan transfer, sinkronkan kedua sisi (Transfer Out & Transfer In) secara atomik.
		if existingTransaction.IsTransfer {
			if transactionReq.Type != existingTransaction.Type {
				return errors.New("jenis transaksi transfer tidak dapat diubah")
			}
			account, err := s.getAccountForUser(tx, transactionReq.AccountID, userID)
			if err != nil {
				return err
			}
			if err := s.ensureAccountScope(account, transactionReq.Scope, groupID); err != nil {
				return err
			}

			pairedTx, err := s.findPairedTransferTransaction(tx, existingTransaction)
			if err != nil {
				return err
			}
			if pairedTx != nil {
				if err := s.ensureTransactionWriteAccess(tx, *pairedTx, userID); err != nil {
					return err
				}
			}

			var pairedAccountID uuid.UUID
			var pairedAccountName string
			if pairedTx != nil && len(pairedTx.TransactionLines) > 0 {
				pairedAccountID = pairedTx.TransactionLines[0].AccountID
				pairedAccountName = strings.TrimSpace(pairedTx.TransactionLines[0].Accounts.Name)
				if pairedAccountName == "" && pairedAccountID != uuid.Nil {
					var pairedAcc accounts.Account
					if err := tx.First(&pairedAcc, "id = ?", pairedAccountID).Error; err == nil {
						pairedAccountName = pairedAcc.Name
					}
				}
			}
			if pairedAccountID != uuid.Nil && transactionReq.AccountID == pairedAccountID {
				return errors.New("akun asal dan tujuan tidak boleh sama")
			}

			allowedGroupIDs := make([]uuid.UUID, 0, 2)
			if groupID != nil {
				allowedGroupIDs = append(allowedGroupIDs, *groupID)
			}
			if pairedTx != nil && pairedTx.GroupID != nil {
				allowedGroupIDs = append(allowedGroupIDs, *pairedTx.GroupID)
			}

			categoryUnchanged := transactionReq.CategoryID == existingTransaction.CategoryID &&
				transactionReq.Scope == existingTransaction.Scope &&
				uuidPtrEqual(groupID, existingTransaction.GroupID)
			if categoryUnchanged {
				if err := s.ensureExists(tx, "categories", transactionReq.CategoryID); err != nil {
					return err
				}
			} else {
				if err := s.ensureCategoryAccessAnyGroup(tx, transactionReq.CategoryID, userID, allowedGroupIDs); err != nil {
					return err
				}
			}

			transferID := resolveTransferPairID(existingTransaction.TransferID, pairedTx)
			baseTitle := stripTransferTitleSuffix(transactionReq.Title)
			userDesc := extractTransferUserDescription(transactionReq.Description)

			editedTitle := formatTransferLegTitle(baseTitle, existingTransaction.Type)
			editedDesc := transactionReq.Description
			if pairedAccountName != "" {
				if existingTransaction.Type == "expense" {
					editedDesc = buildTransferDescription(userDesc, "Transfer ke "+pairedAccountName)
				} else {
					editedDesc = buildTransferDescription(userDesc, "Transfer dari "+pairedAccountName)
				}
			}

			if err := updateTransferLegRow(
				tx,
				existingTransaction.ID,
				groupID,
				transactionReq.CategoryID,
				editedTitle,
				existingTransaction.Date,
				existingTransaction.Type,
				transactionReq.TotalAmount,
				transactionReq.Scope,
				&transferID,
				editedDesc,
			); err != nil {
				return err
			}

			var editedDebit, editedCredit float64
			if existingTransaction.Type == "income" {
				editedCredit = transactionReq.TotalAmount
			} else {
				editedDebit = transactionReq.TotalAmount
			}
			if err := upsertSingleTransactionLine(tx, existingTransaction.ID, transactionReq.AccountID, editedDebit, editedCredit, editedDesc); err != nil {
				return err
			}

			var updatedPaired *Transactions
			if pairedTx != nil {
				pairedTitle := formatTransferLegTitle(baseTitle, pairedTx.Type)
				var pairedDesc *string
				if pairedTx.Type == "income" {
					pairedDesc = buildTransferDescription(userDesc, "Transfer dari "+account.Name)
				} else {
					pairedDesc = buildTransferDescription(userDesc, "Transfer ke "+account.Name)
				}

				if err := updateTransferLegRow(
					tx,
					pairedTx.ID,
					pairedTx.GroupID,
					transactionReq.CategoryID,
					pairedTitle,
					pairedTx.Date,
					pairedTx.Type,
					transactionReq.TotalAmount,
					pairedTx.Scope,
					&transferID,
					pairedDesc,
				); err != nil {
					return err
				}

				if pairedAccountID != uuid.Nil {
					var pairedDebit, pairedCredit float64
					if pairedTx.Type == "income" {
						pairedCredit = transactionReq.TotalAmount
					} else {
						pairedDebit = transactionReq.TotalAmount
					}
					if err := upsertSingleTransactionLine(tx, pairedTx.ID, pairedAccountID, pairedDebit, pairedCredit, pairedDesc); err != nil {
						return err
					}
				}
				reloadedPaired, err := txRepo.FindByID(pairedTx.ID)
				if err != nil {
					return err
				}
				updatedPaired = &reloadedPaired
			}

			if len(transactionReq.Attachments) > 0 {
				if _, err := s.attachmentService.SaveFiles(tx, ID, transactionReq.Attachments); err != nil {
					return err
				}
			}

			updated, err = txRepo.FindByID(ID)
			if err != nil {
				return err
			}

			notifyEvents = collectGroupUpdateEvents(
				userID,
				groupUpdateSnapshot{tx: updated, oldScope: oldScope, oldGroupID: oldGroupID, oldTitle: oldTitle, oldAmount: oldAmount},
				pairedTx,
				updatedPaired,
			)
			return nil
		}

		categoryUnchanged := transactionReq.CategoryID == existingTransaction.CategoryID &&
			transactionReq.Scope == existingTransaction.Scope &&
			uuidPtrEqual(groupID, existingTransaction.GroupID)
		if categoryUnchanged {
			if err := s.ensureExists(tx, "categories", transactionReq.CategoryID); err != nil {
				return err
			}
		} else {
			if err := s.ensureCategoryAccess(tx, transactionReq.CategoryID, userID, groupID); err != nil {
				return err
			}
		}
		account, err := s.getAccountForUser(tx, transactionReq.AccountID, userID)
		if err != nil {
			return err
		}
		if err := s.ensureAccountScope(account, transactionReq.Scope, groupID); err != nil {
			return err
		}

		updatedTransaction := Transactions{
			ID:          existingTransaction.ID,
			GroupID:     groupID,
			CategoryID:  transactionReq.CategoryID,
			Title:       transactionReq.Title,
			Type:        transactionReq.Type,
			TotalAmount: transactionReq.TotalAmount,
			Scope:       transactionReq.Scope,
			Description: transactionReq.Description,
		}
		if _, err := txRepo.Update(ID, updatedTransaction); err != nil {
			return err
		}

		var debit float64 = 0
		var credit float64 = 0
		switch transactionReq.Type {
		case "income":
			credit = transactionReq.TotalAmount
		case "expense":
			debit = transactionReq.TotalAmount
		}

		if err := upsertSingleTransactionLine(tx, ID, transactionReq.AccountID, debit, credit, transactionReq.Description); err != nil {
			return err
		}

		if len(transactionReq.Attachments) > 0 {
			if _, err := s.attachmentService.SaveFiles(tx, ID, transactionReq.Attachments); err != nil {
				return err
			}
		}

		updated, err = txRepo.FindByID(ID)
		if err != nil {
			return err
		}

		notifyEvents = collectGroupUpdateEvents(
			userID,
			groupUpdateSnapshot{tx: updated, oldScope: oldScope, oldGroupID: oldGroupID, oldTitle: oldTitle, oldAmount: oldAmount},
			nil,
			nil,
		)
		return nil
	})
	if err != nil {
		return Transactions{}, err
	}
	if s.notifier != nil {
		for _, ev := range notifyEvents {
			s.notifier.NotifyGroupTransactionUpdated(ev)
		}
	}
	return updated, nil
}

func (s *service) FindByID(userID, ID uuid.UUID) (Transactions, error) {
	transaction, err := s.repository.FindByID(ID)
	if err != nil {
		return Transactions{}, err
	}
	if err := s.ensureTransactionAccess(s.db, transaction, userID); err != nil {
		return Transactions{}, err
	}
	return transaction, err
}

func (s *service) AuthorizeAttachmentRead(userID, transactionID uuid.UUID) error {
	transaction, err := s.repository.FindByID(transactionID)
	if err != nil {
		return err
	}
	return s.ensureTransactionAccess(s.db, transaction, userID)
}

func (s *service) AuthorizeAttachmentWrite(userID, transactionID uuid.UUID) error {
	transaction, err := s.repository.FindByID(transactionID)
	if err != nil {
		return err
	}
	return s.ensureTransactionWriteAccess(s.db, transaction, userID)
}

func (s *service) FindAll(userID uuid.UUID, startDate, endDate time.Time) ([]Transactions, error) {
	transactions, err := s.repository.FindAllByUserID(userID, startDate, endDate)
	return transactions, err
}

func (s *service) GetTransactionByAccountID(userID, accountID uuid.UUID, startDate, endDate time.Time) ([]Transactions, error) {
	if _, err := s.getAccountForUser(s.db, accountID, userID); err != nil {
		return nil, err
	}
	transactions, err := s.repository.GetTransactionByAccountID(accountID, startDate, endDate)
	if err != nil {
		return nil, err
	}
	return transactions, nil
}

func (s *service) GetTransactionByGroupID(userID, groupID uuid.UUID, startDate, endDate time.Time) ([]Transactions, error) {
	if err := common.EnsureGroupMember(s.db, groupID, userID); err != nil {
		return nil, err
	}
	transactions, err := s.repository.GetTransactionByGroupID(groupID, userID, startDate, endDate)
	if err != nil {
		return nil, err
	}
	return transactions, nil
}

func normalizePagination(page, limit int) (int, int) {
	if page < 1 {
		page = 1
	}
	if limit <= 0 {
		limit = 5
	}
	if limit > 100 {
		limit = 100
	}
	return page, limit
}

func buildPaginatedResult(items []Transactions, summary TransactionSummary, totalItems int64, page, limit int) PaginatedGroupTransactionsResult {
	totalPages := 0
	if totalItems > 0 {
		totalPages = int((totalItems + int64(limit) - 1) / int64(limit))
	}
	return PaginatedGroupTransactionsResult{
		Transactions: items,
		Summary:      summary,
		Pagination: TransactionPagination{
			Page:       page,
			Limit:      limit,
			TotalItems: totalItems,
			TotalPages: totalPages,
		},
	}
}

func (s *service) GetTransactionByGroupIDPaginated(userID, groupID uuid.UUID, startDate, endDate time.Time, txType, search string, page, limit int) (PaginatedGroupTransactionsResult, error) {
	if err := common.EnsureGroupMember(s.db, groupID, userID); err != nil {
		return PaginatedGroupTransactionsResult{}, err
	}
	page, limit = normalizePagination(page, limit)

	items, summary, totalItems, err := s.repository.GetTransactionByGroupIDPaginated(groupID, userID, startDate, endDate, txType, search, page, limit)
	if err != nil {
		return PaginatedGroupTransactionsResult{}, err
	}
	return buildPaginatedResult(items, summary, totalItems, page, limit), nil
}

func (s *service) GetTransactionByUserID(userID uuid.UUID, startDate, endDate time.Time) ([]Transactions, error) {
	transactions, err := s.repository.GetTransactionByUserID(userID, startDate, endDate)
	if err != nil {
		return nil, err
	}
	return transactions, nil
}

func (s *service) GetTransactionByUserIDPaginated(userID uuid.UUID, startDate, endDate time.Time, txType, scope, search string, page, limit int) (PaginatedGroupTransactionsResult, error) {
	page, limit = normalizePagination(page, limit)
	items, summary, totalItems, err := s.repository.GetTransactionByUserIDPaginated(userID, startDate, endDate, txType, scope, search, page, limit)
	if err != nil {
		return PaginatedGroupTransactionsResult{}, err
	}
	return buildPaginatedResult(items, summary, totalItems, page, limit), nil
}

func (s *service) resolveGroupID(tx *gorm.DB, scope string, groupID *uuid.UUID) (*uuid.UUID, error) {
	switch scope {
	case "group":
		if groupID == nil {
			return nil, errors.New("group_id wajib diisi untuk scope group")
		}
		if err := s.ensureExists(tx, "groups", *groupID); err != nil {
			return nil, err
		}
		return groupID, nil
	case "personal":
		return nil, nil
	default:
		return nil, errors.New("scope tidak valid")
	}
}

func (s *service) ensureExists(tx *gorm.DB, table string, id uuid.UUID) error {
	var count int64
	if err := tx.Table(table).Where("id = ?", id).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func uuidPtrEqual(a, b *uuid.UUID) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func (s *service) ensureCategoryAccess(tx *gorm.DB, categoryID, userID uuid.UUID, groupID *uuid.UUID) error {
	var category categories.Category
	if err := tx.First(&category, "id = ?", categoryID).Error; err != nil {
		return err
	}
	if category.GroupID != nil {
		if groupID != nil {
			if *category.GroupID != *groupID {
				return common.ErrForbidden
			}
			return common.EnsureGroupMember(tx, *category.GroupID, userID)
		}
		if category.OwnerUserID == nil || *category.OwnerUserID != userID {
			return common.ErrForbidden
		}
		return common.EnsureGroupMember(tx, *category.GroupID, userID)
	}
	if category.OwnerUserID != nil {
		if groupID != nil {
			return common.ErrForbidden
		}
		if *category.OwnerUserID != userID {
			return common.ErrForbidden
		}
	}
	return nil
}

func (s *service) getAccountForUser(tx *gorm.DB, accountID, userID uuid.UUID) (accounts.Account, error) {
	var account accounts.Account
	if err := tx.First(&account, "id = ?", accountID).Error; err != nil {
		return account, err
	}
	if account.Scope == "group" {
		if account.GroupID == nil {
			return account, common.ErrForbidden
		}
		if err := common.EnsureGroupMember(tx, *account.GroupID, userID); err != nil {
			return account, err
		}
		if account.OwnerUserID != userID && !account.IsShared {
			return account, common.ErrForbidden
		}
		return account, nil
	}
	if account.OwnerUserID != userID {
		return account, common.ErrForbidden
	}
	return account, nil
}

func (s *service) ensureAccountScope(account accounts.Account, scope string, groupID *uuid.UUID) error {
	if scope == "personal" {
		if account.Scope != "personal" {
			return common.ErrForbidden
		}
		return nil
	}
	if scope == "group" {
		if account.Scope != "group" {
			return common.ErrForbidden
		}
		if account.GroupID == nil || groupID == nil || *account.GroupID != *groupID {
			return common.ErrForbidden
		}
		return nil
	}
	return common.ErrForbidden
}

func (s *service) ensureTransactionAccess(tx *gorm.DB, transaction Transactions, userID uuid.UUID) error {
	switch transaction.Scope {
	case "personal":
		if transaction.CreatedByUserID != userID {
			return common.ErrForbidden
		}
		return nil
	case "group":
		if transaction.GroupID == nil {
			return common.ErrForbidden
		}
		if err := common.EnsureGroupMember(tx, *transaction.GroupID, userID); err != nil {
			return err
		}
		// Privasi penuh M03 #3: jika transaksi terhubung ke akun grup non-shared milik orang lain, tolak akses.
		for _, line := range transaction.TransactionLines {
			if line.Accounts.ID != uuid.Nil &&
				line.Accounts.Scope == "group" &&
				!line.Accounts.IsShared &&
				line.Accounts.OwnerUserID != userID {
				return common.ErrForbidden
			}
		}
		return nil
	default:
		return common.ErrForbidden
	}
}

func (s *service) ensureTransactionWriteAccess(tx *gorm.DB, transaction Transactions, userID uuid.UUID) error {
	if err := s.ensureTransactionAccess(tx, transaction, userID); err != nil {
		return err
	}
	if transaction.Scope == "personal" {
		return nil
	}
	// M03 #4: hanya pembuat transaksi, group owner, atau group admin yang boleh mengubah/menghapus transaksi grup.
	if transaction.CreatedByUserID == userID {
		return nil
	}
	return common.EnsureGroupAdmin(tx, *transaction.GroupID, userID)
}

type transferLegParams struct {
	groupID     *uuid.UUID
	categoryID  uuid.UUID
	userID      uuid.UUID
	accountID   uuid.UUID
	transferID  *uuid.UUID
	title       string
	date        time.Time
	txType      string
	amount      float64
	scope       string
	description *string
}

func (s *service) CreateTransfer(userID uuid.UUID, req TransferRequest) (TransferResult, error) {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return TransferResult{}, errors.New("judul transfer wajib diisi")
	}
	if req.TotalAmount <= 0 || math.IsNaN(req.TotalAmount) || math.IsInf(req.TotalAmount, 0) {
		return TransferResult{}, errors.New("total_amount harus lebih besar dari 0")
	}
	if req.FromAccountID == req.ToAccountID {
		return TransferResult{}, errors.New("akun asal dan tujuan tidak boleh sama")
	}

	var result TransferResult
	var fromGroupID, toGroupID *uuid.UUID
	var fromAccName, toAccName, transferCurrency string
	err := s.db.Transaction(func(tx *gorm.DB) error {
		fromAcc, err := s.getAccountForUser(tx, req.FromAccountID, userID)
		if err != nil {
			return err
		}
		if !fromAcc.IsActive {
			return errors.New("akun asal tidak aktif")
		}

		toAcc, err := s.getAccountForUser(tx, req.ToAccountID, userID)
		if err != nil {
			return err
		}
		if !toAcc.IsActive {
			return errors.New("akun tujuan tidak aktif")
		}

		if fromAcc.ID == toAcc.ID {
			return errors.New("akun asal dan tujuan tidak boleh sama")
		}

		fromAccName = fromAcc.Name
		toAccName = toAcc.Name
		transferCurrency = fromAcc.Currency
		if strings.TrimSpace(transferCurrency) == "" {
			transferCurrency = toAcc.Currency
		}
		if fromAcc.GroupID != nil {
			cp := *fromAcc.GroupID
			fromGroupID = &cp
		}
		if toAcc.GroupID != nil {
			cp := *toAcc.GroupID
			toGroupID = &cp
		}

		allowedGroupIDs := make([]uuid.UUID, 0, 2)
		if fromAcc.GroupID != nil {
			if err := common.EnsureGroupMember(tx, *fromAcc.GroupID, userID); err != nil {
				return err
			}
			allowedGroupIDs = append(allowedGroupIDs, *fromAcc.GroupID)
		}
		if toAcc.GroupID != nil {
			if err := common.EnsureGroupMember(tx, *toAcc.GroupID, userID); err != nil {
				return err
			}
			allowedGroupIDs = append(allowedGroupIDs, *toAcc.GroupID)
		}

		var categoryID uuid.UUID
		if req.CategoryID != nil && *req.CategoryID != uuid.Nil {
			if err := s.ensureCategoryAccessAnyGroup(tx, *req.CategoryID, userID, allowedGroupIDs); err != nil {
				return err
			}
			categoryID = *req.CategoryID
		} else {
			categoryID, err = s.resolveDefaultTransferCategory(tx, userID, allowedGroupIDs)
			if err != nil {
				return err
			}
		}

		date := time.Now()
		if req.Date != nil {
			date = *req.Date
		}

		transferID := uuid.New()
		cleanUserDesc := extractTransferUserDescription(req.Description)

		expenseDesc := buildTransferDescription(cleanUserDesc, "Transfer ke "+toAcc.Name)
		expenseTx, err := createTransferLeg(tx, transferLegParams{
			groupID:     fromAcc.GroupID,
			categoryID:  categoryID,
			userID:      userID,
			accountID:   req.FromAccountID,
			transferID:  &transferID,
			title:       formatTransferLegTitle(title, "expense"),
			date:        date,
			txType:      "expense",
			amount:      req.TotalAmount,
			scope:       fromAcc.Scope,
			description: expenseDesc,
		})
		if err != nil {
			return err
		}

		incomeDesc := buildTransferDescription(cleanUserDesc, "Transfer dari "+fromAcc.Name)
		incomeTx, err := createTransferLeg(tx, transferLegParams{
			groupID:     toAcc.GroupID,
			categoryID:  categoryID,
			userID:      userID,
			accountID:   req.ToAccountID,
			transferID:  &transferID,
			title:       formatTransferLegTitle(title, "income"),
			date:        date,
			txType:      "income",
			amount:      req.TotalAmount,
			scope:       toAcc.Scope,
			description: incomeDesc,
		})
		if err != nil {
			return err
		}

		result = TransferResult{
			ExpenseTransaction: expenseTx,
			IncomeTransaction:  incomeTx,
		}
		return nil
	})
	if err != nil {
		return result, err
	}
	if s.notifier != nil && (fromGroupID != nil || toGroupID != nil) {
		s.notifier.NotifyGroupTransferCreated(notifications.GroupTransferNotifyParams{
			ActorUserID:     userID,
			Title:           title,
			Amount:          req.TotalAmount,
			Currency:        transferCurrency,
			FromGroupID:     fromGroupID,
			FromAccountName: fromAccName,
			ToGroupID:       toGroupID,
			ToAccountName:   toAccName,
			ExpenseTxID:     result.ExpenseTransaction.ID,
			IncomeTxID:      result.IncomeTransaction.ID,
		})
	}
	return result, nil
}

func createTransferLeg(tx *gorm.DB, p transferLegParams) (Transactions, error) {
	trx := Transactions{
		GroupID:         p.groupID,
		CategoryID:      p.categoryID,
		CreatedByUserID: p.userID,
		Title:           p.title,
		Date:            p.date,
		Type:            p.txType,
		TotalAmount:     p.amount,
		Scope:           p.scope,
		IsTransfer:      true,
		TransferID:      p.transferID,
		Description:     p.description,
	}
	created, err := NewRepository(tx).Create(trx)
	if err != nil {
		return Transactions{}, err
	}

	var debit, credit float64
	if p.txType == "expense" {
		debit = p.amount
	} else {
		credit = p.amount
	}

	line := transactionlines.TransactionLine{
		TransactionID: created.ID,
		AccountID:     p.accountID,
		Debit:         debit,
		Credit:        credit,
		Note:          p.description,
	}
	if err := tx.Create(&line).Error; err != nil {
		return Transactions{}, err
	}

	if err := tx.
		Preload("Category").
		Preload("TransactionLines").
		Preload("TransactionLines.Accounts").
		Preload("Attachments").
		First(&created, "id = ?", created.ID).Error; err != nil {
		return Transactions{}, err
	}
	return created, nil
}

func findTransferCategory(tx *gorm.DB, where string, args ...any) (uuid.UUID, bool, error) {
	var cat categories.Category
	err := tx.Where(where, args...).Order("created_at ASC").First(&cat).Error
	if err == nil {
		return cat.ID, true, nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return uuid.Nil, false, nil
	}
	return uuid.Nil, false, err
}

func (s *service) resolveDefaultTransferCategory(tx *gorm.DB, userID uuid.UUID, allowedGroupIDs []uuid.UUID) (uuid.UUID, error) {
	// 1. Prefer user's own "Transfer" category in DB
	if id, found, err := findTransferCategory(tx, "owner_user_id = ? AND group_id IS NULL AND LOWER(name) = ?", userID, "transfer"); err != nil || found {
		return id, err
	}

	// 2. Next check group "Transfer" category if transfer involves group account(s)
	if len(allowedGroupIDs) > 0 {
		if id, found, err := findTransferCategory(tx, "group_id IN ? AND LOWER(name) = ?", allowedGroupIDs, "transfer"); err != nil || found {
			return id, err
		}
	}

	// 3. Fall back to global seeded "Transfer" category
	if id, found, err := findTransferCategory(tx, "owner_user_id IS NULL AND group_id IS NULL AND LOWER(name) = ?", "transfer"); err != nil || found {
		return id, err
	}

	// 4. Create user-owned "Transfer" category dynamically in DB if missing
	defaultColor := "#10B981"
	newCat := categories.Category{
		OwnerUserID: &userID,
		Name:        "Transfer",
		Type:        "expense",
		Color:       &defaultColor,
		Icon:        "ArrowRightLeft",
	}
	if err := tx.Create(&newCat).Error; err != nil {
		return uuid.Nil, err
	}
	return newCat.ID, nil
}

func (s *service) ensureCategoryAccessAnyGroup(tx *gorm.DB, categoryID, userID uuid.UUID, groupIDs []uuid.UUID) error {
	var cat categories.Category
	var err error
	if s.categoryRepo != nil {
		cat, err = s.categoryRepo.FindByID(tx, categoryID)
	} else {
		err = tx.First(&cat, "id = ?", categoryID).Error
	}
	if err != nil {
		return err
	}

	if cat.GroupID == nil && cat.OwnerUserID == nil {
		return nil
	}
	if cat.GroupID == nil && cat.OwnerUserID != nil && *cat.OwnerUserID == userID {
		return nil
	}
	if cat.GroupID != nil {
		for _, gid := range groupIDs {
			if *cat.GroupID == gid {
				return common.EnsureGroupMember(tx, *cat.GroupID, userID)
			}
		}
	}
	return errors.New("kategori tidak dapat diakses untuk transfer ini")
}

func buildTransferDescription(userDesc *string, reference string) *string {
	if userDesc != nil {
		trimmed := strings.TrimSpace(*userDesc)
		if trimmed != "" {
			combined := fmt.Sprintf("%s (%s)", trimmed, reference)
			return &combined
		}
	}
	ref := reference
	return &ref
}

const (
	transferOutSuffix = " (Transfer Out)"
	transferInSuffix  = " (Transfer In)"
)

func stripTransferTitleSuffix(title string) string {
	trimmed := strings.TrimSpace(title)
	for _, suffix := range []string{transferOutSuffix, transferInSuffix} {
		if len(trimmed) >= len(suffix) && strings.EqualFold(trimmed[len(trimmed)-len(suffix):], suffix) {
			trimmed = strings.TrimSpace(trimmed[:len(trimmed)-len(suffix)])
		}
	}
	return trimmed
}

func formatTransferLegTitle(baseTitle, txType string) string {
	base := stripTransferTitleSuffix(baseTitle)
	if base == "" {
		base = "Transfer"
	}
	if txType == "income" {
		return base + transferInSuffix
	}
	return base + transferOutSuffix
}

func extractTransferUserDescription(desc *string) *string {
	if desc == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*desc)
	if trimmed == "" {
		return nil
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "transfer ke ") || strings.HasPrefix(lower, "transfer dari ") {
		return nil
	}
	for _, marker := range []string{" (transfer ke ", " (transfer dari "} {
		if idx := strings.LastIndex(lower, marker); idx != -1 && strings.HasSuffix(trimmed, ")") {
			cleaned := strings.TrimSpace(trimmed[:idx])
			if cleaned == "" {
				return nil
			}
			return &cleaned
		}
	}
	return &trimmed
}

func resolveTransferPairID(primary *uuid.UUID, paired *Transactions) uuid.UUID {
	if primary != nil && *primary != uuid.Nil {
		return *primary
	}
	if paired != nil && paired.TransferID != nil && *paired.TransferID != uuid.Nil {
		return *paired.TransferID
	}
	return uuid.New()
}

func upsertSingleTransactionLine(tx *gorm.DB, txID, accountID uuid.UUID, debit, credit float64, note *string) error {
	var lines []transactionlines.TransactionLine
	if err := tx.Where("transaction_id = ?", txID).Find(&lines).Error; err != nil {
		return err
	}
	switch len(lines) {
	case 0:
		line := transactionlines.TransactionLine{
			TransactionID: txID,
			AccountID:     accountID,
			Debit:         debit,
			Credit:        credit,
			Note:          note,
		}
		return tx.Create(&line).Error
	case 1:
		updates := map[string]interface{}{
			"account_id": accountID,
			"debit":      debit,
			"credit":     credit,
			"note":       note,
		}
		return tx.Model(&transactionlines.TransactionLine{}).
			Where("id = ?", lines[0].ID).
			Updates(updates).Error
	default:
		return errors.New("transaksi memiliki lebih dari satu line, update tidak didukung")
	}
}

func updateTransferLegRow(
	tx *gorm.DB,
	id uuid.UUID,
	groupID *uuid.UUID,
	categoryID uuid.UUID,
	title string,
	date time.Time,
	txType string,
	amount float64,
	scope string,
	transferID *uuid.UUID,
	description *string,
) error {
	updates := map[string]interface{}{
		"group_id":     groupID,
		"category_id":  categoryID,
		"title":        title,
		"date":         date,
		"type":         txType,
		"total_amount": amount,
		"scope":        scope,
		"transfer_id":  transferID,
		"description":  description,
	}
	return tx.Model(&Transactions{}).Where("id = ?", id).Updates(updates).Error
}

type groupUpdateSnapshot struct {
	tx         Transactions
	oldScope   string
	oldGroupID *uuid.UUID
	oldTitle   string
	oldAmount  float64
}

func collectGroupUpdateEvents(
	actorUserID uuid.UUID,
	primary groupUpdateSnapshot,
	oldPaired *Transactions,
	updatedPaired *Transactions,
) []notifications.GroupTransactionUpdatedParams {
	snapshots := []groupUpdateSnapshot{primary}
	if oldPaired != nil && updatedPaired != nil {
		var oldPairedGroupID *uuid.UUID
		if oldPaired.GroupID != nil {
			cp := *oldPaired.GroupID
			oldPairedGroupID = &cp
		}
		snapshots = append(snapshots, groupUpdateSnapshot{
			tx:         *updatedPaired,
			oldScope:   oldPaired.Scope,
			oldGroupID: oldPairedGroupID,
			oldTitle:   oldPaired.Title,
			oldAmount:  oldPaired.TotalAmount,
		})
	}

	events := make([]notifications.GroupTransactionUpdatedParams, 0, len(snapshots))
	seenGroups := make(map[uuid.UUID]struct{})
	for _, snap := range snapshots {
		var currentGroupID uuid.UUID
		if snap.tx.Scope == "group" && snap.tx.GroupID != nil {
			currentGroupID = *snap.tx.GroupID
		}
		var prevGroupID *uuid.UUID
		if snap.oldScope == "group" && snap.oldGroupID != nil {
			prevGroupID = snap.oldGroupID
		}
		if currentGroupID != uuid.Nil {
			if _, dup := seenGroups[currentGroupID]; dup {
				currentGroupID = uuid.Nil
			} else {
				seenGroups[currentGroupID] = struct{}{}
			}
		}
		if prevGroupID != nil {
			if _, dup := seenGroups[*prevGroupID]; dup && *prevGroupID != currentGroupID {
				prevGroupID = nil
			} else if *prevGroupID != currentGroupID {
				seenGroups[*prevGroupID] = struct{}{}
			}
		}
		if currentGroupID != uuid.Nil || prevGroupID != nil {
			events = append(events, notifications.GroupTransactionUpdatedParams{
				ActorUserID:   actorUserID,
				TransactionID: snap.tx.ID,
				GroupID:       currentGroupID,
				OldGroupID:    prevGroupID,
				Title:         snap.tx.Title,
				OldTitle:      snap.oldTitle,
				TxType:        snap.tx.Type,
				Amount:        snap.tx.TotalAmount,
				OldAmount:     snap.oldAmount,
				Currency:      extractTransactionCurrency(snap.tx),
			})
		}
	}
	return events
}

func (s *service) findPairedTransferTransaction(tx *gorm.DB, trx Transactions) (*Transactions, error) {
	if !trx.IsTransfer || tx == nil {
		return nil, nil
	}
	var oppositeType string
	switch trx.Type {
	case "expense":
		oppositeType = "income"
	case "income":
		oppositeType = "expense"
	default:
		return nil, nil
	}

	if trx.TransferID != nil && *trx.TransferID != uuid.Nil {
		var paired Transactions
		err := tx.
			Preload("Category").
			Preload("TransactionLines").
			Preload("TransactionLines.Accounts").
			Preload("Attachments").
			Where("transfer_id = ? AND id <> ? AND is_transfer = ? AND type = ?", *trx.TransferID, trx.ID, true, oppositeType).
			First(&paired).Error
		if err == nil {
			return &paired, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
	}

	// Fallback untuk data transfer lama sebelum kolom transfer_id ditambahkan.
	var candidates []Transactions
	dateMin := trx.Date.Add(-2 * time.Second)
	dateMax := trx.Date.Add(2 * time.Second)
	createdMin := trx.CreatedAt.Add(-10 * time.Second)
	createdMax := trx.CreatedAt.Add(10 * time.Second)
	if err := tx.
		Preload("Category").
		Preload("TransactionLines").
		Preload("TransactionLines.Accounts").
		Preload("Attachments").
		Where(
			"is_transfer = ? AND transfer_id IS NULL AND id <> ? AND type = ? AND created_by_user_id = ? AND date >= ? AND date <= ? AND created_at >= ? AND created_at <= ?",
			true, trx.ID, oppositeType, trx.CreatedByUserID, dateMin, dateMax, createdMin, createdMax,
		).
		Find(&candidates).Error; err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return nil, nil
	}

	baseTitle := strings.ToLower(stripTransferTitleSuffix(trx.Title))
	var bestExact *Transactions
	var bestExactDiff time.Duration
	tightMatches := make([]Transactions, 0, len(candidates))

	for i := range candidates {
		cand := candidates[i]
		diff := cand.CreatedAt.Sub(trx.CreatedAt)
		if diff < 0 {
			diff = -diff
		}
		if cand.TotalAmount == trx.TotalAmount && strings.ToLower(stripTransferTitleSuffix(cand.Title)) == baseTitle {
			if bestExact == nil || diff < bestExactDiff {
				cp := cand
				bestExact = &cp
				bestExactDiff = diff
			}
		}
		if diff <= 2*time.Second {
			tightMatches = append(tightMatches, cand)
		}
	}
	if bestExact != nil {
		return bestExact, nil
	}
	// Jika transfer lama sempat teredit sebagian (hanya satu sisi yang berubah nominal/judulnya),
	// gunakan kecocokan unik berdasarkan pembuat + waktu pembuatan (+/- 2 detik).
	if len(tightMatches) == 1 {
		cp := tightMatches[0]
		return &cp, nil
	}
	return nil, nil
}

func (s *service) GetTransferByTransactionID(userID, ID uuid.UUID) (TransferResult, error) {
	existing, err := s.repository.FindByID(ID)
	if err != nil {
		return TransferResult{}, err
	}
	if err := s.ensureTransactionAccess(s.db, existing, userID); err != nil {
		return TransferResult{}, err
	}
	if !existing.IsTransfer {
		return TransferResult{}, errors.New("transaksi bukan merupakan transfer")
	}
	paired, err := s.findPairedTransferTransaction(s.db, existing)
	if err != nil {
		return TransferResult{}, err
	}
	if paired == nil {
		return TransferResult{}, gorm.ErrRecordNotFound
	}
	if err := s.ensureTransactionAccess(s.db, *paired, userID); err != nil {
		return TransferResult{}, err
	}
	if existing.Type == "expense" {
		return TransferResult{
			ExpenseTransaction: existing,
			IncomeTransaction:  *paired,
		}, nil
	}
	return TransferResult{
		ExpenseTransaction: *paired,
		IncomeTransaction:  existing,
	}, nil
}

func (s *service) UpdateTransfer(userID, ID uuid.UUID, req TransferRequest) (TransferResult, error) {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return TransferResult{}, errors.New("judul transfer wajib diisi")
	}
	if req.TotalAmount <= 0 || math.IsNaN(req.TotalAmount) || math.IsInf(req.TotalAmount, 0) {
		return TransferResult{}, errors.New("total_amount harus lebih besar dari 0")
	}
	if req.FromAccountID == req.ToAccountID {
		return TransferResult{}, errors.New("akun asal dan tujuan tidak boleh sama")
	}

	var result TransferResult
	var notifyEvents []notifications.GroupTransactionUpdatedParams
	err := s.db.Transaction(func(tx *gorm.DB) error {
		txRepo := NewRepository(tx)
		existing, err := txRepo.FindByID(ID)
		if err != nil {
			return err
		}
		if !existing.IsTransfer {
			return errors.New("transaksi bukan merupakan transfer")
		}
		paired, err := s.findPairedTransferTransaction(tx, existing)
		if err != nil {
			return err
		}
		if paired == nil {
			return gorm.ErrRecordNotFound
		}

		var expenseTx, incomeTx Transactions
		if existing.Type == "expense" {
			expenseTx = existing
			incomeTx = *paired
		} else {
			expenseTx = *paired
			incomeTx = existing
		}

		if err := s.ensureTransactionWriteAccess(tx, expenseTx, userID); err != nil {
			return err
		}
		if err := s.ensureTransactionWriteAccess(tx, incomeTx, userID); err != nil {
			return err
		}

		var oldFromAccountID, oldToAccountID uuid.UUID
		if len(expenseTx.TransactionLines) > 0 {
			oldFromAccountID = expenseTx.TransactionLines[0].AccountID
		}
		if len(incomeTx.TransactionLines) > 0 {
			oldToAccountID = incomeTx.TransactionLines[0].AccountID
		}

		fromAcc, err := s.getAccountForUser(tx, req.FromAccountID, userID)
		if err != nil {
			return err
		}
		if !fromAcc.IsActive && fromAcc.ID != oldFromAccountID {
			return errors.New("akun asal tidak aktif")
		}

		toAcc, err := s.getAccountForUser(tx, req.ToAccountID, userID)
		if err != nil {
			return err
		}
		if !toAcc.IsActive && toAcc.ID != oldToAccountID {
			return errors.New("akun tujuan tidak aktif")
		}

		if fromAcc.ID == toAcc.ID {
			return errors.New("akun asal dan tujuan tidak boleh sama")
		}

		allowedGroupIDs := make([]uuid.UUID, 0, 2)
		if fromAcc.GroupID != nil {
			if err := common.EnsureGroupMember(tx, *fromAcc.GroupID, userID); err != nil {
				return err
			}
			allowedGroupIDs = append(allowedGroupIDs, *fromAcc.GroupID)
		}
		if toAcc.GroupID != nil {
			if err := common.EnsureGroupMember(tx, *toAcc.GroupID, userID); err != nil {
				return err
			}
			allowedGroupIDs = append(allowedGroupIDs, *toAcc.GroupID)
		}

		var categoryID uuid.UUID
		if req.CategoryID != nil && *req.CategoryID != uuid.Nil {
			if *req.CategoryID == expenseTx.CategoryID {
				if err := s.ensureExists(tx, "categories", *req.CategoryID); err != nil {
					return err
				}
			} else {
				if err := s.ensureCategoryAccessAnyGroup(tx, *req.CategoryID, userID, allowedGroupIDs); err != nil {
					return err
				}
			}
			categoryID = *req.CategoryID
		} else if expenseTx.CategoryID != uuid.Nil {
			categoryID = expenseTx.CategoryID
		} else {
			categoryID, err = s.resolveDefaultTransferCategory(tx, userID, allowedGroupIDs)
			if err != nil {
				return err
			}
		}

		date := expenseTx.Date
		if req.Date != nil {
			date = *req.Date
		}

		transferID := resolveTransferPairID(expenseTx.TransferID, &incomeTx)
		cleanUserDesc := extractTransferUserDescription(req.Description)
		expenseDesc := buildTransferDescription(cleanUserDesc, "Transfer ke "+toAcc.Name)
		incomeDesc := buildTransferDescription(cleanUserDesc, "Transfer dari "+fromAcc.Name)
		expenseTitle := formatTransferLegTitle(title, "expense")
		incomeTitle := formatTransferLegTitle(title, "income")

		if err := updateTransferLegRow(
			tx,
			expenseTx.ID,
			fromAcc.GroupID,
			categoryID,
			expenseTitle,
			date,
			"expense",
			req.TotalAmount,
			fromAcc.Scope,
			&transferID,
			expenseDesc,
		); err != nil {
			return err
		}
		if err := upsertSingleTransactionLine(tx, expenseTx.ID, req.FromAccountID, req.TotalAmount, 0, expenseDesc); err != nil {
			return err
		}

		if err := updateTransferLegRow(
			tx,
			incomeTx.ID,
			toAcc.GroupID,
			categoryID,
			incomeTitle,
			date,
			"income",
			req.TotalAmount,
			toAcc.Scope,
			&transferID,
			incomeDesc,
		); err != nil {
			return err
		}
		if err := upsertSingleTransactionLine(tx, incomeTx.ID, req.ToAccountID, 0, req.TotalAmount, incomeDesc); err != nil {
			return err
		}

		updatedExpense, err := txRepo.FindByID(expenseTx.ID)
		if err != nil {
			return err
		}
		updatedIncome, err := txRepo.FindByID(incomeTx.ID)
		if err != nil {
			return err
		}

		result = TransferResult{
			ExpenseTransaction: updatedExpense,
			IncomeTransaction:  updatedIncome,
		}

		var oldExpenseGroupID *uuid.UUID
		if expenseTx.GroupID != nil {
			cp := *expenseTx.GroupID
			oldExpenseGroupID = &cp
		}
		notifyEvents = collectGroupUpdateEvents(
			userID,
			groupUpdateSnapshot{
				tx:         updatedExpense,
				oldScope:   expenseTx.Scope,
				oldGroupID: oldExpenseGroupID,
				oldTitle:   expenseTx.Title,
				oldAmount:  expenseTx.TotalAmount,
			},
			&incomeTx,
			&updatedIncome,
		)
		return nil
	})
	if err != nil {
		return TransferResult{}, err
	}
	if s.notifier != nil {
		for _, ev := range notifyEvents {
			s.notifier.NotifyGroupTransactionUpdated(ev)
		}
	}
	return result, nil
}
