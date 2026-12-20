package invitations

import (
	groupmembers "catatan-keuangan/modules/group_members"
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

// atomicInvDB simulates PostgreSQL row-level locking on invitations & group_members for GORM SQL tests.
type atomicInvDB struct {
	mu          sync.Mutex
	invitations map[uuid.UUID]Invitation
	members     []groupmembers.GroupMember
	queries     []string
}

func newAtomicInvDB(inv Invitation) *atomicInvDB {
	return &atomicInvDB{
		invitations: map[uuid.UUID]Invitation{inv.ID: inv},
	}
}

func (db *atomicInvDB) openGormDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB := sql.OpenDB(&atomicConnector{db: db})
	t.Cleanup(func() { _ = sqlDB.Close() })

	gdb, err := gorm.Open(postgres.New(postgres.Config{
		Conn:                 sqlDB,
		PreferSimpleProtocol: true,
		WithoutReturning:     true,
	}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("gorm.Open failed: %v", err)
	}
	return gdb
}

type atomicConnector struct{ db *atomicInvDB }

func (c *atomicConnector) Connect(context.Context) (driver.Conn, error) {
	return &atomicConn{db: c.db}, nil
}
func (c *atomicConnector) Driver() driver.Driver { return nil }

type atomicConn struct {
	db      *atomicInvDB
	inTx    bool
	txInv   map[uuid.UUID]Invitation
	txMem   []groupmembers.GroupMember
}

func (c *atomicConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unsupported") }
func (c *atomicConn) Close() error                        { return nil }
func (c *atomicConn) Begin() (driver.Tx, error)           { return c.BeginTx(context.Background(), driver.TxOptions{}) }

func (c *atomicConn) BeginTx(_ context.Context, _ driver.TxOptions) (driver.Tx, error) {
	c.db.mu.Lock()
	c.inTx = true
	c.txInv = make(map[uuid.UUID]Invitation, len(c.db.invitations))
	for k, v := range c.db.invitations {
		c.txInv[k] = v
	}
	c.txMem = append([]groupmembers.GroupMember(nil), c.db.members...)
	return &atomicTx{conn: c}, nil
}

func (c *atomicConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.db.queries = append(c.db.queries, query)

	if strings.Contains(query, `UPDATE "invitations"`) {
		newStatus, _ := args[0].Value.(string)
		idStr, _ := args[1].Value.(string)
		id, err := uuid.Parse(idStr)
		if err != nil {
			return driver.RowsAffected(0), nil
		}
		wantStatus, _ := args[2].Value.(string)

		inv, ok := c.txInv[id]
		if !ok || inv.Status != wantStatus {
			return driver.RowsAffected(0), nil
		}
		if len(args) >= 4 {
			if cutoff, ok := args[3].Value.(time.Time); ok && !inv.ExpiredAt.After(cutoff) {
				return driver.RowsAffected(0), nil
			}
		}
		inv.Status = newStatus
		c.txInv[id] = inv
		return driver.RowsAffected(1), nil
	}

	if strings.Contains(query, `INSERT INTO "group_members"`) {
		var groupID, userID uuid.UUID
		var role string
		var joinedAt time.Time
		var isActive bool
		for _, a := range args {
			switch v := a.Value.(type) {
			case string:
				if id, err := uuid.Parse(v); err == nil {
					if groupID == uuid.Nil {
						groupID = id
					} else if userID == uuid.Nil {
						userID = id
					}
				} else if role == "" {
					role = v
				}
			case time.Time:
				joinedAt = v
			case bool:
				isActive = v
			}
		}
		c.txMem = append(c.txMem, groupmembers.GroupMember{
			ID:       uuid.New(),
			GroupID:  groupID,
			UserID:   userID,
			Role:     role,
			JoinedAt: joinedAt,
			IsActive: isActive,
		})
		return driver.RowsAffected(1), nil
	}

	return driver.RowsAffected(1), nil
}

func (c *atomicConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.db.queries = append(c.db.queries, query)

	if strings.Contains(query, `FROM "group_members"`) {
		return &sliceRows{cols: []string{"id"}}, nil
	}

	if strings.Contains(query, `FROM "invitations"`) && len(args) >= 1 {
		idStr, _ := args[0].Value.(string)
		id, err := uuid.Parse(idStr)
		if err == nil {
			if inv, ok := c.txInv[id]; ok {
				return &sliceRows{
					cols: []string{"id", "group_id", "inviter_user_id", "invitee_email", "token", "role", "status", "expired_at", "created_at"},
					data: [][]driver.Value{{
						inv.ID.String(),
						inv.GroupID.String(),
						inv.InviterUserID.String(),
						inv.InviteeEmail,
						inv.Token,
						inv.Role,
						inv.Status,
						inv.ExpiredAt,
						inv.CreatedAt,
					}},
				}, nil
			}
		}
		return &sliceRows{cols: []string{"id"}}, nil
	}

	return &sliceRows{cols: []string{"id"}}, nil
}

type atomicTx struct{ conn *atomicConn }

func (tx *atomicTx) Commit() error {
	if tx.conn.inTx {
		tx.conn.db.invitations = tx.conn.txInv
		tx.conn.db.members = tx.conn.txMem
		tx.conn.inTx = false
		tx.conn.db.mu.Unlock()
	}
	return nil
}

func (tx *atomicTx) Rollback() error {
	if tx.conn.inTx {
		tx.conn.inTx = false
		tx.conn.db.mu.Unlock()
	}
	return nil
}

type sliceRows struct {
	cols []string
	data [][]driver.Value
	idx  int
}

func (r *sliceRows) Columns() []string { return r.cols }
func (r *sliceRows) Close() error      { return nil }
func (r *sliceRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.data) {
		return io.EOF
	}
	copy(dest, r.data[r.idx])
	r.idx++
	return nil
}

func TestRepositoryConditionalUpdatesAndRace(t *testing.T) {
	const iterations = 25
	for i := 0; i < iterations; i++ {
		groupID := uuid.New()
		userID := uuid.New()
		inv := Invitation{
			ID:            uuid.New(),
			GroupID:       groupID,
			InviterUserID: uuid.New(),
			InviteeEmail:  "budi@example.com",
			Token:         "tok-" + uuid.NewString(),
			Role:          "member",
			Status:        "pending",
			ExpiredAt:     time.Now().Add(time.Hour),
			CreatedAt:     time.Now(),
		}
		store := newAtomicInvDB(inv)
		gdb := store.openGormDB(t)
		repo := NewRepository(gdb)

		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)

		var acceptErr, revokeErr error
		go func() {
			defer wg.Done()
			<-start
			runtime.Gosched()
			_, acceptErr = repo.AcceptInvitationGroup(inv, groupmembers.GroupMember{
				GroupID:  groupID,
				UserID:   userID,
				Role:     "member",
				JoinedAt: time.Now(),
				IsActive: true,
			})
		}()
		go func() {
			defer wg.Done()
			<-start
			runtime.Gosched()
			_, revokeErr = repo.UpdateStatusIfPending(inv.ID, "revoked", false)
		}()

		close(start)
		wg.Wait()

		if (acceptErr == nil) == (revokeErr == nil) {
			t.Fatalf("iter %d: expected strictly one winner, got acceptErr=%v revokeErr=%v", i, acceptErr, revokeErr)
		}

		store.mu.Lock()
		finalInv := store.invitations[inv.ID]
		memberCount := len(store.members)
		var sawConditionalAccept, sawConditionalRevoke bool
		for _, q := range store.queries {
			if strings.Contains(q, `UPDATE "invitations"`) && strings.Contains(q, "status = ") && strings.Contains(q, "expired_at >") {
				sawConditionalAccept = true
			}
			if strings.Contains(q, `UPDATE "invitations"`) && strings.Contains(q, "status = ") && !strings.Contains(q, "expired_at >") {
				sawConditionalRevoke = true
			}
		}
		store.mu.Unlock()

		if !sawConditionalAccept || !sawConditionalRevoke {
			t.Fatalf("expected conditional SQL predicates for both accept and revoke")
		}
		if acceptErr == nil && (finalInv.Status != "accepted" || memberCount != 1) {
			t.Fatalf("iter %d: accepted winner left status=%s members=%d", i, finalInv.Status, memberCount)
		}
		if revokeErr == nil && (finalInv.Status != "revoked" || memberCount != 0) {
			t.Fatalf("iter %d: revoked winner left status=%s members=%d", i, finalInv.Status, memberCount)
		}
	}
}

func TestFindPreviewByTokenScansGroupCreatedAt(t *testing.T) {
	invID := uuid.New()
	groupID := uuid.New()
	inviterID := uuid.New()
	groupCreatedAt := time.Date(2026, 12, 18, 10, 30, 0, 0, time.UTC)
	expiredAt := time.Date(2026, 12, 22, 10, 30, 0, 0, time.UTC)
	invCreatedAt := time.Date(2026, 12, 20, 10, 30, 0, 0, time.UTC)

	db := &previewMockDB{
		cols: []string{
			"id", "group_id", "group_name", "group_type", "group_created_at",
			"member_count", "inviter_user_id", "inviter_name", "invitee_email",
			"role", "status", "expired_at", "created_at",
		},
		row: []driver.Value{
			invID.String(), groupID.String(), "Keluarga", "family", groupCreatedAt,
			int64(3), inviterID.String(), "Andri", "budi@example.com",
			"member", "pending", expiredAt, invCreatedAt,
		},
	}
	sqlDB := sql.OpenDB(&previewMockConnector{db: db})
	t.Cleanup(func() { _ = sqlDB.Close() })
	gdb, err := gorm.Open(postgres.New(postgres.Config{
		Conn:                 sqlDB,
		PreferSimpleProtocol: true,
	}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("gorm.Open failed: %v", err)
	}

	repo := NewRepository(gdb)
	got, err := repo.FindPreviewByToken("tok-123")
	if err != nil {
		t.Fatalf("FindPreviewByToken failed: %v (sql=%s)", err, db.lastQuery)
	}
	if !got.GroupCreatedAt.Equal(groupCreatedAt) {
		t.Fatalf("expected GroupCreatedAt=%v, got=%v (sql=%s)", groupCreatedAt, got.GroupCreatedAt, db.lastQuery)
	}
	if got.MemberCount != 3 || got.GroupName != "Keluarga" || got.InviterName != "Andri" {
		t.Fatalf("unexpected row scanned: %+v", got)
	}
}

type previewMockDB struct {
	cols      []string
	row       []driver.Value
	lastQuery string
}
type previewMockConnector struct{ db *previewMockDB }

func (c *previewMockConnector) Connect(context.Context) (driver.Conn, error) {
	return &previewMockConn{db: c.db}, nil
}
func (c *previewMockConnector) Driver() driver.Driver { return nil }

type previewMockConn struct{ db *previewMockDB }

func (c *previewMockConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unsupported") }
func (c *previewMockConn) Close() error                        { return nil }
func (c *previewMockConn) Begin() (driver.Tx, error)           { return nil, errors.New("unsupported") }
func (c *previewMockConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	c.db.lastQuery = query
	return &sliceRows{cols: c.db.cols, data: [][]driver.Value{c.db.row}}, nil
}
