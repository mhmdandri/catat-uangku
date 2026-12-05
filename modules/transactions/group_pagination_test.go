package transactions

import (
	groupmembers "catatan-keuangan/modules/group_members"
	"testing"
	"time"

	"github.com/google/uuid"
)

type stubPaginatedGroupRepo struct {
	gotType  string
	gotPage  int
	gotLimit int
	items    []Transactions
	summary  TransactionSummary
	total    int64
}

func (r *stubPaginatedGroupRepo) Create(t Transactions) (Transactions, error) { return t, nil }
func (r *stubPaginatedGroupRepo) FindByID(uuid.UUID) (Transactions, error)  { return Transactions{}, nil }
func (r *stubPaginatedGroupRepo) FindAllByUserID(uuid.UUID, time.Time, time.Time) ([]Transactions, error) {
	return nil, nil
}
func (r *stubPaginatedGroupRepo) Delete(uuid.UUID) error                     { return nil }
func (r *stubPaginatedGroupRepo) Update(uuid.UUID, Transactions) (Transactions, error) {
	return Transactions{}, nil
}
func (r *stubPaginatedGroupRepo) GetTransactionByAccountID(uuid.UUID, time.Time, time.Time) ([]Transactions, error) {
	return nil, nil
}
func (r *stubPaginatedGroupRepo) GetTransactionByUserID(uuid.UUID, time.Time, time.Time) ([]Transactions, error) {
	return nil, nil
}
func (r *stubPaginatedGroupRepo) GetTransactionByGroupID(uuid.UUID, time.Time, time.Time) ([]Transactions, error) {
	return nil, nil
}
func (r *stubPaginatedGroupRepo) GetTransactionByGroupIDPaginated(_ uuid.UUID, _ time.Time, _ time.Time, txType string, page, limit int) ([]Transactions, TransactionSummary, int64, error) {
	r.gotType = txType
	r.gotPage = page
	r.gotLimit = limit
	return r.items, r.summary, r.total, nil
}

func TestGetTransactionByGroupIDPaginated(t *testing.T) {
	userID := uuid.New()
	groupID := uuid.New()

	db := newTransferMemDB()
	db.members = []groupmembers.GroupMember{
		{ID: uuid.New(), GroupID: groupID, UserID: userID, Role: "member", IsActive: true},
	}
	gdb := db.openGormDB(t)

	repo := &stubPaginatedGroupRepo{
		items:   make([]Transactions, 5),
		summary: TransactionSummary{TotalCount: 13, TotalIncome: 500000, TotalExpense: 300000},
		total:   13,
	}
	svc := NewService(repo, gdb, nil, nil)

	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)

	res, err := svc.GetTransactionByGroupIDPaginated(userID, groupID, start, end, "", 0, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if repo.gotPage != 1 || repo.gotLimit != 5 {
		t.Fatalf("expected default page=1 limit=5, got page=%d limit=%d", repo.gotPage, repo.gotLimit)
	}
	if res.Pagination.TotalItems != 13 || res.Pagination.TotalPages != 3 {
		t.Fatalf("expected total_items=13 total_pages=3, got %+v", res.Pagination)
	}

	// Unauthorized non-member must fail
	if _, err := svc.GetTransactionByGroupIDPaginated(uuid.New(), groupID, start, end, "expense", 1, 5); err == nil {
		t.Fatalf("expected forbidden error for non-member")
	}
}
