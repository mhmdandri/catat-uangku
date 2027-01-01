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

func parseInsertCols(query string) []string {
	start := strings.Index(query, "(")
	end := strings.Index(query, ")")
	if start == -1 || end == -1 || end <= start {
		return nil
	}
	raw := strings.Split(query[start+1:end], ",")
	cols := make([]string, 0, len(raw))
	for _, r := range raw {
		cols = append(cols, strings.Trim(strings.TrimSpace(r), `"`))
	}
	return cols
}

func parseUpdateSetCols(query string) []string {
	setIdx := strings.Index(query, "SET ")
	whereIdx := strings.Index(query, " WHERE ")
	if setIdx == -1 || whereIdx == -1 || whereIdx <= setIdx+4 {
		return nil
	}
	raw := strings.Split(query[setIdx+4:whereIdx], ",")
	cols := make([]string, 0, len(raw))
	for _, r := range raw {
		parts := strings.SplitN(r, "=", 2)
		cols = append(cols, strings.Trim(strings.TrimSpace(parts[0]), `"`))
	}
	return cols
}

func (c *transferConn) activeTxs() map[uuid.UUID]Transactions {
	if c.inTx {
		return c.txTxs
	}
	return c.db.txs
}

func (c *transferConn) activeLines() []transactionlines.TransactionLine {
	if c.inTx {
		return c.txLines
	}
	return c.db.lines
}

func (c *transferConn) txRowValues(trx Transactions) []driver.Value {
	var gVal, tVal, pVal, dVal driver.Value
	if trx.GroupID != nil {
		gVal = trx.GroupID.String()
	}
	if trx.TransferID != nil {
		tVal = trx.TransferID.String()
	}
	if trx.PrivateToUserID != nil {
		pVal = trx.PrivateToUserID.String()
	}
	if trx.Description != nil {
		dVal = *trx.Description
	}
	return []driver.Value{
		trx.ID.String(), gVal, trx.CategoryID.String(), trx.CreatedByUserID.String(),
		trx.Title, trx.Date, trx.Type, trx.TotalAmount, trx.Scope, trx.IsTransfer, tVal, pVal, dVal, trx.CreatedAt, trx.UpdatedAt,
	}
}

var txSelectCols = []string{
	"id", "group_id", "category_id", "created_by_user_id",
	"title", "date", "type", "total_amount", "scope", "is_transfer", "transfer_id", "private_to_user_id", "description", "created_at", "updated_at",
}

func (c *transferConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if strings.Contains(query, `UPDATE "transactions"`) {
		cols := parseUpdateSetCols(query)
		if len(args) > len(cols) {
			idStr, _ := args[len(cols)].Value.(string)
			id, err := uuid.Parse(idStr)
			if err == nil {
				txMap := c.activeTxs()
				if trx, ok := txMap[id]; ok {
					for i, col := range cols {
						v := args[i].Value
						switch col {
						case "group_id":
							if s, ok := v.(string); ok && s != "" {
								g := uuid.MustParse(s)
								trx.GroupID = &g
							} else {
								trx.GroupID = nil
							}
						case "category_id":
							if s, ok := v.(string); ok && s != "" {
								trx.CategoryID = uuid.MustParse(s)
							}
						case "title":
							trx.Title, _ = v.(string)
						case "date":
							if dt, ok := v.(time.Time); ok {
								trx.Date = dt
							}
						case "type":
							trx.Type, _ = v.(string)
						case "total_amount":
							trx.TotalAmount, _ = v.(float64)
						case "scope":
							trx.Scope, _ = v.(string)
						case "is_transfer":
							trx.IsTransfer, _ = v.(bool)
						case "transfer_id":
							if s, ok := v.(string); ok && s != "" {
								tid := uuid.MustParse(s)
								trx.TransferID = &tid
							} else {
								trx.TransferID = nil
							}
						case "description":
							if s, ok := v.(string); ok {
								cp := s
								trx.Description = &cp
							} else {
								trx.Description = nil
							}
						case "updated_at":
							if dt, ok := v.(time.Time); ok {
								trx.UpdatedAt = dt
							}
						}
					}
					txMap[id] = trx
				}
			}
		}
		return transferOKResult(1), nil
	}

	if strings.Contains(query, `UPDATE "transaction_lines"`) {
		cols := parseUpdateSetCols(query)
		if len(args) > len(cols) {
			idStr, _ := args[len(cols)].Value.(string)
			lineID, err := uuid.Parse(idStr)
			if err == nil {
				lines := c.activeLines()
				for idx := range lines {
					if lines[idx].ID != lineID {
						continue
					}
					for i, col := range cols {
						v := args[i].Value
						switch col {
						case "account_id":
							if s, ok := v.(string); ok && s != "" {
								lines[idx].AccountID = uuid.MustParse(s)
							}
						case "debit":
							lines[idx].Debit, _ = v.(float64)
						case "credit":
							lines[idx].Credit, _ = v.(float64)
						case "note":
							if s, ok := v.(string); ok {
								cp := s
								lines[idx].Note = &cp
							} else {
								lines[idx].Note = nil
							}
						}
					}
				}
			}
		}
		return transferOKResult(1), nil
	}

	if strings.Contains(query, `DELETE FROM "transactions"`) && len(args) >= 1 {
		idStr, _ := args[0].Value.(string)
		id, err := uuid.Parse(idStr)
		if err == nil {
			delete(c.activeTxs(), id)
			var remaining []transactionlines.TransactionLine
			for _, ln := range c.activeLines() {
				if ln.TransactionID != id {
					remaining = append(remaining, ln)
				}
			}
			if c.inTx {
				c.txLines = remaining
			} else {
				c.db.lines = remaining
			}
		}
		return transferOKResult(1), nil
	}

	return transferOKResult(1), nil
}

func (c *transferConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if strings.Contains(query, `INSERT INTO "transactions"`) {
		id := uuid.New()
		trx := Transactions{ID: id}
		cols := parseInsertCols(query)
		for i, col := range cols {
			if i >= len(args) {
				break
			}
			v := args[i].Value
			switch col {
			case "id":
				if s, ok := v.(string); ok && s != "" {
					id = uuid.MustParse(s)
					trx.ID = id
				}
			case "group_id":
				if s, ok := v.(string); ok && s != "" {
					g := uuid.MustParse(s)
					trx.GroupID = &g
				}
			case "category_id":
				if s, ok := v.(string); ok && s != "" {
					trx.CategoryID = uuid.MustParse(s)
				}
			case "created_by_user_id":
				if s, ok := v.(string); ok && s != "" {
					trx.CreatedByUserID = uuid.MustParse(s)
				}
			case "title":
				trx.Title, _ = v.(string)
			case "date":
				trx.Date, _ = v.(time.Time)
			case "type":
				trx.Type, _ = v.(string)
			case "total_amount":
				trx.TotalAmount, _ = v.(float64)
			case "scope":
				trx.Scope, _ = v.(string)
			case "is_transfer":
				trx.IsTransfer, _ = v.(bool)
			case "transfer_id":
				if s, ok := v.(string); ok && s != "" {
					tid := uuid.MustParse(s)
					trx.TransferID = &tid
				}
			case "private_to_user_id":
				if s, ok := v.(string); ok && s != "" {
					p := uuid.MustParse(s)
					trx.PrivateToUserID = &p
				}
			case "description":
				if s, ok := v.(string); ok {
					descVal := s
					trx.Description = &descVal
				}
			case "created_at":
				trx.CreatedAt, _ = v.(time.Time)
			case "updated_at":
				trx.UpdatedAt, _ = v.(time.Time)
			}
		}
		c.activeTxs()[id] = trx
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

	if strings.Contains(query, `count(*)`) && strings.Contains(query, `FROM "groups"`) {
		return &transferRows{cols: []string{"count"}, data: [][]driver.Value{{int64(1)}}}, nil
	}

	if strings.Contains(query, `count(*)`) && strings.Contains(query, `FROM "categories"`) && len(args) >= 1 {
		idStr, _ := args[0].Value.(string)
		id, err := uuid.Parse(idStr)
		sourceCats := c.txCategories
		if !c.inTx {
			sourceCats = c.db.categories
		}
		var cnt int64
		if err == nil {
			if _, ok := sourceCats[id]; ok {
				cnt = 1
			}
		}
		return &transferRows{cols: []string{"count"}, data: [][]driver.Value{{cnt}}}, nil
	}

	if strings.Contains(query, `FROM "accounts"`) && len(args) >= 1 {
		var rows [][]driver.Value
		for _, arg := range args {
			idStr, ok := arg.Value.(string)
			if !ok {
				continue
			}
			id, err := uuid.Parse(idStr)
			if err != nil {
				continue
			}
			acc, ok := c.db.accounts[id]
			if !ok {
				continue
			}
			var groupVal driver.Value
			if acc.GroupID != nil {
				groupVal = acc.GroupID.String()
			}
			var numVal driver.Value
			if acc.Number != nil {
				numVal = *acc.Number
			}
			rows = append(rows, []driver.Value{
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
			})
		}
		return &transferRows{
			cols: []string{"id", "owner_user_id", "group_id", "name", "type", "number", "first_balance", "currency", "scope", "is_shared", "is_active"},
			data: rows,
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
		txMap := c.activeTxs()
		// 1. Lookup by transfer_id
		if strings.Contains(query, `transfer_id =`) && len(args) >= 4 {
			tidStr, _ := args[0].Value.(string)
			excludeIDStr, _ := args[1].Value.(string)
			isTransfer, _ := args[2].Value.(bool)
			txType, _ := args[3].Value.(string)
			tid, err1 := uuid.Parse(tidStr)
			excludeID, err2 := uuid.Parse(excludeIDStr)
			if err1 == nil && err2 == nil {
				var rows [][]driver.Value
				for _, trx := range txMap {
					if trx.TransferID != nil && *trx.TransferID == tid && trx.ID != excludeID && trx.IsTransfer == isTransfer && trx.Type == txType {
						rows = append(rows, c.txRowValues(trx))
					}
				}
				return &transferRows{cols: txSelectCols, data: rows}, nil
			}
			return &transferRows{cols: txSelectCols}, nil
		}

		// 2. Fallback lookup for legacy transfers (transfer_id IS NULL)
		if strings.Contains(query, `transfer_id IS NULL`) && len(args) >= 8 {
			isTransfer, _ := args[0].Value.(bool)
			excludeID := uuid.MustParse(args[1].Value.(string))
			txType, _ := args[2].Value.(string)
			creatorID := uuid.MustParse(args[3].Value.(string))
			dateMin, _ := args[4].Value.(time.Time)
			dateMax, _ := args[5].Value.(time.Time)
			createdMin, _ := args[6].Value.(time.Time)
			createdMax, _ := args[7].Value.(time.Time)
			var rows [][]driver.Value
			for _, trx := range txMap {
				if trx.IsTransfer == isTransfer &&
					trx.TransferID == nil &&
					trx.ID != excludeID &&
					trx.Type == txType &&
					trx.CreatedByUserID == creatorID &&
					!trx.Date.Before(dateMin) && !trx.Date.After(dateMax) &&
					!trx.CreatedAt.Before(createdMin) && !trx.CreatedAt.After(createdMax) {
					rows = append(rows, c.txRowValues(trx))
				}
			}
			return &transferRows{cols: txSelectCols, data: rows}, nil
		}

		// 3. Lookup by primary ID
		idStr, _ := args[0].Value.(string)
		id, err := uuid.Parse(idStr)
		if err == nil {
			if trx, ok := txMap[id]; ok {
				return &transferRows{
					cols: txSelectCols,
					data: [][]driver.Value{c.txRowValues(trx)},
				}, nil
			}
		}
		return &transferRows{cols: txSelectCols}, nil
	}

	if strings.Contains(query, `FROM "transaction_lines"`) && len(args) >= 1 {
		txID, err := uuid.Parse(args[0].Value.(string))
		if err == nil {
			var rows [][]driver.Value
			for _, ln := range c.activeLines() {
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

func TestTransferEditSyncAndDelete(t *testing.T) {
	userID := uuid.New()
	adminID := uuid.New()
	groupA := uuid.New()
	groupB := uuid.New()

	personalBCA := accounts.Account{ID: uuid.New(), OwnerUserID: userID, Name: "BCA Pribadi", Type: "bank", Currency: "IDR", Scope: "personal", IsActive: true, FirstBalance: 1000000}
	personalCash := accounts.Account{ID: uuid.New(), OwnerUserID: userID, Name: "Dompet Pribadi", Type: "cash", Currency: "IDR", Scope: "personal", IsActive: true, FirstBalance: 100000}
	groupASavings := accounts.Account{ID: uuid.New(), OwnerUserID: adminID, GroupID: &groupA, Name: "Kas Grup A", Type: "bank", Currency: "IDR", Scope: "group", IsShared: true, IsActive: true, FirstBalance: 2000000}
	groupBChecking := accounts.Account{ID: uuid.New(), OwnerUserID: adminID, GroupID: &groupB, Name: "Kas Grup B", Type: "bank", Currency: "IDR", Scope: "group", IsShared: true, IsActive: true, FirstBalance: 500000}

	transferCat := categories.Category{ID: uuid.New(), Name: "Transfer", Type: "expense", Icon: "ArrowRightLeft"}

	setup := func() (*transferMemDB, Service) {
		db := newTransferMemDB()
		for _, a := range []accounts.Account{personalBCA, personalCash, groupASavings, groupBChecking} {
			db.accounts[a.ID] = a
		}
		db.members = []groupmembers.GroupMember{
			{ID: uuid.New(), GroupID: groupA, UserID: userID, Role: "member", IsActive: true},
			{ID: uuid.New(), GroupID: groupA, UserID: adminID, Role: "admin", IsActive: true},
			{ID: uuid.New(), GroupID: groupB, UserID: userID, Role: "member", IsActive: true},
		}
		db.categories[transferCat.ID] = transferCat
		gdb := db.openGormDB(t)
		svc := NewService(NewRepository(gdb), gdb, nil, categories.NewRepository(gdb))
		return db, svc
	}

	t.Run("group to personal transfer: Update on Transfer Out syncs Transfer In", func(t *testing.T) {
		db, svc := setup()
		created, err := svc.CreateTransfer(userID, TransferRequest{
			FromAccountID: groupASavings.ID,
			ToAccountID:   personalBCA.ID,
			CategoryID:    uuidPtr(transferCat.ID),
			Title:         "Reimburse Belanja",
			TotalAmount:   200000,
			Description:   strPtr("Belanja bulanan"),
		})
		if err != nil {
			t.Fatalf("CreateTransfer failed: %v", err)
		}
		if created.ExpenseTransaction.TransferID == nil || created.IncomeTransaction.TransferID == nil ||
			*created.ExpenseTransaction.TransferID != *created.IncomeTransaction.TransferID {
			t.Fatalf("expected matching transfer_id on both legs, got out=%v in=%v", created.ExpenseTransaction.TransferID, created.IncomeTransaction.TransferID)
		}

		// User edits the Transfer Out (group leg) via generic Update endpoint
		updatedOut, err := svc.Update(userID, created.ExpenseTransaction.ID, TransactionRequest{
			GroupID:     &groupA,
			CategoryID:  transferCat.ID,
			AccountID:   groupASavings.ID,
			Title:       "Reimburse Belanja Dapur (Transfer Out)",
			Type:        "expense",
			TotalAmount: 350000,
			Scope:       "group",
			Description: strPtr("Belanja dapur + gas (Transfer ke BCA Pribadi)"),
		})
		if err != nil {
			t.Fatalf("Update transfer out failed: %v", err)
		}
		if updatedOut.TotalAmount != 350000 || updatedOut.Title != "Reimburse Belanja Dapur (Transfer Out)" {
			t.Fatalf("unexpected updated out leg: %+v", updatedOut)
		}

		// Verify Transfer In (personal leg) was ALSO updated!
		inLeg := db.txs[created.IncomeTransaction.ID]
		if inLeg.TotalAmount != 350000 {
			t.Fatalf("expected Transfer In amount=350000, got %.2f", inLeg.TotalAmount)
		}
		if inLeg.Title != "Reimburse Belanja Dapur (Transfer In)" {
			t.Fatalf("expected Transfer In title synced, got %q", inLeg.Title)
		}
		if inLeg.Description == nil || *inLeg.Description != "Belanja dapur + gas (Transfer dari Kas Grup A)" {
			t.Fatalf("expected Transfer In description synced, got %v", inLeg.Description)
		}
		if db.accountBalanceDelta(groupASavings.ID) != -350000 || db.accountBalanceDelta(personalBCA.ID) != 350000 {
			t.Fatalf("expected balanced deltas -350000/+350000, got group=%.2f personal=%.2f",
				db.accountBalanceDelta(groupASavings.ID), db.accountBalanceDelta(personalBCA.ID))
		}
	})

	t.Run("group to personal transfer: Update on Transfer In syncs Transfer Out", func(t *testing.T) {
		db, svc := setup()
		created, err := svc.CreateTransfer(userID, TransferRequest{
			FromAccountID: groupASavings.ID,
			ToAccountID:   personalBCA.ID,
			CategoryID:    uuidPtr(transferCat.ID),
			Title:         "Tarik Dana",
			TotalAmount:   100000,
		})
		if err != nil {
			t.Fatalf("CreateTransfer failed: %v", err)
		}

		_, err = svc.Update(userID, created.IncomeTransaction.ID, TransactionRequest{
			CategoryID:  transferCat.ID,
			AccountID:   personalCash.ID,
			Title:       "Tarik Tunai",
			Type:        "income",
			TotalAmount: 175000,
			Scope:       "personal",
			Description: strPtr("Buat ongkos"),
		})
		if err != nil {
			t.Fatalf("Update transfer in failed: %v", err)
		}

		outLeg := db.txs[created.ExpenseTransaction.ID]
		if outLeg.TotalAmount != 175000 || outLeg.Title != "Tarik Tunai (Transfer Out)" {
			t.Fatalf("expected Transfer Out synced, got amount=%.2f title=%q", outLeg.TotalAmount, outLeg.Title)
		}
		if outLeg.Description == nil || *outLeg.Description != "Buat ongkos (Transfer ke Dompet Pribadi)" {
			t.Fatalf("expected Transfer Out description updated with new to-account name, got %v", outLeg.Description)
		}
		if db.accountBalanceDelta(groupASavings.ID) != -175000 || db.accountBalanceDelta(personalBCA.ID) != 0 || db.accountBalanceDelta(personalCash.ID) != 175000 {
			t.Fatalf("unexpected deltas: group=%.2f bca=%.2f cash=%.2f",
				db.accountBalanceDelta(groupASavings.ID), db.accountBalanceDelta(personalBCA.ID), db.accountBalanceDelta(personalCash.ID))
		}
	})

	t.Run("UpdateTransfer updates both legs including accounts, scope, date, and amount", func(t *testing.T) {
		db, svc := setup()
		created, err := svc.CreateTransfer(userID, TransferRequest{
			FromAccountID: groupASavings.ID,
			ToAccountID:   personalBCA.ID,
			CategoryID:    uuidPtr(transferCat.ID),
			Title:         "Transfer Awal",
			TotalAmount:   250000,
		})
		if err != nil {
			t.Fatalf("CreateTransfer failed: %v", err)
		}

		newDate := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
		res, err := svc.UpdateTransfer(userID, created.ExpenseTransaction.ID, TransferRequest{
			FromAccountID: groupBChecking.ID,
			ToAccountID:   personalCash.ID,
			Title:         "Transfer Revisi",
			TotalAmount:   400000,
			Description:   strPtr("Catatan baru"),
			Date:          &newDate,
		})
		if err != nil {
			t.Fatalf("UpdateTransfer failed: %v", err)
		}

		if res.ExpenseTransaction.Scope != "group" || res.ExpenseTransaction.GroupID == nil || *res.ExpenseTransaction.GroupID != groupB {
			t.Fatalf("expected expense leg moved to group B, got scope=%s group=%v", res.ExpenseTransaction.Scope, res.ExpenseTransaction.GroupID)
		}
		if res.IncomeTransaction.Scope != "personal" || res.IncomeTransaction.GroupID != nil {
			t.Fatalf("expected income leg personal, got scope=%s group=%v", res.IncomeTransaction.Scope, res.IncomeTransaction.GroupID)
		}
		if res.ExpenseTransaction.TotalAmount != 400000 || res.IncomeTransaction.TotalAmount != 400000 {
			t.Fatalf("expected both legs amount=400000, got out=%.2f in=%.2f", res.ExpenseTransaction.TotalAmount, res.IncomeTransaction.TotalAmount)
		}
		if !res.ExpenseTransaction.Date.Equal(newDate) || !res.IncomeTransaction.Date.Equal(newDate) {
			t.Fatalf("expected both dates updated to %v, got out=%v in=%v", newDate, res.ExpenseTransaction.Date, res.IncomeTransaction.Date)
		}
		if db.accountBalanceDelta(groupASavings.ID) != 0 || db.accountBalanceDelta(personalBCA.ID) != 0 ||
			db.accountBalanceDelta(groupBChecking.ID) != -400000 || db.accountBalanceDelta(personalCash.ID) != 400000 {
			t.Fatalf("unexpected account deltas after UpdateTransfer")
		}
	})

	t.Run("legacy transfer without transfer_id still syncs and backfills transfer_id", func(t *testing.T) {
		db, svc := setup()
		now := time.Now().Truncate(time.Second)
		outID := uuid.New()
		inID := uuid.New()
		db.txs[outID] = Transactions{
			ID: outID, GroupID: &groupA, CategoryID: transferCat.ID, CreatedByUserID: userID,
			Title: "Legacy TF (Transfer Out)", Date: now, Type: "expense", TotalAmount: 120000,
			Scope: "group", IsTransfer: true, TransferID: nil, Description: strPtr("Transfer ke BCA Pribadi"),
			CreatedAt: now, UpdatedAt: now,
		}
		db.txs[inID] = Transactions{
			ID: inID, GroupID: nil, CategoryID: transferCat.ID, CreatedByUserID: userID,
			Title: "Legacy TF (Transfer In)", Date: now, Type: "income", TotalAmount: 120000,
			Scope: "personal", IsTransfer: true, TransferID: nil, Description: strPtr("Transfer dari Kas Grup A"),
			CreatedAt: now.Add(50 * time.Millisecond), UpdatedAt: now,
		}
		db.lines = append(db.lines,
			transactionlines.TransactionLine{ID: uuid.New(), TransactionID: outID, AccountID: groupASavings.ID, Debit: 120000},
			transactionlines.TransactionLine{ID: uuid.New(), TransactionID: inID, AccountID: personalBCA.ID, Credit: 120000},
		)

		// GetTransferByTransactionID works for legacy pair
		pair, err := svc.GetTransferByTransactionID(userID, outID)
		if err != nil {
			t.Fatalf("GetTransferByTransactionID failed on legacy pair: %v", err)
		}
		if pair.IncomeTransaction.ID != inID || pair.ExpenseTransaction.ID != outID {
			t.Fatalf("unexpected legacy pair: %+v", pair)
		}

		// Update on outID syncs inID and stamps shared transfer_id
		_, err = svc.Update(userID, outID, TransactionRequest{
			GroupID:     &groupA,
			CategoryID:  transferCat.ID,
			AccountID:   groupASavings.ID,
			Title:       "Legacy TF Updated",
			Type:        "expense",
			TotalAmount: 180000,
			Scope:       "group",
		})
		if err != nil {
			t.Fatalf("Update legacy transfer failed: %v", err)
		}
		if db.txs[inID].TotalAmount != 180000 {
			t.Fatalf("expected legacy Transfer In synced to 180000, got %.2f", db.txs[inID].TotalAmount)
		}
		if db.txs[outID].TransferID == nil || db.txs[inID].TransferID == nil || *db.txs[outID].TransferID != *db.txs[inID].TransferID {
			t.Fatalf("expected legacy pair to receive matching transfer_id")
		}
	})

	t.Run("Delete transfer deletes both Transfer Out and Transfer In", func(t *testing.T) {
		db, svc := setup()
		created, err := svc.CreateTransfer(userID, TransferRequest{
			FromAccountID: groupASavings.ID,
			ToAccountID:   personalBCA.ID,
			CategoryID:    uuidPtr(transferCat.ID),
			Title:         "Akan Dihapus",
			TotalAmount:   90000,
		})
		if err != nil {
			t.Fatalf("CreateTransfer failed: %v", err)
		}

		if err := svc.Delete(userID, created.ExpenseTransaction.ID); err != nil {
			t.Fatalf("Delete transfer failed: %v", err)
		}
		if len(db.txs) != 0 || len(db.lines) != 0 {
			t.Fatalf("expected both transfer legs and lines deleted, got txs=%d lines=%d", len(db.txs), len(db.lines))
		}
	})

	t.Run("authorization and validation guards for transfer edit/delete", func(t *testing.T) {
		_, svc := setup()
		created, err := svc.CreateTransfer(userID, TransferRequest{
			FromAccountID: groupASavings.ID,
			ToAccountID:   personalBCA.ID,
			CategoryID:    uuidPtr(transferCat.ID),
			Title:         "Transfer Member",
			TotalAmount:   50000,
		})
		if err != nil {
			t.Fatalf("CreateTransfer failed: %v", err)
		}

		// Group admin cannot edit/view/delete another member's group-to-personal transfer because personal leg is private
		if _, err := svc.GetTransferByTransactionID(adminID, created.ExpenseTransaction.ID); !errors.Is(err, common.ErrForbidden) {
			t.Fatalf("expected ErrForbidden for admin GetTransfer on member's group->personal transfer, got %v", err)
		}
		if _, err := svc.Update(adminID, created.ExpenseTransaction.ID, TransactionRequest{
			GroupID:     &groupA,
			CategoryID:  transferCat.ID,
			AccountID:   groupASavings.ID,
			Title:       "Hacked",
			Type:        "expense",
			TotalAmount: 999999,
			Scope:       "group",
		}); !errors.Is(err, common.ErrForbidden) {
			t.Fatalf("expected ErrForbidden for admin Update on member's group->personal transfer, got %v", err)
		}
		if err := svc.Delete(adminID, created.ExpenseTransaction.ID); !errors.Is(err, common.ErrForbidden) {
			t.Fatalf("expected ErrForbidden for admin Delete on member's group->personal transfer, got %v", err)
		}

		// Creator cannot change transfer type from expense to income via Update
		if _, err := svc.Update(userID, created.ExpenseTransaction.ID, TransactionRequest{
			GroupID:     &groupA,
			CategoryID:  transferCat.ID,
			AccountID:   groupASavings.ID,
			Title:       "Ubah Tipe",
			Type:        "income",
			TotalAmount: 50000,
			Scope:       "group",
		}); err == nil {
			t.Fatalf("expected error when changing transfer transaction type")
		}
	})
}
