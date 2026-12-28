package reports

import (
	"catatan-keuangan/modules/accounts"
	"catatan-keuangan/modules/categories"
	"catatan-keuangan/modules/common"
	groupmembers "catatan-keuangan/modules/group_members"
	"catatan-keuangan/modules/groups"
	transactionlines "catatan-keuangan/modules/transaction_lines"
	"catatan-keuangan/modules/transactions"
	"testing"
	"time"

	"github.com/google/uuid"
)

type stubReportRepo struct {
	personalCount      int64
	groupCount         int64
	personalAccs       []accounts.Account
	groupAccs          map[uuid.UUID][]accounts.Account
	personalTxs        []transactions.Transactions
	groupTxs           map[uuid.UUID][]transactions.Transactions
	personalTrends     []TrendMetricRow
	groupTrends        map[uuid.UUID][]TrendMetricRow
	gotPersonalStart   time.Time
	gotPersonalEnd     time.Time
	gotGroupStart      map[uuid.UUID]time.Time
	gotGroupEnd        map[uuid.UUID]time.Time
}

func (r *stubReportRepo) CountPersonalTransactions(uuid.UUID) (int64, error) {
	return r.personalCount, nil
}
func (r *stubReportRepo) CountGroupTransactions([]uuid.UUID, uuid.UUID) (int64, error) {
	return r.groupCount, nil
}
func (r *stubReportRepo) GetPersonalAccounts(uuid.UUID) ([]accounts.Account, error) {
	return r.personalAccs, nil
}
func (r *stubReportRepo) GetGroupAccounts(groupID, _ uuid.UUID) ([]accounts.Account, error) {
	return r.groupAccs[groupID], nil
}
func (r *stubReportRepo) GetPersonalTransactions(_ uuid.UUID, start, end time.Time) ([]transactions.Transactions, error) {
	r.gotPersonalStart = start
	r.gotPersonalEnd = end
	return r.personalTxs, nil
}
func (r *stubReportRepo) GetGroupTransactions(groupID, _ uuid.UUID, start, end time.Time) ([]transactions.Transactions, error) {
	if r.gotGroupStart == nil {
		r.gotGroupStart = make(map[uuid.UUID]time.Time)
	}
	if r.gotGroupEnd == nil {
		r.gotGroupEnd = make(map[uuid.UUID]time.Time)
	}
	r.gotGroupStart[groupID] = start
	r.gotGroupEnd[groupID] = end
	return r.groupTxs[groupID], nil
}
func (r *stubReportRepo) GetPersonalTrendMetrics(uuid.UUID, time.Time, time.Time) ([]TrendMetricRow, error) {
	return r.personalTrends, nil
}
func (r *stubReportRepo) GetGroupTrendMetrics(groupID, _ uuid.UUID, _, _ time.Time) ([]TrendMetricRow, error) {
	return r.groupTrends[groupID], nil
}

type stubGroupRepo struct {
	userGroups []groups.Group
}

func (r *stubGroupRepo) Create(g groups.Group) (groups.Group, error)  { return g, nil }
func (r *stubGroupRepo) FindByID(uuid.UUID) (groups.Group, error)     { return groups.Group{}, nil }
func (r *stubGroupRepo) FindGroupByUserID(uuid.UUID) ([]groups.Group, error) {
	return r.userGroups, nil
}
func (r *stubGroupRepo) Update(uuid.UUID, string, string, *int) error { return nil }
func (r *stubGroupRepo) Delete(uuid.UUID) error                 { return nil }
func (r *stubGroupRepo) FindActiveMember(uuid.UUID, uuid.UUID) (groupmembers.GroupMember, error) {
	return groupmembers.GroupMember{}, nil
}
func (r *stubGroupRepo) DeactivateMember(uuid.UUID, uuid.UUID) error { return nil }

func TestGetFinancialReportSoloUser(t *testing.T) {
	userID := uuid.New()
	accID := uuid.New()
	incomeCatID := uuid.New()
	expenseCatID := uuid.New()
	transferCatID := uuid.New()
	loc := common.JakartaLocation()
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, loc)
	end := time.Date(2027, 1, 1, 0, 0, 0, 0, loc)

	repo := &stubReportRepo{
		personalCount: 3,
		personalAccs: []accounts.Account{
			{ID: accID, Name: "BCA", Type: "bank", Currency: "IDR", Balance: 1500000},
		},
		personalTxs: []transactions.Transactions{
			{
				ID: uuid.New(), CreatedByUserID: userID, CategoryID: incomeCatID, Title: "Gaji", Type: "income", TotalAmount: 2000000, Scope: "personal", Date: start.AddDate(0, 0, 1),
				Category:         categories.Category{ID: incomeCatID, Name: "Gaji Bulanan", Icon: "TrendingUp"},
				TransactionLines: []transactionlines.TransactionLine{{AccountID: accID, Credit: 2000000}},
			},
			{
				ID: uuid.New(), CreatedByUserID: userID, CategoryID: expenseCatID, Title: "Makan", Type: "expense", TotalAmount: 500000, Scope: "personal", Date: start.AddDate(0, 0, 2),
				Category:         categories.Category{ID: expenseCatID, Name: "Makanan", Icon: "Utensils"},
				TransactionLines: []transactionlines.TransactionLine{{AccountID: accID, Debit: 500000}},
			},
			{
				ID: uuid.New(), CreatedByUserID: userID, CategoryID: transferCatID, Title: "Transfer", Type: "expense", TotalAmount: 300000, Scope: "personal", IsTransfer: true, Date: start.AddDate(0, 0, 3),
				Category:         categories.Category{ID: transferCatID, Name: "Transfer"},
				TransactionLines: []transactionlines.TransactionLine{{AccountID: accID, Debit: 300000}},
			},
		},
	}

	svc := NewService(repo, &stubGroupRepo{})
	res, err := svc.GetFinancialReport(userID, start, end, 6)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Personal == nil {
		t.Fatalf("expected personal report for solo user")
	}
	if len(res.Groups) != 0 {
		t.Fatalf("expected 0 groups, got %d", len(res.Groups))
	}
	if res.Period.Label != "Desember 2026" {
		t.Fatalf("expected Desember 2026, got %q", res.Period.Label)
	}
	// Transfer must be excluded from totals
	if res.Personal.Summary.TotalIncome != 2000000 || res.Personal.Summary.TotalExpense != 500000 || res.Personal.Summary.NetCashflow != 1500000 || res.Personal.Summary.SavingRate != 75 {
		t.Fatalf("unexpected summary: %+v", res.Personal.Summary)
	}
	if res.Personal.Summary.TransactionCount != 2 {
		t.Fatalf("expected 2 non-transfer transactions, got %d", res.Personal.Summary.TransactionCount)
	}
	if len(res.Personal.Accounts) != 1 || res.Personal.Accounts[0].Income != 2000000 || res.Personal.Accounts[0].Expense != 500000 {
		t.Fatalf("unexpected account breakdown: %+v", res.Personal.Accounts)
	}
}

func TestGetFinancialReportGroupOnlyAndCombined(t *testing.T) {
	userA := uuid.New()
	userB := uuid.New()
	groupID := uuid.New()
	groupAccID := uuid.New()
	catID := uuid.New()
	loc := common.JakartaLocation()
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, loc)
	end := time.Date(2027, 1, 1, 0, 0, 0, 0, loc)

	g := groups.Group{
		ID:   groupID,
		Name: "Kos Melati",
		Type: "household",
		GroupMembers: []groupmembers.GroupMember{
			{UserID: userA, Role: "owner", UserName: "Andri", UserEmail: "andri@example.com"},
			{UserID: userB, Role: "member", UserName: "Budi", UserEmail: "budi@example.com"},
		},
	}

	baseRepo := &stubReportRepo{
		personalCount: 0,
		groupCount:    2,
		groupAccs: map[uuid.UUID][]accounts.Account{
			groupID: {{ID: groupAccID, Name: "Kas Kos", Type: "cash", Currency: "IDR", Balance: 700000}},
		},
		groupTxs: map[uuid.UUID][]transactions.Transactions{
			groupID: {
				{
					ID: uuid.New(), GroupID: &groupID, CreatedByUserID: userA, CategoryID: catID, Title: "Iuran", Type: "income", TotalAmount: 1000000, Scope: "group", Date: start.AddDate(0, 0, 1),
					Category:         categories.Category{ID: catID, Name: "Kas"},
					TransactionLines: []transactionlines.TransactionLine{{AccountID: groupAccID, Credit: 1000000}},
				},
				{
					ID: uuid.New(), GroupID: &groupID, CreatedByUserID: userB, CategoryID: catID, Title: "Listrik", Type: "expense", TotalAmount: 300000, Scope: "group", Date: start.AddDate(0, 0, 2),
					Category:         categories.Category{ID: catID, Name: "Listrik"},
					TransactionLines: []transactionlines.TransactionLine{{AccountID: groupAccID, Debit: 300000}},
				},
			},
		},
	}

	// Case 1: Group-only user (no personal transactions) -> Personal omitted, Group populated
	svc := NewService(baseRepo, &stubGroupRepo{userGroups: []groups.Group{g}})
	groupOnlyRes, err := svc.GetFinancialReport(userA, start, end, 6)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if groupOnlyRes.Personal != nil {
		t.Fatalf("expected Personal to be nil for group-only user")
	}
	if len(groupOnlyRes.Groups) != 1 {
		t.Fatalf("expected 1 group report, got %d", len(groupOnlyRes.Groups))
	}
	gr := groupOnlyRes.Groups[0]
	if gr.Summary.TotalIncome != 1000000 || gr.Summary.TotalExpense != 300000 || gr.Summary.NetCashflow != 700000 {
		t.Fatalf("unexpected group summary: %+v", gr.Summary)
	}
	if len(gr.MemberBreakdown) != 2 {
		t.Fatalf("expected 2 members in breakdown, got %d", len(gr.MemberBreakdown))
	}

	// Case 2: Both personal and group transactions -> BOTH Personal and Groups populated
	baseRepo.personalCount = 1
	combinedRes, err := svc.GetFinancialReport(userA, start, end, 6)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if combinedRes.Personal == nil || len(combinedRes.Groups) != 1 {
		t.Fatalf("expected both personal and group reports, got personal=%v groups=%d", combinedRes.Personal != nil, len(combinedRes.Groups))
	}
}

func TestGetFinancialReportIndependentPersonalAndGroupPeriods(t *testing.T) {
	userID := uuid.New()
	groupA := uuid.New()
	groupB := uuid.New()
	loc := common.JakartaLocation()
	now := time.Date(2026, time.December, 27, 14, 0, 0, 0, loc)

	repo := &stubReportRepo{
		personalCount: 1,
		groupCount:    2,
		groupAccs:     map[uuid.UUID][]accounts.Account{},
		groupTxs:      map[uuid.UUID][]transactions.Transactions{},
	}
	groupRepo := &stubGroupRepo{
		userGroups: []groups.Group{
			{ID: groupA, Name: "Keluarga", Type: "family", PeriodStartDay: 1},
			{ID: groupB, Name: "Proyek", Type: "project", PeriodStartDay: 15},
		},
	}

	svc := NewService(repo, groupRepo).WithUserPeriodLookup(func(uuid.UUID) int { return 26 })
	svc.nowFunc = func() time.Time { return now }

	res, err := svc.GetFinancialReportWithOptions(userID, ReportQueryOptions{
		Preset:       "this_period",
		PeriodOffset: 0,
		Months:       6,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Personal == nil {
		t.Fatalf("expected Personal report")
	}
	if res.Personal.Period.StartDate != "2026-12-26" || res.Personal.Period.EndDate != "2027-01-25" || res.Personal.Period.StartDay != 26 {
		t.Fatalf("unexpected personal period: %+v", res.Personal.Period)
	}
	if len(res.Groups) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(res.Groups))
	}
	if res.Groups[0].Period.StartDate != "2026-12-01" || res.Groups[0].Period.EndDate != "2026-12-31" || res.Groups[0].Period.StartDay != 1 {
		t.Fatalf("unexpected group A period: %+v", res.Groups[0].Period)
	}
	if res.Groups[1].Period.StartDate != "2026-12-15" || res.Groups[1].Period.EndDate != "2027-01-14" || res.Groups[1].Period.StartDay != 15 {
		t.Fatalf("unexpected group B period: %+v", res.Groups[1].Period)
	}
	if repo.gotPersonalStart.Format("2006-01-02") != "2026-12-26" || repo.gotGroupStart[groupA].Format("2006-01-02") != "2026-12-01" || repo.gotGroupStart[groupB].Format("2006-01-02") != "2026-12-15" {
		t.Fatalf("repo queries did not use independent bounds: personal=%s gA=%s gB=%s",
			repo.gotPersonalStart.Format("2006-01-02"),
			repo.gotGroupStart[groupA].Format("2006-01-02"),
			repo.gotGroupStart[groupB].Format("2006-01-02"),
		)
	}
}
