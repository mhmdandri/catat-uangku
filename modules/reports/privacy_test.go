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

func TestGroupReportExcludesOtherMembersNonSharedAccountsAndTransactions(t *testing.T) {
	ownerID := uuid.New()
	memberID := uuid.New()
	groupID := uuid.New()
	sharedAccID := uuid.New()
	privateAccID := uuid.New()
	catID := uuid.New()

	loc := common.JakartaLocation()
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, loc)
	end := time.Date(2027, 1, 1, 0, 0, 0, 0, loc)

	sharedAcc := accounts.Account{
		ID: sharedAccID, OwnerUserID: ownerID, GroupID: &groupID,
		Name: "Kas Bersama", Type: "bank", Currency: "IDR", Scope: "group", IsShared: true, Balance: 1000000,
	}
	privateAcc := accounts.Account{
		ID: privateAccID, OwnerUserID: ownerID, GroupID: &groupID,
		Name: "Rekening Pribadi Owner", Type: "bank", Currency: "IDR", Scope: "group", IsShared: false, Balance: 9000000,
	}

	repo := &stubReportRepo{
		groupCount: 2,
		groupAccs: map[uuid.UUID][]accounts.Account{
			groupID: {sharedAcc, privateAcc},
		},
		groupTxs: map[uuid.UUID][]transactions.Transactions{
			groupID: {
				{
					ID: uuid.New(), GroupID: &groupID, CreatedByUserID: ownerID, CategoryID: catID,
					Title: "Belanja Bersama", Type: "expense", TotalAmount: 200000, Scope: "group", Date: start.AddDate(0, 0, 1),
					Category:         categories.Category{ID: catID, Name: "Belanja"},
					TransactionLines: []transactionlines.TransactionLine{{AccountID: sharedAccID, Accounts: sharedAcc, Debit: 200000}},
				},
				{
					ID: uuid.New(), GroupID: &groupID, CreatedByUserID: ownerID, CategoryID: catID,
					Title: "Pengeluaran Rahasia", Type: "expense", TotalAmount: 500000, Scope: "group", Date: start.AddDate(0, 0, 2),
					Category:         categories.Category{ID: catID, Name: "Belanja"},
					TransactionLines: []transactionlines.TransactionLine{{AccountID: privateAccID, Accounts: privateAcc, Debit: 500000}},
				},
			},
		},
	}

	gRepo := &stubGroupRepo{
		userGroups: []groups.Group{
			{
				ID:   groupID,
				Name: "Keluarga",
				Type: "family",
				GroupMembers: []groupmembers.GroupMember{
					{GroupID: groupID, UserID: ownerID, Role: "owner", IsActive: true},
					{GroupID: groupID, UserID: memberID, Role: "member", IsActive: true},
				},
			},
		},
	}

	svc := NewService(repo, gRepo)

	// Member (bukan owner privateAcc) tidak boleh melihat privateAcc maupun saldonya maupun transaksinya
	res, err := svc.GetFinancialReport(memberID, start, end, 6)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Groups) != 1 {
		t.Fatalf("expected 1 group report, got %d", len(res.Groups))
	}
	gr := res.Groups[0]
	if len(gr.Accounts) != 1 || gr.Accounts[0].ID != sharedAccID.String() {
		t.Fatalf("member must only see shared account, got accounts=%+v", gr.Accounts)
	}
	if gr.Summary.TotalBalance != 1000000 {
		t.Fatalf("member total_balance = %.2f, want 1000000 (must not leak private account balance)", gr.Summary.TotalBalance)
	}
	if len(gr.Transactions) != 1 || gr.Transactions[0].Title != "Belanja Bersama" {
		t.Fatalf("member must not see transaction tied to another member's non-shared account, got %+v", gr.Transactions)
	}
	if gr.Summary.TotalExpense != 200000 {
		t.Fatalf("member total_expense = %.2f, want 200000", gr.Summary.TotalExpense)
	}
}
