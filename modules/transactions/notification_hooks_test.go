package transactions

import (
	"catatan-keuangan/modules/accounts"
	"catatan-keuangan/modules/notifications"
	transactionlines "catatan-keuangan/modules/transaction_lines"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type spyTxNotifier struct {
	createdCalls int
	transferCalls int
	updatedCalls int
	deletedCalls int
	lastTitle    string
	lastCurrency string
	lastAmount   float64
}

func (s *spyTxNotifier) NotifyGroupTransactionCreated(_, _, _ uuid.UUID, title, _ string, amount float64, currency string) {
	s.createdCalls++
	s.lastTitle = title
	s.lastAmount = amount
	s.lastCurrency = currency
}
func (s *spyTxNotifier) NotifyGroupTransferCreated(notifications.GroupTransferNotifyParams) {
	s.transferCalls++
}
func (s *spyTxNotifier) NotifyGroupTransactionUpdated(notifications.GroupTransactionUpdatedParams) {
	s.updatedCalls++
}
func (s *spyTxNotifier) NotifyGroupTransactionDeleted(_, _, _ uuid.UUID, title, _ string, amount float64, currency string) {
	s.deletedCalls++
	s.lastTitle = title
	s.lastAmount = amount
	s.lastCurrency = currency
}

type stubTxDeleteRepo struct {
	txByID  map[uuid.UUID]Transactions
	deleted map[uuid.UUID]bool
}

func (r *stubTxDeleteRepo) Create(t Transactions) (Transactions, error) { return t, nil }
func (r *stubTxDeleteRepo) FindByID(id uuid.UUID) (Transactions, error) {
	if tx, ok := r.txByID[id]; ok {
		return tx, nil
	}
	return Transactions{}, gorm.ErrRecordNotFound
}
func (r *stubTxDeleteRepo) FindAllByUserID(uuid.UUID, time.Time, time.Time) ([]Transactions, error) {
	return nil, nil
}
func (r *stubTxDeleteRepo) Delete(id uuid.UUID) error { r.deleted[id] = true; return nil }
func (r *stubTxDeleteRepo) Update(_ uuid.UUID, t Transactions) (Transactions, error) {
	return t, nil
}
func (r *stubTxDeleteRepo) GetTransactionByAccountID(uuid.UUID, time.Time, time.Time) ([]Transactions, error) {
	return nil, nil
}
func (r *stubTxDeleteRepo) GetTransactionByUserID(uuid.UUID, time.Time, time.Time) ([]Transactions, error) {
	return nil, nil
}
func (r *stubTxDeleteRepo) GetTransactionByUserIDPaginated(uuid.UUID, time.Time, time.Time, string, string, string, int, int) ([]Transactions, TransactionSummary, int64, error) {
	return nil, TransactionSummary{}, 0, nil
}
func (r *stubTxDeleteRepo) GetTransactionByGroupID(uuid.UUID, uuid.UUID, time.Time, time.Time) ([]Transactions, error) {
	return nil, nil
}
func (r *stubTxDeleteRepo) GetTransactionByGroupIDPaginated(uuid.UUID, uuid.UUID, time.Time, time.Time, string, string, int, int) ([]Transactions, TransactionSummary, int64, error) {
	return nil, TransactionSummary{}, 0, nil
}

func TestDeletePersonalTransactionDoesNotEmitGroupNotification(t *testing.T) {
	userID := uuid.New()
	txID := uuid.New()
	repo := &stubTxDeleteRepo{
		txByID: map[uuid.UUID]Transactions{
			txID: {
				ID:              txID,
				CreatedByUserID: userID,
				Title:           "Kopi",
				Scope:           "personal",
				Type:            "expense",
				TotalAmount:     25000,
			},
		},
		deleted: make(map[uuid.UUID]bool),
	}
	spy := &spyTxNotifier{}
	svc := NewService(repo, nil, nil, nil).WithNotifier(spy)

	if err := svc.Delete(userID, txID); err != nil {
		t.Fatalf("Delete personal tx failed: %v", err)
	}
	if !repo.deleted[txID] {
		t.Fatalf("expected tx to be deleted")
	}
	if spy.deletedCalls != 0 {
		t.Fatalf("expected 0 group notifications for personal transaction delete, got %d", spy.deletedCalls)
	}
}

func TestExtractTransactionCurrency(t *testing.T) {
	trx := Transactions{
		TransactionLines: []transactionlines.TransactionLine{
			{Accounts: accounts.Account{Currency: "USD"}},
		},
	}
	if got := extractTransactionCurrency(trx); got != "USD" {
		t.Fatalf("expected USD, got %s", got)
	}
	if got := extractTransactionCurrency(Transactions{}); got != "IDR" {
		t.Fatalf("expected IDR default, got %s", got)
	}
}
