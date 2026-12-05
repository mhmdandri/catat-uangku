package invitations

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type okResult int64

func (r okResult) LastInsertId() (int64, error) { return 1, nil }
func (r okResult) RowsAffected() (int64, error) { return int64(r), nil }

type pgUniqueErr struct{ msg string }

func (e pgUniqueErr) Error() string    { return e.msg }
func (e pgUniqueErr) SQLState() string { return "23505" }

type dupInvDB struct {
	mu           sync.Mutex
	invitations  []Invitation
	sawAdvLock   bool
	forceRaceErr bool
}

func (db *dupInvDB) openGormDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB := sql.OpenDB(&dupConnector{db: db})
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

type dupConnector struct{ db *dupInvDB }

func (c *dupConnector) Connect(context.Context) (driver.Conn, error) {
	return &dupConn{db: c.db}, nil
}
func (c *dupConnector) Driver() driver.Driver { return nil }

type dupConn struct {
	db      *dupInvDB
	inTx    bool
	txInvs  []Invitation
}

func (c *dupConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unsupported") }
func (c *dupConn) Close() error                        { return nil }
func (c *dupConn) Begin() (driver.Tx, error)           { return c.BeginTx(context.Background(), driver.TxOptions{}) }

func (c *dupConn) BeginTx(_ context.Context, _ driver.TxOptions) (driver.Tx, error) {
	c.db.mu.Lock()
	c.inTx = true
	c.txInvs = append([]Invitation(nil), c.db.invitations...)
	return &dupTx{conn: c}, nil
}

func (c *dupConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if strings.Contains(query, "pg_advisory_xact_lock") {
		c.db.sawAdvLock = true
		return okResult(1), nil
	}

	if strings.Contains(query, `UPDATE "invitations"`) && strings.Contains(query, "expired_at <=") {
		newStatus, _ := args[0].Value.(string)
		groupStr, _ := args[1].Value.(string)
		email, _ := args[2].Value.(string)
		wantStatus, _ := args[3].Value.(string)
		cutoff, _ := args[4].Value.(time.Time)

		var affected int64
		for i, inv := range c.txInvs {
			if inv.GroupID.String() == groupStr &&
				strings.EqualFold(inv.InviteeEmail, email) &&
				inv.Status == wantStatus &&
				!inv.ExpiredAt.After(cutoff) {
				c.txInvs[i].Status = newStatus
				affected++
			}
		}
		return okResult(affected), nil
	}

	if strings.Contains(query, `INSERT INTO "invitations"`) {
		if _, err := c.insertInvitation(args); err != nil {
			return nil, err
		}
		return okResult(1), nil
	}

	return okResult(1), nil
}

func (c *dupConn) insertInvitation(args []driver.NamedValue) (uuid.UUID, error) {
	if c.db.forceRaceErr {
		return uuid.Nil, pgUniqueErr{msg: `ERROR: duplicate key value violates unique constraint "uq_pending_invitation_group_email" (SQLSTATE 23505)`}
	}
	var inv Invitation
	inv.GroupID = uuid.MustParse(args[0].Value.(string))
	inv.InviterUserID = uuid.MustParse(args[1].Value.(string))
	inv.InviteeEmail = args[2].Value.(string)
	inv.Token = args[3].Value.(string)
	inv.Role = args[4].Value.(string)
	inv.Status = args[5].Value.(string)
	inv.ExpiredAt = args[6].Value.(time.Time)
	inv.CreatedAt = args[7].Value.(time.Time)
	if len(args) > 8 {
		if idStr, ok := args[8].Value.(string); ok {
			inv.ID = uuid.MustParse(idStr)
		}
	}
	if inv.ID == uuid.Nil {
		inv.ID = uuid.New()
	}

	for _, existing := range c.txInvs {
		if existing.GroupID == inv.GroupID &&
			strings.EqualFold(existing.InviteeEmail, inv.InviteeEmail) &&
			existing.Status == "pending" && inv.Status == "pending" {
			return uuid.Nil, pgUniqueErr{msg: `ERROR: duplicate key value violates unique constraint "uq_pending_invitation_group_email" (SQLSTATE 23505)`}
		}
	}
	c.txInvs = append(c.txInvs, inv)
	return inv.ID, nil
}

func (c *dupConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if strings.Contains(query, "pg_advisory_xact_lock") {
		c.db.sawAdvLock = true
		return &dupRows{cols: []string{"pg_advisory_xact_lock"}, data: [][]driver.Value{{nil}}}, nil
	}

	if strings.Contains(query, `INSERT INTO "invitations"`) {
		id, err := c.insertInvitation(args)
		if err != nil {
			return nil, err
		}
		return &dupRows{cols: []string{"id"}, data: [][]driver.Value{{id.String()}}}, nil
	}

	if strings.Contains(query, `FROM "group_members"`) {
		return &dupRows{cols: []string{"count"}, data: [][]driver.Value{{int64(0)}}}, nil
	}

	if strings.Contains(query, `count(*)`) && strings.Contains(query, `FROM "invitations"`) {
		groupStr, _ := args[0].Value.(string)
		email, _ := args[1].Value.(string)
		wantStatus, _ := args[2].Value.(string)
		cutoff, _ := args[3].Value.(time.Time)

		var cnt int64
		for _, inv := range c.txInvs {
			if inv.GroupID.String() == groupStr &&
				strings.EqualFold(inv.InviteeEmail, email) &&
				inv.Status == wantStatus &&
				inv.ExpiredAt.After(cutoff) {
				cnt++
			}
		}
		return &dupRows{cols: []string{"count"}, data: [][]driver.Value{{cnt}}}, nil
	}

	return &dupRows{cols: []string{"count"}}, nil
}

type dupTx struct{ conn *dupConn }

func (tx *dupTx) Commit() error {
	if tx.conn.inTx {
		tx.conn.db.invitations = tx.conn.txInvs
		tx.conn.inTx = false
		tx.conn.db.mu.Unlock()
	}
	return nil
}

func (tx *dupTx) Rollback() error {
	if tx.conn.inTx {
		tx.conn.inTx = false
		tx.conn.db.mu.Unlock()
	}
	return nil
}

type dupRows struct {
	cols []string
	data [][]driver.Value
	idx  int
}

func (r *dupRows) Columns() []string { return r.cols }
func (r *dupRows) Close() error      { return nil }
func (r *dupRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.data) {
		return io.EOF
	}
	copy(dest, r.data[r.idx])
	r.idx++
	return nil
}

func TestSendInvitationPreventsConcurrentDuplicates(t *testing.T) {
	store := &dupInvDB{}
	gdb := store.openGormDB(t)
	repo := NewRepository(gdb)

	groupID := uuid.New()
	inviterID := uuid.New()
	emails := []string{"budi@example.com", "BUDI@example.com", "Budi@Example.COM"}

	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, len(emails))
	for i, email := range emails {
		idx := i
		em := email
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			runtime.Gosched()
			_, errs[idx] = repo.SendInvitationGroup(Invitation{
				GroupID:       groupID,
				InviterUserID: inviterID,
				InviteeEmail:  em,
				Token:         uuid.NewString(),
				Role:          "member",
				Status:        "pending",
				ExpiredAt:     time.Now().Add(48 * time.Hour),
			})
		}()
	}
	close(start)
	wg.Wait()

	success := 0
	for _, err := range errs {
		if err == nil {
			success++
		} else if !errors.Is(err, ErrDuplicatePendingInvitation) {
			t.Fatalf("expected ErrDuplicatePendingInvitation, got %v", err)
		}
	}
	if success != 1 {
		t.Fatalf("expected exactly 1 invitation created, got %d (errs=%v)", success, errs)
	}
	if !store.sawAdvLock {
		t.Fatalf("expected pg_advisory_xact_lock to be acquired")
	}
	if len(store.invitations) != 1 {
		t.Fatalf("expected 1 stored invitation, got %d", len(store.invitations))
	}
}

func TestSendInvitationExpiresStalePendingAndReinvites(t *testing.T) {
	groupID := uuid.New()
	store := &dupInvDB{
		invitations: []Invitation{
			{
				ID:            uuid.New(),
				GroupID:       groupID,
				InviterUserID: uuid.New(),
				InviteeEmail:  "budi@example.com",
				Token:         "old-tok",
				Role:          "member",
				Status:        "pending",
				ExpiredAt:     time.Now().Add(-1 * time.Hour),
			},
		},
	}
	gdb := store.openGormDB(t)
	repo := NewRepository(gdb)

	created, err := repo.SendInvitationGroup(Invitation{
		GroupID:       groupID,
		InviterUserID: uuid.New(),
		InviteeEmail:  "Budi@Example.com",
		Token:         "new-tok",
		Role:          "member",
		Status:        "pending",
		ExpiredAt:     time.Now().Add(48 * time.Hour),
	})
	if err != nil {
		t.Fatalf("expected re-invite after expiration to succeed, got %v", err)
	}
	if created.Status != "pending" || store.invitations[0].Status != "expired" || len(store.invitations) != 2 {
		t.Fatalf("unexpected invitation state: old=%s total=%d", store.invitations[0].Status, len(store.invitations))
	}
}

func TestSendInvitationMapsUniqueConstraintViolation(t *testing.T) {
	store := &dupInvDB{forceRaceErr: true}
	gdb := store.openGormDB(t)
	repo := NewRepository(gdb)

	_, err := repo.SendInvitationGroup(Invitation{
		GroupID:       uuid.New(),
		InviterUserID: uuid.New(),
		InviteeEmail:  "budi@example.com",
		Token:         "tok",
		Role:          "member",
		Status:        "pending",
		ExpiredAt:     time.Now().Add(48 * time.Hour),
	})
	if !errors.Is(err, ErrDuplicatePendingInvitation) {
		t.Fatalf("expected ErrDuplicatePendingInvitation on 23505, got %v", err)
	}
}
