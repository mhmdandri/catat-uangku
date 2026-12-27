package categories

import (
	"catatan-keuangan/modules/common"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type catSQLRecord struct {
	query string
	args  []driver.NamedValue
}

type catTestState struct {
	isMember    bool
	role        string
	category    *Category
	txCount     int64
	groupExists bool
	deleted     bool
	created     *Category
}

type catRecordingConnector struct {
	records *[]catSQLRecord
	state   *catTestState
}

func (c *catRecordingConnector) Connect(context.Context) (driver.Conn, error) {
	return &catRecordingConn{records: c.records, state: c.state}, nil
}
func (c *catRecordingConnector) Driver() driver.Driver { return nil }

type catRecordingConn struct {
	records *[]catSQLRecord
	state   *catTestState
}

func (c *catRecordingConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unsupported") }
func (c *catRecordingConn) Close() error                        { return nil }
func (c *catRecordingConn) Begin() (driver.Tx, error)           { return &catNoopTx{}, nil }
func (c *catRecordingConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return &catNoopTx{}, nil
}

type catNoopTx struct{}

func (t *catNoopTx) Commit() error   { return nil }
func (t *catNoopTx) Rollback() error { return nil }

func (c *catRecordingConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	*c.records = append(*c.records, catSQLRecord{query: query, args: append([]driver.NamedValue(nil), args...)})
	lower := strings.ToLower(query)
	if strings.Contains(lower, `delete from "categories"`) {
		c.state.deleted = true
		return catResult(1), nil
	}
	return catResult(1), nil
}

func (c *catRecordingConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	*c.records = append(*c.records, catSQLRecord{query: query, args: append([]driver.NamedValue(nil), args...)})
	lower := strings.ToLower(query)

	if strings.Contains(lower, "group_members") && strings.Contains(lower, "role") {
		if c.state.isMember {
			role := c.state.role
			if role == "" {
				role = "member"
			}
			return &catSingleValueRows{col: "role", val: role}, nil
		}
		return &catEmptyRows{}, nil
	}

	if strings.Contains(lower, `insert into "categories"`) {
		return &catSingleValueRows{col: "id", val: uuid.NewString()}, nil
	}

	if strings.Contains(lower, `count(*)`) && strings.Contains(lower, `"groups"`) {
		var count int64
		if c.state.groupExists {
			count = 1
		}
		return &catSingleValueRows{col: "count", val: count}, nil
	}

	if strings.Contains(lower, `count(*)`) && strings.Contains(lower, `"transactions"`) {
		return &catSingleValueRows{col: "count", val: c.state.txCount}, nil
	}

	if strings.Contains(lower, `from "categories"`) && strings.Contains(lower, "where id =") {
		if c.state.category == nil {
			return &catEmptyRows{}, nil
		}
		return &catCategoryRows{cat: *c.state.category}, nil
	}

	return &catEmptyRows{}, nil
}

type catResult int64

func (r catResult) LastInsertId() (int64, error) { return 0, nil }
func (r catResult) RowsAffected() (int64, error) { return int64(r), nil }

type catSingleValueRows struct {
	col  string
	val  any
	done bool
}

func (r *catSingleValueRows) Columns() []string { return []string{r.col} }
func (r *catSingleValueRows) Close() error      { return nil }
func (r *catSingleValueRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	dest[0] = r.val
	return nil
}

type catCategoryRows struct {
	cat  Category
	done bool
}

func (r *catCategoryRows) Columns() []string {
	return []string{"id", "group_id", "owner_user_id", "name", "type", "color", "icon"}
}
func (r *catCategoryRows) Close() error { return nil }
func (r *catCategoryRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	dest[0] = r.cat.ID.String()
	if r.cat.GroupID != nil {
		dest[1] = r.cat.GroupID.String()
	} else {
		dest[1] = nil
	}
	if r.cat.OwnerUserID != nil {
		dest[2] = r.cat.OwnerUserID.String()
	} else {
		dest[2] = nil
	}
	dest[3] = r.cat.Name
	dest[4] = r.cat.Type
	if r.cat.Color != nil {
		dest[5] = *r.cat.Color
	} else {
		dest[5] = nil
	}
	dest[6] = r.cat.Icon
	return nil
}

type catEmptyRows struct{}

func (r *catEmptyRows) Columns() []string              { return []string{"id"} }
func (r *catEmptyRows) Close() error                   { return nil }
func (r *catEmptyRows) Next(dest []driver.Value) error { return io.EOF }

func openTestCategoryDBWithState(t *testing.T, records *[]catSQLRecord, state *catTestState) *gorm.DB {
	t.Helper()
	sqlDB := sql.OpenDB(&catRecordingConnector{records: records, state: state})
	t.Cleanup(func() { _ = sqlDB.Close() })

	gdb, err := gorm.Open(postgres.New(postgres.Config{
		Conn: sqlDB,
	}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("gorm.Open failed: %v", err)
	}
	return gdb
}

func openTestCategoryDB(t *testing.T, records *[]catSQLRecord, isMember bool) *gorm.DB {
	return openTestCategoryDBWithState(t, records, &catTestState{isMember: isMember, role: "member"})
}

func TestGetAllCategoriesForGroupExcludesPersonalAndChecksMembership(t *testing.T) {
	userID := uuid.New()
	groupID := uuid.New()

	var nonMemberRecords []catSQLRecord
	nonMemberDB := openTestCategoryDB(t, &nonMemberRecords, false)
	nonMemberSvc := NewService(NewRepository(nonMemberDB), nonMemberDB)
	if _, err := nonMemberSvc.GetAllCategories(userID, &groupID); !errors.Is(err, common.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for non-member, got %v", err)
	}

	var memberRecords []catSQLRecord
	memberDB := openTestCategoryDB(t, &memberRecords, true)
	memberSvc := NewService(NewRepository(memberDB), memberDB)
	if _, err := memberSvc.GetAllCategories(userID, &groupID); err != nil {
		t.Fatalf("expected member query to succeed, got %v", err)
	}

	var catQuery *catSQLRecord
	for i := range memberRecords {
		if strings.Contains(strings.ToLower(memberRecords[i].query), `from "categories"`) {
			catQuery = &memberRecords[i]
			break
		}
	}
	if catQuery == nil {
		t.Fatalf("expected categories SELECT query, got %v", memberRecords)
	}
	if !strings.Contains(catQuery.query, "categories.group_id = $1 OR (categories.group_id IS NULL AND categories.owner_user_id IS NULL)") {
		t.Fatalf("expected group + global default filter without personal categories, got: %s", catQuery.query)
	}
	if strings.Contains(catQuery.query, "categories.owner_user_id =") {
		t.Fatalf("group query must not include personal categories owned by user: %s", catQuery.query)
	}
	if !strings.Contains(catQuery.query, "CASE WHEN categories.group_id IS NOT NULL THEN 0 ELSE 1 END ASC") {
		t.Fatalf("expected group-first ordering in query: %s", catQuery.query)
	}
}

func TestGetAllCategoriesWithoutGroupIncludesOwnGroupCategoriesOnly(t *testing.T) {
	userID := uuid.New()
	var records []catSQLRecord
	gdb := openTestCategoryDB(t, &records, true)
	svc := NewService(NewRepository(gdb), gdb)

	if _, err := svc.GetAllCategories(userID, nil); err != nil {
		t.Fatalf("GetAllCategories failed: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("expected 1 query, got %d", len(records))
	}
	q := records[0].query
	if !strings.Contains(q, "(categories.group_id IS NULL AND categories.owner_user_id = $1)") {
		t.Fatalf("expected strict personal owner filter, got: %s", q)
	}
	if !strings.Contains(q, "(categories.group_id IS NOT NULL AND categories.owner_user_id = $2 AND EXISTS (SELECT 1 FROM group_members gm WHERE gm.group_id = categories.group_id AND gm.user_id = $3 AND gm.is_active = true))") {
		t.Fatalf("expected creator-scoped group category filter with active membership check, got: %s", q)
	}
	if !strings.Contains(q, "CASE WHEN categories.group_id IS NULL AND categories.owner_user_id IS NOT NULL THEN 0") {
		t.Fatalf("expected personal-first ordering, got: %s", q)
	}
}

func TestCreateSetsOwnerUserIDForPersonalAndGroup(t *testing.T) {
	userID := uuid.New()
	groupID := uuid.New()

	t.Run("personal category", func(t *testing.T) {
		var records []catSQLRecord
		state := &catTestState{isMember: true, groupExists: true}
		gdb := openTestCategoryDBWithState(t, &records, state)
		svc := NewService(NewRepository(gdb), gdb)

		cat, err := svc.Create(userID, CategoryRequest{
			Name: "Kopi",
			Type: "expense",
			Icon: "Coffee",
		})
		if err != nil {
			t.Fatalf("Create personal failed: %v", err)
		}
		if cat.GroupID != nil {
			t.Fatalf("expected nil GroupID, got %v", cat.GroupID)
		}
		if cat.OwnerUserID == nil || *cat.OwnerUserID != userID {
			t.Fatalf("expected OwnerUserID %s, got %v", userID, cat.OwnerUserID)
		}
	})

	t.Run("group category records creator", func(t *testing.T) {
		var records []catSQLRecord
		state := &catTestState{isMember: true, role: "member", groupExists: true}
		gdb := openTestCategoryDBWithState(t, &records, state)
		svc := NewService(NewRepository(gdb), gdb)

		cat, err := svc.Create(userID, CategoryRequest{
			GroupID: &groupID,
			Name:    "Iuran",
			Type:    "expense",
			Icon:    "Users",
		})
		if err != nil {
			t.Fatalf("Create group failed: %v", err)
		}
		if cat.GroupID == nil || *cat.GroupID != groupID {
			t.Fatalf("expected GroupID %s, got %v", groupID, cat.GroupID)
		}
		if cat.OwnerUserID == nil || *cat.OwnerUserID != userID {
			t.Fatalf("expected creator OwnerUserID %s, got %v", userID, cat.OwnerUserID)
		}
	})
}

func TestDeleteCategoryAuthorizationAndUsageChecks(t *testing.T) {
	creatorID := uuid.New()
	otherUserID := uuid.New()
	groupID := uuid.New()
	otherGroupID := uuid.New()

	t.Run("cannot delete global default category", func(t *testing.T) {
		cat := Category{ID: uuid.New(), Name: "Makan", Type: "expense", Icon: "Utensils"}
		var records []catSQLRecord
		state := &catTestState{category: &cat}
		svc := NewService(NewRepository(openTestCategoryDBWithState(t, &records, state)), openTestCategoryDBWithState(t, &records, state))

		if _, err := svc.Delete(creatorID, cat.ID, nil); !errors.Is(err, ErrDefaultCategory) {
			t.Fatalf("expected ErrDefaultCategory, got %v", err)
		}
		if state.deleted {
			t.Fatal("default category should not be deleted")
		}
	})

	t.Run("personal category owner can delete without transactions", func(t *testing.T) {
		cat := Category{ID: uuid.New(), OwnerUserID: &creatorID, Name: "Kopi", Type: "expense", Icon: "Coffee"}
		var records []catSQLRecord
		state := &catTestState{category: &cat}
		gdb := openTestCategoryDBWithState(t, &records, state)
		svc := NewService(NewRepository(gdb), gdb)

		if _, err := svc.Delete(creatorID, cat.ID, nil); err != nil {
			t.Fatalf("expected delete to succeed, got %v", err)
		}
		if !state.deleted {
			t.Fatal("expected category delete query to execute")
		}
	})

	t.Run("personal category cannot be deleted by another user", func(t *testing.T) {
		cat := Category{ID: uuid.New(), OwnerUserID: &creatorID, Name: "Kopi", Type: "expense", Icon: "Coffee"}
		var records []catSQLRecord
		state := &catTestState{category: &cat}
		gdb := openTestCategoryDBWithState(t, &records, state)
		svc := NewService(NewRepository(gdb), gdb)

		if _, err := svc.Delete(otherUserID, cat.ID, nil); !errors.Is(err, common.ErrForbidden) {
			t.Fatalf("expected ErrForbidden, got %v", err)
		}
		if state.deleted {
			t.Fatal("category should not be deleted by non-owner")
		}
	})

	t.Run("personal category rejected if group_id query provided", func(t *testing.T) {
		cat := Category{ID: uuid.New(), OwnerUserID: &creatorID, Name: "Kopi", Type: "expense", Icon: "Coffee"}
		var records []catSQLRecord
		state := &catTestState{category: &cat, isMember: true, role: "owner"}
		gdb := openTestCategoryDBWithState(t, &records, state)
		svc := NewService(NewRepository(gdb), gdb)

		if _, err := svc.Delete(creatorID, cat.ID, &groupID); !errors.Is(err, common.ErrForbidden) {
			t.Fatalf("expected ErrForbidden for mismatched group scope, got %v", err)
		}
	})

	t.Run("group category creator who is active member can delete", func(t *testing.T) {
		cat := Category{ID: uuid.New(), GroupID: &groupID, OwnerUserID: &creatorID, Name: "Iuran", Type: "expense", Icon: "Users"}
		var records []catSQLRecord
		state := &catTestState{category: &cat, isMember: true, role: "member"}
		gdb := openTestCategoryDBWithState(t, &records, state)
		svc := NewService(NewRepository(gdb), gdb)

		if _, err := svc.Delete(creatorID, cat.ID, &groupID); err != nil {
			t.Fatalf("expected creator member delete to succeed, got %v", err)
		}
		if !state.deleted {
			t.Fatal("expected group category delete query to execute")
		}
	})

	t.Run("group category cannot be deleted by another user even if group owner", func(t *testing.T) {
		cat := Category{ID: uuid.New(), GroupID: &groupID, OwnerUserID: &creatorID, Name: "Iuran", Type: "expense", Icon: "Users"}
		var records []catSQLRecord
		state := &catTestState{category: &cat, isMember: true, role: "owner"}
		gdb := openTestCategoryDBWithState(t, &records, state)
		svc := NewService(NewRepository(gdb), gdb)

		if _, err := svc.Delete(otherUserID, cat.ID, &groupID); !errors.Is(err, common.ErrForbidden) {
			t.Fatalf("expected ErrForbidden for non-creator, got %v", err)
		}
		if state.deleted {
			t.Fatal("group category should not be deleted by non-creator")
		}
	})

	t.Run("group category rejected for wrong group_id", func(t *testing.T) {
		cat := Category{ID: uuid.New(), GroupID: &groupID, OwnerUserID: &creatorID, Name: "Iuran", Type: "expense", Icon: "Users"}
		var records []catSQLRecord
		state := &catTestState{category: &cat, isMember: true, role: "member"}
		gdb := openTestCategoryDBWithState(t, &records, state)
		svc := NewService(NewRepository(gdb), gdb)

		if _, err := svc.Delete(creatorID, cat.ID, &otherGroupID); !errors.Is(err, common.ErrForbidden) {
			t.Fatalf("expected ErrForbidden for wrong group_id, got %v", err)
		}
	})

	t.Run("group category creator who is no longer member cannot delete", func(t *testing.T) {
		cat := Category{ID: uuid.New(), GroupID: &groupID, OwnerUserID: &creatorID, Name: "Iuran", Type: "expense", Icon: "Users"}
		var records []catSQLRecord
		state := &catTestState{category: &cat, isMember: false}
		gdb := openTestCategoryDBWithState(t, &records, state)
		svc := NewService(NewRepository(gdb), gdb)

		if _, err := svc.Delete(creatorID, cat.ID, &groupID); !errors.Is(err, common.ErrForbidden) {
			t.Fatalf("expected ErrForbidden for removed member, got %v", err)
		}
	})

	t.Run("legacy group category without owner_user_id allows admin only", func(t *testing.T) {
		cat := Category{ID: uuid.New(), GroupID: &groupID, OwnerUserID: nil, Name: "Legacy", Type: "expense", Icon: "Tag"}

		var memberRecords []catSQLRecord
		memberState := &catTestState{category: &cat, isMember: true, role: "member"}
		memberDB := openTestCategoryDBWithState(t, &memberRecords, memberState)
		memberSvc := NewService(NewRepository(memberDB), memberDB)
		if _, err := memberSvc.Delete(otherUserID, cat.ID, &groupID); !errors.Is(err, common.ErrForbidden) {
			t.Fatalf("expected ErrForbidden for member on legacy group category, got %v", err)
		}

		var adminRecords []catSQLRecord
		adminState := &catTestState{category: &cat, isMember: true, role: "admin"}
		adminDB := openTestCategoryDBWithState(t, &adminRecords, adminState)
		adminSvc := NewService(NewRepository(adminDB), adminDB)
		if _, err := adminSvc.Delete(otherUserID, cat.ID, &groupID); err != nil {
			t.Fatalf("expected admin delete on legacy group category to succeed, got %v", err)
		}
		if !adminState.deleted {
			t.Fatal("expected legacy group category delete query to execute")
		}
	})

	t.Run("cannot delete category used by transactions", func(t *testing.T) {
		cat := Category{ID: uuid.New(), OwnerUserID: &creatorID, Name: "Kopi", Type: "expense", Icon: "Coffee"}
		var records []catSQLRecord
		state := &catTestState{category: &cat, txCount: 2}
		gdb := openTestCategoryDBWithState(t, &records, state)
		svc := NewService(NewRepository(gdb), gdb)

		if _, err := svc.Delete(creatorID, cat.ID, nil); !errors.Is(err, ErrTransactionExists) {
			t.Fatalf("expected ErrTransactionExists, got %v", err)
		}
		if state.deleted {
			t.Fatal("category with transactions must not be deleted")
		}
	})
}
