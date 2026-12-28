package transactions

import (
	"catatan-keuangan/modules/accounts"
	"catatan-keuangan/modules/common"
	groupmembers "catatan-keuangan/modules/group_members"
	transactionlines "catatan-keuangan/modules/transaction_lines"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestGroupTransactionPrivacyAndWriteAuthorization(t *testing.T) {
	groupID := uuid.New()
	ownerID := uuid.New()
	adminID := uuid.New()
	member1ID := uuid.New()
	member2ID := uuid.New()
	formerID := uuid.New()

	sharedAcc := accounts.Account{
		ID: uuid.New(), OwnerUserID: ownerID, GroupID: &groupID, Scope: "group", IsShared: true,
	}
	privateAcc := accounts.Account{
		ID: uuid.New(), OwnerUserID: ownerID, GroupID: &groupID, Scope: "group", IsShared: false,
	}

	sharedTxID := uuid.New()
	privateTxID := uuid.New()

	db := newTransferMemDB()
	db.members = []groupmembers.GroupMember{
		{ID: uuid.New(), GroupID: groupID, UserID: ownerID, Role: "owner", IsActive: true},
		{ID: uuid.New(), GroupID: groupID, UserID: adminID, Role: "admin", IsActive: true},
		{ID: uuid.New(), GroupID: groupID, UserID: member1ID, Role: "member", IsActive: true},
		{ID: uuid.New(), GroupID: groupID, UserID: member2ID, Role: "member", IsActive: true},
		{ID: uuid.New(), GroupID: groupID, UserID: formerID, Role: "member", IsActive: false},
	}
	gdb := db.openGormDB(t)

	repo := &stubTxDeleteRepo{
		txByID: map[uuid.UUID]Transactions{
			sharedTxID: {
				ID: sharedTxID, GroupID: &groupID, CreatedByUserID: member1ID, Scope: "group",
				TransactionLines: []transactionlines.TransactionLine{{AccountID: sharedAcc.ID, Accounts: sharedAcc}},
			},
			privateTxID: {
				ID: privateTxID, GroupID: &groupID, CreatedByUserID: ownerID, Scope: "group",
				TransactionLines: []transactionlines.TransactionLine{{AccountID: privateAcc.ID, Accounts: privateAcc}},
			},
		},
		deleted: make(map[uuid.UUID]bool),
	}
	svc := NewService(repo, gdb, nil, nil)

	// 1. Shared group tx: active members can read, former member cannot
	if _, err := svc.FindByID(member2ID, sharedTxID); err != nil {
		t.Fatalf("active member2 should read shared group tx: %v", err)
	}
	if _, err := svc.FindByID(formerID, sharedTxID); !errors.Is(err, common.ErrForbidden) {
		t.Fatalf("former member must get ErrForbidden reading shared group tx, got %v", err)
	}

	// 2. Non-shared group account tx: only account owner can read; other member & admin rejected
	if _, err := svc.FindByID(ownerID, privateTxID); err != nil {
		t.Fatalf("owner should read own non-shared group account tx: %v", err)
	}
	if _, err := svc.FindByID(member2ID, privateTxID); !errors.Is(err, common.ErrForbidden) {
		t.Fatalf("member2 must get ErrForbidden on other member's non-shared account tx, got %v", err)
	}
	if _, err := svc.FindByID(adminID, privateTxID); !errors.Is(err, common.ErrForbidden) {
		t.Fatalf("admin must get ErrForbidden on other member's non-shared account tx, got %v", err)
	}

	// 3. Delete shared group tx: member2 (non-creator, non-admin) rejected; admin/creator allowed
	if err := svc.Delete(member2ID, sharedTxID); !errors.Is(err, common.ErrForbidden) {
		t.Fatalf("member2 must get ErrForbidden deleting member1's group tx, got %v", err)
	}
	if err := svc.Delete(adminID, sharedTxID); err != nil {
		t.Fatalf("group admin should be allowed to delete shared group tx, got %v", err)
	}
}
