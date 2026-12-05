package transactions

import (
	"catatan-keuangan/modules/accounts"
	"catatan-keuangan/modules/categories"
	"catatan-keuangan/modules/common"
	groupmembers "catatan-keuangan/modules/group_members"
	transactionlines "catatan-keuangan/modules/transaction_lines"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type transferMemDB struct {
	mu          sync.Mutex
	accounts    map[uuid.UUID]accounts.Account
	members     []groupmembers.GroupMember
	categories  map[uuid.UUID]categories.Category
	txs         map[uuid.UUID]Transactions
	lines       []transactionlines.TransactionLine
	rolledBack  int
}

func newTransferMemDB() *transferMemDB {
	return &transferMemDB{
		accounts:   make(map[uuid.UUID]accounts.Account),
		categories: make(map[uuid.UUID]categories.Category),
		txs:        make(map[uuid.UUID]Transactions),
	}
}

func (db *transferMemDB) openGormDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB := sql.OpenDB(&transferConnector{db: db})
	t.Cleanup(func() { _ = sqlDB.Close() })

	gdb, err := gorm.Open(postgres.New(postgres.Config{
		Conn:                 sqlDB,
		PreferSimpleProtocol: true,
	}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("gorm.Open failed: %v", err)
	}
	return gdb
}

type transferOKResult int64

func (r transferOKResult) LastInsertId() (int64, error) { return 1, nil }
func (r transferOKResult) RowsAffected() (int64, error) { return int64(r), nil }

type transferConnector struct{ db *transferMemDB }

func (c *transferConnector) Connect(context.Context) (driver.Conn, error) {
	return &transferConn{db: c.db}, nil
}
func (c *transferConnector) Driver() driver.Driver { return nil }

type transferConn struct {
	db           *transferMemDB
	inTx         bool
	txCategories map[uuid.UUID]categories.Category
	txTxs        map[uuid.UUID]Transactions
	txLines      []transactionlines.TransactionLine
}

func (c *transferConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unsupported") }
func (c *transferConn) Close() error                        { return nil }
func (c *transferConn) Begin() (driver.Tx, error)           { return c.BeginTx(context.Background(), driver.TxOptions{}) }

func (c *transferConn) BeginTx(_ context.Context, _ driver.TxOptions) (driver.Tx, error) {
	c.db.mu.Lock()
	c.inTx = true
	c.txCategories = make(map[uuid.UUID]categories.Category, len(c.db.categories))
	for k, v := range c.db.categories {
		c.txCategories[k] = v
	}
	c.txTxs = make(map[uuid.UUID]Transactions, len(c.db.txs))
	for k, v := range c.db.txs {
		c.txTxs[k] = v
	}
	c.txLines = append([]transactionlines.TransactionLine(nil), c.db.lines...)
	return &transferTx{conn: c}, nil
}

func (c *transferConn) ExecContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Result, error) {
	return transferOKResult(1), nil
}

func (c *transferConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if strings.Contains(query, `INSERT INTO "transactions"`) {
		id := uuid.New()
		var groupID *uuid.UUID
		if s, ok := args[0].Value.(string); ok && s != "" {
			g := uuid.MustParse(s)
			groupID = &g
		}
		catID := uuid.MustParse(args[1].Value.(string))
		userID := uuid.MustParse(args[2].Value.(string))
		title, _ := args[3].Value.(string)
		dt, _ := args[4].Value.(time.Time)
		txType, _ := args[5].Value.(string)
		amount, _ := args[6].Value.(float64)
		scope, _ := args[7].Value.(string)
		var privateTo *uuid.UUID
		if s, ok := args[8].Value.(string); ok && s != "" {
			p := uuid.MustParse(s)
			privateTo = &p
		}
		var desc *string
		if s, ok := args[9].Value.(string); ok {
			descVal := s
			desc = &descVal
		}
		createdAt, _ := args[10].Value.(time.Time)
		updatedAt, _ := args[11].Value.(time.Time)
		if len(args) > 12 {
			if s, ok := args[12].Value.(string); ok && s != "" {
				id = uuid.MustParse(s)
			}
		}
		c.txTxs[id] = Transactions{
			ID:              id,
			GroupID:         groupID,
			CategoryID:      catID,
			CreatedByUserID: userID,
			Title:           title,
			Date:            dt,
			Type:            txType,
			TotalAmount:     amount,
			Scope:           scope,
			PrivateToUserID: privateTo,
			Description:     desc,
			CreatedAt:       createdAt,
			UpdatedAt:       updatedAt,
		}
		return &transferRows{cols: []string{"id"}, data: [][]driver.Value{{id.String()}}}, nil
	}

	if strings.Contains(query, `INSERT INTO "transaction_lines"`) {
		id := uuid.New()
		txID := uuid.MustParse(args[0].Value.(string))
		accID := uuid.MustParse(args[1].Value.(string))
		debit, _ := args[2].Value.(float64)
		credit, _ := args[3].Value.(float64)
		var note *string
		if s, ok := args[4].Value.(string); ok {
			n := s
			note = &n
		}
		if len(args) > 5 {
			if s, ok := args[5].Value.(string); ok && s != "" {
				id = uuid.MustParse(s)
			}
		}
		c.txLines = append(c.txLines, transactionlines.TransactionLine{
			ID:            id,
			TransactionID: txID,
			AccountID:     accID,
			Debit:         debit,
			Credit:        credit,
			Note:          note,
		})
		return &transferRows{cols: []string{"id"}, data: [][]driver.Value{{id.String()}}}, nil
	}

	if strings.Contains(query, `INSERT INTO "categories"`) {
		id := uuid.New()
		var groupID *uuid.UUID
		if s, ok := args[0].Value.(string); ok && s != "" {
			g := uuid.MustParse(s)
			groupID = &g
		}
		var ownerID *uuid.UUID
		if s, ok := args[1].Value.(string); ok && s != "" {
			o := uuid.MustParse(s)
			ownerID = &o
		}
		name, _ := args[2].Value.(string)
		catType, _ := args[3].Value.(string)
		var color *string
		if s, ok := args[4].Value.(string); ok {
			col := s
			color = &col
		}
		icon, _ := args[5].Value.(string)
		createdAt, _ := args[6].Value.(time.Time)
		updatedAt, _ := args[7].Value.(time.Time)
		if len(args) > 8 {
			if s, ok := args[8].Value.(string); ok && s != "" {
				id = uuid.MustParse(s)
			}
		}
		c.txCategories[id] = categories.Category{
			ID:          id,
			GroupID:     groupID,
			OwnerUserID: ownerID,
			Name:        name,
			Type:        catType,
			Color:       color,
			Icon:        icon,
			CreatedAt:   createdAt,
			UpdatedAt:   updatedAt,
		}
		return &transferRows{cols: []string{"id"}, data: [][]driver.Value{{id.String()}}}, nil
	}

	if strings.Contains(query, `FROM "accounts"`) && len(args) >= 1 {
		idStr, _ := args[0].Value.(string)
		id, err := uuid.Parse(idStr)
		if err != nil {
			return &transferRows{cols: []string{"id"}}, nil
		}
		acc, ok := c.db.accounts[id]
		if !ok {
			return &transferRows{cols: []string{"id"}}, nil
		}
		var groupVal driver.Value
		if acc.GroupID != nil {
			groupVal = acc.GroupID.String()
		}
		var numVal driver.Value
		if acc.Number != nil {
			numVal = *acc.Number
		}
		return &transferRows{
			cols: []string{"id", "owner_user_id", "group_id", "name", "type", "number", "first_balance", "currency", "scope", "is_shared", "is_active"},
			data: [][]driver.Value{{
				acc.ID.String(),
				acc.OwnerUserID.String(),
				groupVal,
				acc.Name,
				acc.Type,
				numVal,
				acc.FirstBalance,
				acc.Currency,
				acc.Scope,
				acc.IsShared,
				acc.IsActive,
			}},
		}, nil
	}

	if strings.Contains(query, `FROM "group_members"`) && len(args) >= 2 {
		gID := uuid.MustParse(args[0].Value.(string))
		uID := uuid.MustParse(args[1].Value.(string))
		for _, m := range c.db.members {
			if m.GroupID == gID && m.UserID == uID && m.IsActive {
				return &transferRows{cols: []string{"role"}, data: [][]driver.Value{{m.Role}}}, nil
			}
		}
		return &transferRows{cols: []string{"role"}}, nil
	}

	if strings.Contains(query, `FROM "categories"`) {
		catRow := func(cat categories.Category) *transferRows {
			var gVal, oVal, cVal driver.Value
			if cat.GroupID != nil {
				gVal = cat.GroupID.String()
			}
			if cat.OwnerUserID != nil {
				oVal = cat.OwnerUserID.String()
			}
			if cat.Color != nil {
				cVal = *cat.Color
			}
			return &transferRows{
				cols: []string{"id", "group_id", "owner_user_id", "name", "type", "color", "icon"},
				data: [][]driver.Value{{cat.ID.String(), gVal, oVal, cat.Name, cat.Type, cVal, cat.Icon}},
			}
		}
		sourceCats := c.txCategories
		if !c.inTx {
			sourceCats = c.db.categories
		}

		if strings.Contains(query, `owner_user_id =`) && len(args) >= 2 {
			uStr, _ := args[0].Value.(string)
			uID, _ := uuid.Parse(uStr)
			targetName, _ := args[1].Value.(string)
			for _, cat := range sourceCats {
				if cat.OwnerUserID != nil && *cat.OwnerUserID == uID && cat.GroupID == nil && strings.EqualFold(cat.Name, targetName) {
					return catRow(cat), nil
				}
			}
			return &transferRows{cols: []string{"id"}}, nil
		}

		if strings.Contains(query, `group_id IN`) && len(args) >= 2 {
			targetName, _ := args[len(args)-2].Value.(string)
			for _, arg := range args[:len(args)-2] {
				gStr, _ := arg.Value.(string)
				gID, err := uuid.Parse(gStr)
				if err != nil {
					continue
				}
				for _, cat := range sourceCats {
					if cat.GroupID != nil && *cat.GroupID == gID && strings.EqualFold(cat.Name, targetName) {
						return catRow(cat), nil
					}
				}
			}
			return &transferRows{cols: []string{"id"}}, nil
		}

		if strings.Contains(query, `owner_user_id IS NULL`) && len(args) >= 1 {
			targetName, _ := args[0].Value.(string)
			for _, cat := range sourceCats {
				if cat.OwnerUserID == nil && cat.GroupID == nil && strings.EqualFold(cat.Name, targetName) {
					return catRow(cat), nil
				}
			}
			return &transferRows{cols: []string{"id"}}, nil
		}

		if len(args) >= 1 {
			idStr, _ := args[0].Value.(string)
			id, err := uuid.Parse(idStr)
			if err != nil {
				return &transferRows{cols: []string{"id"}}, nil
			}
			cat, ok := sourceCats[id]
			if !ok {
				return &transferRows{cols: []string{"id"}}, nil
			}
			return catRow(cat), nil
		}
		return &transferRows{cols: []string{"id"}}, nil
	}

	if strings.Contains(query, `FROM "transactions"`) && len(args) >= 1 {
		idStr, _ := args[0].Value.(string)
		id, err := uuid.Parse(idStr)
		if err == nil {
			if trx, ok := c.txTxs[id]; ok {
				var gVal, dVal driver.Value
				if trx.GroupID != nil {
					gVal = trx.GroupID.String()
				}
				if trx.Description != nil {
					dVal = *trx.Description
				}
				return &transferRows{
					cols: []string{"id", "group_id", "category_id", "created_by_user_id", "title", "date", "type", "total_amount", "scope", "description", "created_at", "updated_at"},
					data: [][]driver.Value{{
						trx.ID.String(), gVal, trx.CategoryID.String(), trx.CreatedByUserID.String(),
						trx.Title, trx.Date, trx.Type, trx.TotalAmount, trx.Scope, dVal, trx.CreatedAt, trx.UpdatedAt,
					}},
				}, nil
			}
		}
		return &transferRows{cols: []string{"id"}}, nil
	}

	if strings.Contains(query, `FROM "transaction_lines"`) && len(args) >= 1 {
		txID, err := uuid.Parse(args[0].Value.(string))
		if err == nil {
			var rows [][]driver.Value
			for _, ln := range c.txLines {
				if ln.TransactionID == txID {
					var noteVal driver.Value
					if ln.Note != nil {
						noteVal = *ln.Note
					}
					rows = append(rows, []driver.Value{ln.ID.String(), ln.TransactionID.String(), ln.AccountID.String(), ln.Debit, ln.Credit, noteVal})
				}
			}
			return &transferRows{cols: []string{"id", "transaction_id", "account_id", "debit", "credit", "note"}, data: rows}, nil
		}
		return &transferRows{cols: []string{"id"}}, nil
	}

	if strings.Contains(query, `FROM "attachments"`) {
		return &transferRows{cols: []string{"id"}}, nil
	}

	return &transferRows{cols: []string{"id"}}, nil
}

type transferTx struct{ conn *transferConn }

func (tx *transferTx) Commit() error {
	if tx.conn.inTx {
		tx.conn.db.categories = tx.conn.txCategories
		tx.conn.db.txs = tx.conn.txTxs
		tx.conn.db.lines = tx.conn.txLines
		tx.conn.inTx = false
		tx.conn.db.mu.Unlock()
	}
	return nil
}

func (tx *transferTx) Rollback() error {
	if tx.conn.inTx {
		tx.conn.db.rolledBack++
		tx.conn.inTx = false
		tx.conn.db.mu.Unlock()
	}
	return nil
}

type transferRows struct {
	cols []string
	data [][]driver.Value
	idx  int
}

func (r *transferRows) Columns() []string { return r.cols }
func (r *transferRows) Close() error      { return nil }
func (r *transferRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.data) {
		return io.EOF
	}
	copy(dest, r.data[r.idx])
	r.idx++
	return nil
}

func strPtr(s string) *string    { return &s }
func uuidPtr(u uuid.UUID) *uuid.UUID { return &u }

func (db *transferMemDB) accountBalanceDelta(accountID uuid.UUID) float64 {
	var delta float64
	for _, ln := range db.lines {
		if ln.AccountID == accountID {
			delta += ln.Credit - ln.Debit
		}
	}
	return delta
}

func TestCreateTransferMatrixAndValidation(t *testing.T) {
	userID := uuid.New()
	otherUserID := uuid.New()
	groupA := uuid.New()
	groupB := uuid.New()
	otherGroup := uuid.New()

	personalBCA := accounts.Account{ID: uuid.New(), OwnerUserID: userID, Name: "BCA", Type: "bank", Currency: "IDR", Scope: "personal", IsActive: true, FirstBalance: 1000000}
	personalCash := accounts.Account{ID: uuid.New(), OwnerUserID: userID, Name: "Cash", Type: "cash", Currency: "IDR", Scope: "personal", IsActive: true, FirstBalance: 100000}
	inactiveAcc := accounts.Account{ID: uuid.New(), OwnerUserID: userID, Name: "Closed", Type: "bank", Currency: "IDR", Scope: "personal", IsActive: false}
	otherPersonal := accounts.Account{ID: uuid.New(), OwnerUserID: otherUserID, Name: "Other", Type: "bank", Currency: "IDR", Scope: "personal", IsActive: true}

	groupASavings := accounts.Account{ID: uuid.New(), OwnerUserID: otherUserID, GroupID: &groupA, Name: "Family Savings", Type: "bank", Currency: "IDR", Scope: "group", IsShared: true, IsActive: true, FirstBalance: 2000000}
	groupBChecking := accounts.Account{ID: uuid.New(), OwnerUserID: otherUserID, GroupID: &groupB, Name: "Trip Checking", Type: "bank", Currency: "IDR", Scope: "group", IsShared: true, IsActive: true, FirstBalance: 500000}
	groupAPrivate := accounts.Account{ID: uuid.New(), OwnerUserID: otherUserID, GroupID: &groupA, Name: "Unshared", Type: "cash", Currency: "IDR", Scope: "group", IsShared: false, IsActive: true}
	otherGroupAcc := accounts.Account{ID: uuid.New(), OwnerUserID: otherUserID, GroupID: &otherGroup, Name: "Other Group", Type: "bank", Currency: "IDR", Scope: "group", IsShared: true, IsActive: true}

	personalCat := categories.Category{ID: uuid.New(), OwnerUserID: &userID, Name: "Transfer Pribadi", Type: "expense", Icon: "ArrowLeftRight"}
	globalCat := categories.Category{ID: uuid.New(), Name: "Lain-lain", Type: "expense", Icon: "MoreHorizontal"}
	groupACat := categories.Category{ID: uuid.New(), GroupID: &groupA, Name: "Transfer Family", Type: "expense", Icon: "Users"}
	otherUserCat := categories.Category{ID: uuid.New(), OwnerUserID: &otherUserID, Name: "Secret", Type: "expense", Icon: "Lock"}
	otherGroupCat := categories.Category{ID: uuid.New(), GroupID: &otherGroup, Name: "Foreign Group", Type: "expense", Icon: "Lock"}

	setup := func() (*transferMemDB, Service) {
		db := newTransferMemDB()
		for _, a := range []accounts.Account{personalBCA, personalCash, inactiveAcc, otherPersonal, groupASavings, groupBChecking, groupAPrivate, otherGroupAcc} {
			db.accounts[a.ID] = a
		}
		db.members = []groupmembers.GroupMember{
			{ID: uuid.New(), GroupID: groupA, UserID: userID, Role: "member", IsActive: true},
			{ID: uuid.New(), GroupID: groupB, UserID: userID, Role: "admin", IsActive: true},
		}
		for _, c := range []categories.Category{personalCat, globalCat, groupACat, otherUserCat, otherGroupCat} {
			db.categories[c.ID] = c
		}
		gdb := db.openGormDB(t)
		svc := NewService(NewRepository(gdb), gdb, nil, categories.NewRepository(gdb))
		return db, svc
	}

	customDate := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

	t.Run("personal to personal", func(t *testing.T) {
		db, svc := setup()
		res, err := svc.CreateTransfer(userID, TransferRequest{
			FromAccountID: personalBCA.ID,
			ToAccountID:   personalCash.ID,
			CategoryID:    uuidPtr(personalCat.ID),
			Title:         "Tarikan Tunai",
			TotalAmount:   500000,
			Description:   strPtr("Ambil uang ATM"),
			Date:          &customDate,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.ExpenseTransaction.Type != "expense" || res.ExpenseTransaction.Scope != "personal" || res.ExpenseTransaction.GroupID != nil {
			t.Fatalf("unexpected expense tx: %+v", res.ExpenseTransaction)
		}
		if res.IncomeTransaction.Type != "income" || res.IncomeTransaction.Scope != "personal" || res.IncomeTransaction.GroupID != nil {
			t.Fatalf("unexpected income tx: %+v", res.IncomeTransaction)
		}
		if res.ExpenseTransaction.Title != "Tarikan Tunai (Transfer Out)" || res.IncomeTransaction.Title != "Tarikan Tunai (Transfer In)" {
			t.Fatalf("unexpected titles: out=%q in=%q", res.ExpenseTransaction.Title, res.IncomeTransaction.Title)
		}
		if !res.ExpenseTransaction.Date.Equal(customDate) || !res.IncomeTransaction.Date.Equal(customDate) {
			t.Fatalf("expected matching dates, got out=%s in=%s", res.ExpenseTransaction.Date, res.IncomeTransaction.Date)
		}
		if db.accountBalanceDelta(personalBCA.ID) != -500000 || db.accountBalanceDelta(personalCash.ID) != 500000 {
			t.Fatalf("unexpected balance deltas: from=%.0f to=%.0f", db.accountBalanceDelta(personalBCA.ID), db.accountBalanceDelta(personalCash.ID))
		}
		if res.ExpenseTransaction.Description == nil || !strings.Contains(*res.ExpenseTransaction.Description, "Cash") {
			t.Fatalf("expected audit trail peer reference in expense description, got %v", res.ExpenseTransaction.Description)
		}
	})

	t.Run("personal to group with global seeded category", func(t *testing.T) {
		db, svc := setup()
		res, err := svc.CreateTransfer(userID, TransferRequest{
			FromAccountID: personalBCA.ID,
			ToAccountID:   groupASavings.ID,
			CategoryID:    uuidPtr(globalCat.ID),
			Title:         "Setor Kas Keluarga",
			TotalAmount:   250000,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.ExpenseTransaction.Scope != "personal" || res.ExpenseTransaction.GroupID != nil {
			t.Fatalf("expected personal expense tx, got scope=%s group=%v", res.ExpenseTransaction.Scope, res.ExpenseTransaction.GroupID)
		}
		if res.IncomeTransaction.Scope != "group" || res.IncomeTransaction.GroupID == nil || *res.IncomeTransaction.GroupID != groupA {
			t.Fatalf("expected group A income tx, got scope=%s group=%v", res.IncomeTransaction.Scope, res.IncomeTransaction.GroupID)
		}
		if db.accountBalanceDelta(personalBCA.ID) != -250000 || db.accountBalanceDelta(groupASavings.ID) != 250000 {
			t.Fatalf("unexpected balance deltas")
		}
	})

	t.Run("group to personal with group category", func(t *testing.T) {
		db, svc := setup()
		res, err := svc.CreateTransfer(userID, TransferRequest{
			FromAccountID: groupASavings.ID,
			ToAccountID:   personalCash.ID,
			CategoryID:    uuidPtr(groupACat.ID),
			Title:         "Reimburse Belanja",
			TotalAmount:   150000,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.ExpenseTransaction.Scope != "group" || res.ExpenseTransaction.GroupID == nil || *res.ExpenseTransaction.GroupID != groupA {
			t.Fatalf("expected group A expense tx")
		}
		if res.IncomeTransaction.Scope != "personal" || res.IncomeTransaction.GroupID != nil {
			t.Fatalf("expected personal income tx")
		}
		if db.accountBalanceDelta(groupASavings.ID) != -150000 || db.accountBalanceDelta(personalCash.ID) != 150000 {
			t.Fatalf("unexpected balance deltas")
		}
	})

	t.Run("group to group", func(t *testing.T) {
		db, svc := setup()
		res, err := svc.CreateTransfer(userID, TransferRequest{
			FromAccountID: groupASavings.ID,
			ToAccountID:   groupBChecking.ID,
			CategoryID:    uuidPtr(groupACat.ID),
			Title:         "Dana Liburan",
			TotalAmount:   750000,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.ExpenseTransaction.GroupID == nil || *res.ExpenseTransaction.GroupID != groupA {
			t.Fatalf("expected group A on expense tx")
		}
		if res.IncomeTransaction.GroupID == nil || *res.IncomeTransaction.GroupID != groupB {
			t.Fatalf("expected group B on income tx")
		}
		if db.accountBalanceDelta(groupASavings.ID) != -750000 || db.accountBalanceDelta(groupBChecking.ID) != 750000 {
			t.Fatalf("unexpected balance deltas")
		}
	})

	t.Run("default category resolves user Transfer category from DB", func(t *testing.T) {
		db, svc := setup()
		globalTransfer := categories.Category{ID: uuid.New(), Name: "Transfer", Type: "expense", Icon: "ArrowRightLeft"}
		userTransfer := categories.Category{ID: uuid.New(), OwnerUserID: &userID, Name: "Transfer", Type: "expense", Icon: "ArrowRightLeft"}
		db.categories[globalTransfer.ID] = globalTransfer
		db.categories[userTransfer.ID] = userTransfer

		res, err := svc.CreateTransfer(userID, TransferRequest{
			FromAccountID: personalBCA.ID,
			ToAccountID:   personalCash.ID,
			Title:         "Topup Cash",
			TotalAmount:   100000,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.ExpenseTransaction.CategoryID != userTransfer.ID || res.IncomeTransaction.CategoryID != userTransfer.ID {
			t.Fatalf("expected user DB Transfer category %s, got out=%s in=%s", userTransfer.ID, res.ExpenseTransaction.CategoryID, res.IncomeTransaction.CategoryID)
		}
	})

	t.Run("default category resolves group Transfer category from DB", func(t *testing.T) {
		db, svc := setup()
		globalTransfer := categories.Category{ID: uuid.New(), Name: "Transfer", Type: "expense", Icon: "ArrowRightLeft"}
		groupTransfer := categories.Category{ID: uuid.New(), GroupID: &groupA, Name: "Transfer", Type: "expense", Icon: "ArrowRightLeft"}
		db.categories[globalTransfer.ID] = globalTransfer
		db.categories[groupTransfer.ID] = groupTransfer

		res, err := svc.CreateTransfer(userID, TransferRequest{
			FromAccountID: personalBCA.ID,
			ToAccountID:   groupASavings.ID,
			Title:         "Setor Grup",
			TotalAmount:   100000,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.ExpenseTransaction.CategoryID != groupTransfer.ID || res.IncomeTransaction.CategoryID != groupTransfer.ID {
			t.Fatalf("expected group DB Transfer category %s, got out=%s in=%s", groupTransfer.ID, res.ExpenseTransaction.CategoryID, res.IncomeTransaction.CategoryID)
		}
	})

	t.Run("default category falls back to global Transfer category in DB", func(t *testing.T) {
		db, svc := setup()
		globalTransfer := categories.Category{ID: uuid.New(), Name: "Transfer", Type: "expense", Icon: "ArrowRightLeft"}
		db.categories[globalTransfer.ID] = globalTransfer

		res, err := svc.CreateTransfer(userID, TransferRequest{
			FromAccountID: personalBCA.ID,
			ToAccountID:   personalCash.ID,
			Title:         "Pindah Dana",
			TotalAmount:   50000,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.ExpenseTransaction.CategoryID != globalTransfer.ID || res.IncomeTransaction.CategoryID != globalTransfer.ID {
			t.Fatalf("expected global Transfer category %s, got out=%s in=%s", globalTransfer.ID, res.ExpenseTransaction.CategoryID, res.IncomeTransaction.CategoryID)
		}
	})

	t.Run("default category creates Transfer category for user when absent in DB", func(t *testing.T) {
		db, svc := setup()
		beforeCount := len(db.categories)

		res, err := svc.CreateTransfer(userID, TransferRequest{
			FromAccountID: personalBCA.ID,
			ToAccountID:   personalCash.ID,
			Title:         "Transfer Pertama",
			TotalAmount:   75000,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(db.categories) != beforeCount+1 {
			t.Fatalf("expected 1 new Transfer category created in DB, got delta=%d", len(db.categories)-beforeCount)
		}
		createdCat, ok := db.categories[res.ExpenseTransaction.CategoryID]
		if !ok || createdCat.Name != "Transfer" || createdCat.OwnerUserID == nil || *createdCat.OwnerUserID != userID {
			t.Fatalf("unexpected created category: %+v", createdCat)
		}
	})

	negatives := []struct {
		name    string
		req     TransferRequest
		wantErr error
	}{
		{
			name: "same account",
			req:  TransferRequest{FromAccountID: personalBCA.ID, ToAccountID: personalBCA.ID, CategoryID: uuidPtr(personalCat.ID), Title: "X", TotalAmount: 1000},
		},
		{
			name: "inactive from account",
			req:  TransferRequest{FromAccountID: inactiveAcc.ID, ToAccountID: personalCash.ID, CategoryID: uuidPtr(personalCat.ID), Title: "X", TotalAmount: 1000},
		},
		{
			name: "inactive to account",
			req:  TransferRequest{FromAccountID: personalBCA.ID, ToAccountID: inactiveAcc.ID, CategoryID: uuidPtr(personalCat.ID), Title: "X", TotalAmount: 1000},
		},
		{
			name:    "not owner of personal account",
			req:     TransferRequest{FromAccountID: personalBCA.ID, ToAccountID: otherPersonal.ID, CategoryID: uuidPtr(personalCat.ID), Title: "X", TotalAmount: 1000},
			wantErr: common.ErrForbidden,
		},
		{
			name:    "not member of group account",
			req:     TransferRequest{FromAccountID: personalBCA.ID, ToAccountID: otherGroupAcc.ID, CategoryID: uuidPtr(personalCat.ID), Title: "X", TotalAmount: 1000},
			wantErr: common.ErrForbidden,
		},
		{
			name:    "unshared group account",
			req:     TransferRequest{FromAccountID: groupAPrivate.ID, ToAccountID: personalCash.ID, CategoryID: uuidPtr(personalCat.ID), Title: "X", TotalAmount: 1000},
			wantErr: common.ErrForbidden,
		},
		{
			name: "other user personal category",
			req:  TransferRequest{FromAccountID: personalBCA.ID, ToAccountID: personalCash.ID, CategoryID: uuidPtr(otherUserCat.ID), Title: "X", TotalAmount: 1000},
		},
		{
			name: "unrelated group category",
			req:  TransferRequest{FromAccountID: personalBCA.ID, ToAccountID: groupASavings.ID, CategoryID: uuidPtr(otherGroupCat.ID), Title: "X", TotalAmount: 1000},
		},
		{
			name: "non-positive amount",
			req:  TransferRequest{FromAccountID: personalBCA.ID, ToAccountID: personalCash.ID, CategoryID: uuidPtr(personalCat.ID), Title: "X", TotalAmount: 0},
		},
		{
			name: "blank title",
			req:  TransferRequest{FromAccountID: personalBCA.ID, ToAccountID: personalCash.ID, CategoryID: uuidPtr(personalCat.ID), Title: "   ", TotalAmount: 1000},
		},
	}

	for _, tc := range negatives {
		t.Run("negative_"+tc.name, func(t *testing.T) {
			db, svc := setup()
			_, err := svc.CreateTransfer(userID, tc.req)
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("expected %v, got %v", tc.wantErr, err)
			}
			if len(db.txs) != 0 || len(db.lines) != 0 {
				t.Fatalf("expected zero persisted txs/lines on failed transfer, got txs=%d lines=%d", len(db.txs), len(db.lines))
			}
		})
	}
}
