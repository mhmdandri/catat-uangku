package notifications

import (
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type memNotificationRepo struct {
	items              []Notification
	invitationStatuses map[uuid.UUID]InvitationStatusRow
	groupMembers       map[uuid.UUID][]uuid.UUID
	userNames          map[uuid.UUID]string
	userByEmail        map[string]uuid.UUID
	groupNames         map[uuid.UUID]string
	pendingByEmail     map[string][]PendingInvitationRow
	createErr          error
}

func newMemNotificationRepo() *memNotificationRepo {
	return &memNotificationRepo{
		invitationStatuses: make(map[uuid.UUID]InvitationStatusRow),
		groupMembers:       make(map[uuid.UUID][]uuid.UUID),
		userNames:          make(map[uuid.UUID]string),
		userByEmail:        make(map[string]uuid.UUID),
		groupNames:         make(map[uuid.UUID]string),
		pendingByEmail:     make(map[string][]PendingInvitationRow),
	}
}

func (r *memNotificationRepo) CreateBatch(items []Notification) error {
	if r.createErr != nil {
		return r.createErr
	}
	for _, it := range items {
		if it.ID == uuid.Nil {
			it.ID = uuid.New()
		}
		if it.CreatedAt.IsZero() {
			it.CreatedAt = time.Now()
		}
		r.items = append(r.items, it)
	}
	return nil
}

func (r *memNotificationRepo) ListByUser(userID uuid.UUID, unreadOnly bool, page, limit int) ([]Notification, int64, error) {
	filtered := make([]Notification, 0)
	for _, it := range r.items {
		if it.UserID != userID {
			continue
		}
		if unreadOnly && it.ReadAt != nil {
			continue
		}
		filtered = append(filtered, it)
	}
	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].CreatedAt.Equal(filtered[j].CreatedAt) {
			return filtered[i].ID.String() > filtered[j].ID.String()
		}
		return filtered[i].CreatedAt.After(filtered[j].CreatedAt)
	})
	total := int64(len(filtered))
	start := (page - 1) * limit
	if start >= len(filtered) {
		return []Notification{}, total, nil
	}
	end := start + limit
	if end > len(filtered) {
		end = len(filtered)
	}
	return filtered[start:end], total, nil
}

func (r *memNotificationRepo) CountUnread(userID uuid.UUID) (int64, error) {
	var c int64
	for _, it := range r.items {
		if it.UserID == userID && it.ReadAt == nil {
			c++
		}
	}
	return c, nil
}

func (r *memNotificationRepo) MarkAsRead(userID, notificationID uuid.UUID, readAt time.Time) (Notification, error) {
	for i := range r.items {
		if r.items[i].ID == notificationID && r.items[i].UserID == userID {
			if r.items[i].ReadAt == nil {
				t := readAt
				r.items[i].ReadAt = &t
			}
			return r.items[i], nil
		}
	}
	return Notification{}, ErrNotificationNotFound
}

func (r *memNotificationRepo) MarkAllAsRead(userID uuid.UUID, readAt time.Time) (int64, error) {
	var updated int64
	for i := range r.items {
		if r.items[i].UserID == userID && r.items[i].ReadAt == nil {
			t := readAt
			r.items[i].ReadAt = &t
			updated++
		}
	}
	return updated, nil
}

func (r *memNotificationRepo) MarkEntityAsRead(userID uuid.UUID, entityType string, entityID uuid.UUID, readAt time.Time) error {
	for i := range r.items {
		if r.items[i].UserID == userID &&
			r.items[i].EntityType != nil && *r.items[i].EntityType == entityType &&
			r.items[i].EntityID != nil && *r.items[i].EntityID == entityID &&
			r.items[i].ReadAt == nil {
			t := readAt
			r.items[i].ReadAt = &t
		}
	}
	return nil
}

func (r *memNotificationRepo) Delete(userID, notificationID uuid.UUID) error {
	for i := range r.items {
		if r.items[i].ID == notificationID && r.items[i].UserID == userID {
			r.items = append(r.items[:i], r.items[i+1:]...)
			return nil
		}
	}
	return ErrNotificationNotFound
}

func (r *memNotificationRepo) ExistsForUserEntity(userID uuid.UUID, entityType string, entityID uuid.UUID) (bool, error) {
	for _, it := range r.items {
		if it.UserID == userID &&
			it.EntityType != nil && *it.EntityType == entityType &&
			it.EntityID != nil && *it.EntityID == entityID {
			return true, nil
		}
	}
	return false, nil
}

func (r *memNotificationRepo) GetInvitationStatuses(ids []uuid.UUID) (map[uuid.UUID]InvitationStatusRow, error) {
	out := make(map[uuid.UUID]InvitationStatusRow)
	for _, id := range ids {
		if row, ok := r.invitationStatuses[id]; ok {
			out[id] = row
		}
	}
	return out, nil
}

func (r *memNotificationRepo) GetActiveGroupMemberIDs(groupID uuid.UUID) ([]uuid.UUID, error) {
	return r.groupMembers[groupID], nil
}

func (r *memNotificationRepo) GetUserNameByID(userID uuid.UUID) (string, error) {
	return r.userNames[userID], nil
}

func (r *memNotificationRepo) FindUserIDByEmail(email string) (uuid.UUID, bool, error) {
	id, ok := r.userByEmail[strings.ToLower(strings.TrimSpace(email))]
	return id, ok, nil
}

func (r *memNotificationRepo) GetGroupNameByID(groupID uuid.UUID) (string, error) {
	return r.groupNames[groupID], nil
}

func (r *memNotificationRepo) FindPendingInvitationsByEmail(email string, now time.Time) ([]PendingInvitationRow, error) {
	rows := r.pendingByEmail[strings.ToLower(strings.TrimSpace(email))]
	active := make([]PendingInvitationRow, 0, len(rows))
	for _, row := range rows {
		if row.ExpiredAt.After(now) {
			active = append(active, row)
		}
	}
	return active, nil
}

func TestListEnrichesInvitationStatusAndStripsTokenWhenNotPending(t *testing.T) {
	repo := newMemNotificationRepo()
	svc := NewService(repo)
	userID := uuid.New()
	pendingInvID := uuid.New()
	acceptedInvID := uuid.New()
	expiredInvID := uuid.New()
	now := time.Now()

	repo.invitationStatuses[pendingInvID] = InvitationStatusRow{
		ID:        pendingInvID,
		Status:    "pending",
		ExpiredAt: now.Add(24 * time.Hour),
	}
	repo.invitationStatuses[acceptedInvID] = InvitationStatusRow{
		ID:        acceptedInvID,
		Status:    "accepted",
		ExpiredAt: now.Add(24 * time.Hour),
	}
	repo.invitationStatuses[expiredInvID] = InvitationStatusRow{
		ID:        expiredInvID,
		Status:    "pending",
		ExpiredAt: now.Add(-1 * time.Hour),
	}

	_ = repo.CreateBatch([]Notification{
		{
			UserID:     userID,
			Type:       TypeGroupInvitation,
			Title:      "Undangan 1",
			Message:    "Pending",
			EntityType: strPtr(EntityInvitation),
			EntityID:   uuidPtr(pendingInvID),
			Metadata:   MetadataMap{"invitation_token": "tok-pending"},
			CreatedAt:  now.Add(-1 * time.Minute),
		},
		{
			UserID:     userID,
			Type:       TypeGroupInvitation,
			Title:      "Undangan 2",
			Message:    "Accepted",
			EntityType: strPtr(EntityInvitation),
			EntityID:   uuidPtr(acceptedInvID),
			Metadata:   MetadataMap{"invitation_token": "tok-accepted"},
			CreatedAt:  now.Add(-2 * time.Minute),
		},
		{
			UserID:     userID,
			Type:       TypeGroupInvitation,
			Title:      "Undangan 3",
			Message:    "Expired",
			EntityType: strPtr(EntityInvitation),
			EntityID:   uuidPtr(expiredInvID),
			Metadata:   MetadataMap{"invitation_token": "tok-expired"},
			CreatedAt:  now.Add(-3 * time.Minute),
		},
	})

	res, err := svc.List(userID, false, 1, 10)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(res.Data) != 3 || res.UnreadCount != 3 {
		t.Fatalf("expected 3 items & 3 unread, got %d / %d", len(res.Data), res.UnreadCount)
	}

	if res.Data[0].Metadata["invitation_status"] != "pending" || res.Data[0].Metadata["invitation_token"] != "tok-pending" {
		t.Fatalf("expected pending invitation to keep token: %#v", res.Data[0].Metadata)
	}
	if res.Data[1].Metadata["invitation_status"] != "accepted" {
		t.Fatalf("expected accepted status, got %#v", res.Data[1].Metadata)
	}
	if _, hasTok := res.Data[1].Metadata["invitation_token"]; hasTok {
		t.Fatalf("expected token to be stripped for accepted invitation")
	}
	if res.Data[2].Metadata["invitation_status"] != "expired" {
		t.Fatalf("expected expired status, got %#v", res.Data[2].Metadata)
	}
	if _, hasTok := res.Data[2].Metadata["invitation_token"]; hasTok {
		t.Fatalf("expected token to be stripped for expired invitation")
	}
}

func TestReadAllReadAndDeleteAreUserScoped(t *testing.T) {
	repo := newMemNotificationRepo()
	svc := NewService(repo)
	alice := uuid.New()
	bob := uuid.New()

	n1 := Notification{ID: uuid.New(), UserID: alice, Type: TypeGroupDeleted, Title: "A", Message: "M1"}
	n2 := Notification{ID: uuid.New(), UserID: bob, Type: TypeGroupDeleted, Title: "B", Message: "M2"}
	_ = repo.CreateBatch([]Notification{n1, n2})

	if _, err := svc.MarkAsRead(alice, n2.ID); !errors.Is(err, ErrNotificationNotFound) {
		t.Fatalf("expected ErrNotificationNotFound when reading another user's notif, got %v", err)
	}
	if err := svc.Delete(alice, n2.ID); !errors.Is(err, ErrNotificationNotFound) {
		t.Fatalf("expected ErrNotificationNotFound when deleting another user's notif, got %v", err)
	}

	readResp, err := svc.MarkAsRead(alice, n1.ID)
	if err != nil || !readResp.IsRead {
		t.Fatalf("MarkAsRead failed: %v, isRead=%v", err, readResp.IsRead)
	}
	// Idempotent second call
	if readResp2, err := svc.MarkAsRead(alice, n1.ID); err != nil || !readResp2.IsRead {
		t.Fatalf("second MarkAsRead should be idempotent, got err=%v", err)
	}

	if unreadBob, _ := svc.GetUnreadCount(bob); unreadBob != 1 {
		t.Fatalf("expected bob unread=1, got %d", unreadBob)
	}
	updated, err := svc.MarkAllAsRead(bob)
	if err != nil || updated != 1 {
		t.Fatalf("MarkAllAsRead bob expected 1, got %d err=%v", updated, err)
	}
	if err := svc.Delete(bob, n2.ID); err != nil {
		t.Fatalf("Delete bob notif failed: %v", err)
	}
}

func TestNotifyInvitationAcceptedDeduplicatesInviterAndMarksInviteeNotifRead(t *testing.T) {
	repo := newMemNotificationRepo()
	svc := NewService(repo)

	groupID := uuid.New()
	invID := uuid.New()
	inviter := uuid.New()
	accepter := uuid.New()
	otherMember := uuid.New()

	repo.groupNames[groupID] = "Keluarga"
	repo.userNames[inviter] = "Andri"
	repo.userNames[accepter] = "Budi"
	repo.userByEmail["budi@example.com"] = accepter
	repo.groupMembers[groupID] = []uuid.UUID{inviter, otherMember, accepter}

	svc.NotifyGroupInvitation(invID, groupID, inviter, "Keluarga", "Andri", "budi@example.com", "member", "tok-1", time.Now().Add(48*time.Hour))
	if c, _ := svc.GetUnreadCount(accepter); c != 1 {
		t.Fatalf("expected accepter to have 1 unread invitation notif, got %d", c)
	}

	svc.NotifyInvitationAccepted(invID, groupID, inviter, accepter, "member")

	// Accepter's own invitation notif should be marked read automatically.
	if c, _ := svc.GetUnreadCount(accepter); c != 0 {
		t.Fatalf("expected accepter unread=0 after accept, got %d", c)
	}
	// Inviter should get ONLY invitation_accepted (NOT group_member_joined).
	inviterRes, _ := svc.List(inviter, false, 1, 10)
	if len(inviterRes.Data) != 1 || inviterRes.Data[0].Type != TypeInvitationAccepted {
		t.Fatalf("expected inviter to get exactly 1 invitation_accepted notif, got %#v", inviterRes.Data)
	}
	// Other member should get group_member_joined.
	otherRes, _ := svc.List(otherMember, false, 1, 10)
	if len(otherRes.Data) != 1 || otherRes.Data[0].Type != TypeGroupMemberJoined {
		t.Fatalf("expected other member to get 1 group_member_joined notif, got %#v", otherRes.Data)
	}
}

func TestNotifyGroupTransferDeduplicatesSameGroupAndDualMembers(t *testing.T) {
	repo := newMemNotificationRepo()
	svc := NewService(repo)

	actor := uuid.New()
	dualMember := uuid.New()
	onlyA := uuid.New()
	onlyB := uuid.New()
	groupA := uuid.New()
	groupB := uuid.New()

	repo.userNames[actor] = "Andri"
	repo.groupNames[groupA] = "Grup A"
	repo.groupNames[groupB] = "Grup B"
	repo.groupMembers[groupA] = []uuid.UUID{actor, dualMember, onlyA}
	repo.groupMembers[groupB] = []uuid.UUID{actor, dualMember, onlyB}

	// 1. Same group transfer -> 1 notif per non-actor member
	svc.NotifyGroupTransferCreated(GroupTransferNotifyParams{
		ActorUserID:     actor,
		Title:           "Pindah Kas",
		Amount:          250000,
		Currency:        "IDR",
		FromGroupID:     &groupA,
		FromAccountName: "Kas Tunai",
		ToGroupID:       &groupA,
		ToAccountName:   "BCA Grup",
		ExpenseTxID:     uuid.New(),
		IncomeTxID:      uuid.New(),
	})

	if res, _ := svc.List(actor, false, 1, 10); len(res.Data) != 0 {
		t.Fatalf("actor should not receive self notification")
	}
	if res, _ := svc.List(onlyA, false, 1, 10); len(res.Data) != 1 {
		t.Fatalf("expected 1 notif for same-group transfer, got %d", len(res.Data))
	}

	// Reset and test cross-group transfer (Group A -> Group B)
	repo.items = nil
	svc.NotifyGroupTransferCreated(GroupTransferNotifyParams{
		ActorUserID:     actor,
		Title:           "Dana Proyek",
		Amount:          500000,
		Currency:        "IDR",
		FromGroupID:     &groupA,
		FromAccountName: "Kas A",
		ToGroupID:       &groupB,
		ToAccountName:   "Kas B",
		ExpenseTxID:     uuid.New(),
		IncomeTxID:      uuid.New(),
	})

	if res, _ := svc.List(dualMember, false, 1, 10); len(res.Data) != 1 {
		t.Fatalf("expected dualMember to get exactly 1 combined notif, got %d", len(res.Data))
	}
	if res, _ := svc.List(onlyA, false, 1, 10); len(res.Data) != 1 || !strings.Contains(res.Data[0].Message, "keluar") {
		t.Fatalf("expected onlyA to get outgoing transfer notif, got %#v", res.Data)
	}
	if res, _ := svc.List(onlyB, false, 1, 10); len(res.Data) != 1 || !strings.Contains(res.Data[0].Message, "masuk") {
		t.Fatalf("expected onlyB to get incoming transfer notif, got %#v", res.Data)
	}
}

func TestSyncPendingInvitationNotificationsIsIdempotent(t *testing.T) {
	repo := newMemNotificationRepo()
	svc := NewService(repo)

	newUser := uuid.New()
	inviter := uuid.New()
	invID := uuid.New()
	groupID := uuid.New()

	repo.pendingByEmail["baru@example.com"] = []PendingInvitationRow{
		{
			ID:            invID,
			GroupID:       groupID,
			GroupName:     "Tim Produk",
			InviterUserID: inviter,
			InviterName:   "Andri",
			Token:         "tok-sync-1",
			Role:          "member",
			ExpiredAt:     time.Now().Add(24 * time.Hour),
		},
	}

	svc.SyncPendingInvitationNotifications(newUser, "baru@example.com")
	svc.SyncPendingInvitationNotifications(newUser, "baru@example.com")

	res, _ := svc.List(newUser, false, 1, 10)
	if len(res.Data) != 1 {
		t.Fatalf("expected idempotent sync to create exactly 1 notif, got %d", len(res.Data))
	}
}

func TestFormatAmount(t *testing.T) {
	if got := FormatAmount(150000, "IDR"); got != "Rp150.000" {
		t.Fatalf("expected Rp150.000, got %s", got)
	}
	if got := FormatAmount(1250.5, "USD"); got != "USD 1.250,50" {
		t.Fatalf("expected USD 1.250,50, got %s", got)
	}
}
