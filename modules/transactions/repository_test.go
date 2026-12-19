package transactions

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type sqlRecord struct {
	query string
	args  []driver.NamedValue
}

type recordingConnector struct {
	records *[]sqlRecord
}

func (c *recordingConnector) Connect(context.Context) (driver.Conn, error) {
	return &recordingConn{records: c.records}, nil
}
func (c *recordingConnector) Driver() driver.Driver { return nil }

type recordingConn struct {
	records *[]sqlRecord
}

func (c *recordingConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unsupported") }
func (c *recordingConn) Close() error                        { return nil }
func (c *recordingConn) Begin() (driver.Tx, error)           { return nil, errors.New("unsupported") }

func (c *recordingConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	*c.records = append(*c.records, sqlRecord{query: query, args: append([]driver.NamedValue(nil), args...)})
	lower := strings.ToLower(query)
	if strings.Contains(lower, "count(*)") {
		return &singleCountRows{val: 1}, nil
	}
	if strings.Contains(lower, `from "transactions"`) && strings.Contains(lower, "order by") {
		return &singleTxRows{id: uuid.New().String(), catID: uuid.New().String()}, nil
	}
	return &emptyRows{}, nil
}

type singleTxRows struct {
	id    string
	catID string
	done  bool
}

func (r *singleTxRows) Columns() []string {
	return []string{"id", "category_id", "title", "type", "total_amount", "scope"}
}
func (r *singleTxRows) Close() error { return nil }
func (r *singleTxRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	dest[0] = r.id
	dest[1] = r.catID
	dest[2] = "Kopi Susu"
	dest[3] = "expense"
	dest[4] = float64(25000)
	dest[5] = "personal"
	return nil
}

type singleCountRows struct {
	val  int64
	done bool
}

func (r *singleCountRows) Columns() []string { return []string{"count"} }
func (r *singleCountRows) Close() error      { return nil }
func (r *singleCountRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	dest[0] = r.val
	return nil
}

type emptyRows struct{}

func (r *emptyRows) Columns() []string              { return []string{"id"} }
func (r *emptyRows) Close() error                   { return nil }
func (r *emptyRows) Next(dest []driver.Value) error { return io.EOF }

func TestGetTransactionByUserIDPaginatedSearchQuery(t *testing.T) {
	var records []sqlRecord
	sqlDB := sql.OpenDB(&recordingConnector{records: &records})
	t.Cleanup(func() { _ = sqlDB.Close() })

	gdb, err := gorm.Open(postgres.New(postgres.Config{
		Conn:                 sqlDB,
		PreferSimpleProtocol: false,
	}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("gorm.Open failed: %v", err)
	}

	repo := NewRepository(gdb)
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	items, _, total, err := repo.GetTransactionByUserIDPaginated(uuid.New(), start, end, "expense", "group", "Kopi_50%", 1, 5)
	if err != nil {
		t.Fatalf("GetTransactionByUserIDPaginated failed: %v", err)
	}
	if total != 1 || len(items) != 1 {
		t.Fatalf("expected 1 matching transaction, got total=%d len=%d", total, len(items))
	}

	var countRec, findRec *sqlRecord
	for i := range records {
		lower := strings.ToLower(records[i].query)
		if strings.Contains(lower, "count(*)") {
			countRec = &records[i]
		} else if strings.Contains(lower, `select * from "transactions"`) && strings.Contains(lower, "order by") {
			findRec = &records[i]
		}
	}
	if countRec == nil || findRec == nil {
		t.Fatalf("expected both count and find queries, got %d records", len(records))
	}

	wantPattern := `%kopi\_50\%%`
	for _, rec := range []*sqlRecord{countRec, findRec} {
		if !strings.Contains(rec.query, "scope =") {
			t.Fatalf("expected scope filter clause in query: %s", rec.query)
		}
		if !strings.Contains(rec.query, "LOWER(COALESCE(transactions.title, '')) LIKE") {
			t.Fatalf("expected title search clause in query: %s", rec.query)
		}
		if !strings.Contains(rec.query, "CAST(transactions.total_amount AS TEXT) LIKE") {
			t.Fatalf("expected amount search clause in query: %s", rec.query)
		}
		matchedArgs := 0
		for _, arg := range rec.args {
			if s, ok := arg.Value.(string); ok && s == wantPattern {
				matchedArgs++
			}
		}
		if matchedArgs != 5 {
			t.Fatalf("expected 5 escaped search pattern args (%q), got %d in %v", wantPattern, matchedArgs, rec.args)
		}
	}
}
