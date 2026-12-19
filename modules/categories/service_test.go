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

type catRecordingConnector struct {
	records  *[]catSQLRecord
	isMember bool
}

func (c *catRecordingConnector) Connect(context.Context) (driver.Conn, error) {
	return &catRecordingConn{records: c.records, isMember: c.isMember}, nil
}
func (c *catRecordingConnector) Driver() driver.Driver { return nil }

type catRecordingConn struct {
	records  *[]catSQLRecord
	isMember bool
}

func (c *catRecordingConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unsupported") }
func (c *catRecordingConn) Close() error                        { return nil }
func (c *catRecordingConn) Begin() (driver.Tx, error)           { return nil, errors.New("unsupported") }

func (c *catRecordingConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	*c.records = append(*c.records, catSQLRecord{query: query, args: append([]driver.NamedValue(nil), args...)})
	lower := strings.ToLower(query)
	if strings.Contains(lower, "group_members") && strings.Contains(lower, "role") {
		if c.isMember {
			return &catRoleRows{role: "member"}, nil
		}
		return &catEmptyRows{}, nil
	}
	return &catEmptyRows{}, nil
}

type catRoleRows struct {
	role string
	done bool
}

func (r *catRoleRows) Columns() []string { return []string{"role"} }
func (r *catRoleRows) Close() error      { return nil }
func (r *catRoleRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	dest[0] = r.role
	return nil
}

type catEmptyRows struct{}

func (r *catEmptyRows) Columns() []string              { return []string{"id"} }
func (r *catEmptyRows) Close() error                   { return nil }
func (r *catEmptyRows) Next(dest []driver.Value) error { return io.EOF }

func openTestCategoryDB(t *testing.T, records *[]catSQLRecord, isMember bool) *gorm.DB {
	t.Helper()
	sqlDB := sql.OpenDB(&catRecordingConnector{records: records, isMember: isMember})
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

func TestGetAllCategoriesForGroupOrdersGroupFirstAndChecksMembership(t *testing.T) {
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
	if !strings.Contains(catQuery.query, "categories.group_id = $1") {
		t.Fatalf("expected group_id filter in query: %s", catQuery.query)
	}
	if !strings.Contains(catQuery.query, "CASE WHEN categories.group_id IS NOT NULL THEN 0") {
		t.Fatalf("expected group-first ordering in query: %s", catQuery.query)
	}
}

func TestGetAllCategoriesWithoutGroupUsesExistsAndOrdersCustomFirst(t *testing.T) {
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
	if !strings.Contains(q, "EXISTS (SELECT 1 FROM group_members gm") {
		t.Fatalf("expected EXISTS group_members check, got: %s", q)
	}
	if !strings.Contains(q, "CASE WHEN categories.owner_user_id IS NOT NULL THEN 0") {
		t.Fatalf("expected personal-first ordering, got: %s", q)
	}
}
