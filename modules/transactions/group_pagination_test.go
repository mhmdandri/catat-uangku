package transactions

import (
	"catatan-keuangan/modules/categories"
	groupmembers "catatan-keuangan/modules/group_members"
	"testing"
	"time"

	"github.com/google/uuid"
)

type stubPaginatedGroupRepo struct {
	gotType   string
	gotScope  string
	gotSearch string
	gotPage   int
	gotLimit  int
	items     []Transactions
	summary   TransactionSummary
	total     int64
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
func (r *stubPaginatedGroupRepo) GetTransactionByUserIDPaginated(_ uuid.UUID, _ time.Time, _ time.Time, txType, scope, search string, page, limit int) ([]Transactions, TransactionSummary, int64, error) {
	r.gotType = txType
	r.gotScope = scope
	r.gotSearch = search
	r.gotPage = page
	r.gotLimit = limit
	return r.items, r.summary, r.total, nil
}
func (r *stubPaginatedGroupRepo) GetTransactionByGroupID(uuid.UUID, uuid.UUID, time.Time, time.Time) ([]Transactions, error) {
	return nil, nil
}
func (r *stubPaginatedGroupRepo) GetTransactionByGroupIDPaginated(_ uuid.UUID, _ uuid.UUID, _ time.Time, _ time.Time, txType, search string, page, limit int) ([]Transactions, TransactionSummary, int64, error) {
	r.gotType = txType
	r.gotSearch = search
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

	res, err := svc.GetTransactionByGroupIDPaginated(userID, groupID, start, end, "", "makan", 0, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if repo.gotPage != 1 || repo.gotLimit != 5 || repo.gotSearch != "makan" {
		t.Fatalf("expected default page=1 limit=5 search=makan, got page=%d limit=%d search=%q", repo.gotPage, repo.gotLimit, repo.gotSearch)
	}
	if res.Pagination.TotalItems != 13 || res.Pagination.TotalPages != 3 {
		t.Fatalf("expected total_items=13 total_pages=3, got %+v", res.Pagination)
	}

	// Unauthorized non-member must fail
	if _, err := svc.GetTransactionByGroupIDPaginated(uuid.New(), groupID, start, end, "expense", "", 1, 5); err == nil {
		t.Fatalf("expected forbidden error for non-member")
	}

	userRes, err := svc.GetTransactionByUserIDPaginated(userID, start, end, "income", "personal", "gaji", 2, 5)
	if err != nil {
		t.Fatalf("unexpected user pagination error: %v", err)
	}
	if repo.gotType != "income" || repo.gotScope != "personal" || repo.gotSearch != "gaji" || repo.gotPage != 2 || repo.gotLimit != 5 {
		t.Fatalf("unexpected repo args: type=%q scope=%q search=%q page=%d limit=%d", repo.gotType, repo.gotScope, repo.gotSearch, repo.gotPage, repo.gotLimit)
	}
	if userRes.Pagination.TotalPages != 3 {
		t.Fatalf("expected 3 total pages, got %+v", userRes.Pagination)
	}
}

func TestBuildTransactionSummaryIncludesExpenseByCategory(t *testing.T) {
	foodID := uuid.New()
	transportID := uuid.New()
	incomeCatID := uuid.New()
	foodColor := "#EF4444"

	summary := BuildTransactionSummary([]Transactions{
		{
			ID:          uuid.New(),
			CategoryID:  foodID,
			Type:        "expense",
			TotalAmount: 40000,
			Category:    categories.Category{ID: foodID, Name: "Makanan", Color: &foodColor, Icon: "Utensils"},
		},
		{
			ID:          uuid.New(),
			CategoryID:  transportID,
			Type:        "expense",
			TotalAmount: 90000,
			Category:    categories.Category{ID: transportID, Name: "Transport"},
		},
		{
			ID:          uuid.New(),
			CategoryID:  foodID,
			Type:        "expense",
			TotalAmount: 25000,
			Category:    categories.Category{ID: foodID, Name: "Makanan", Color: &foodColor, Icon: "Utensils"},
		},
		{
			ID:          uuid.New(),
			CategoryID:  incomeCatID,
			Type:        "income",
			TotalAmount: 500000,
			Category:    categories.Category{ID: incomeCatID, Name: "Gaji"},
		},
	})

	if summary.TotalIncome != 500000 || summary.TotalExpense != 155000 || summary.TotalCount != 4 {
		t.Fatalf("unexpected totals: %+v", summary)
	}
	if len(summary.ExpenseByCategory) != 2 {
		t.Fatalf("expected 2 expense categories, got %d", len(summary.ExpenseByCategory))
	}
	if summary.ExpenseByCategory[0].Name != "Transport" || summary.ExpenseByCategory[0].Amount != 90000 || summary.ExpenseByCategory[0].Color != "#6B7280" {
		t.Fatalf("unexpected top expense category: %+v", summary.ExpenseByCategory[0])
	}
	if summary.ExpenseByCategory[1].Name != "Makanan" || summary.ExpenseByCategory[1].Amount != 65000 {
		t.Fatalf("unexpected second expense category: %+v", summary.ExpenseByCategory[1])
	}
}
