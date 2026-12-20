package groups

import (
	groupmembers "catatan-keuangan/modules/group_members"
	"testing"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type memGroupRepo struct {
	groups  map[uuid.UUID]Group
	members map[string]groupmembers.GroupMember
	deleted map[uuid.UUID]bool
}

func newMemGroupRepo() *memGroupRepo {
	return &memGroupRepo{
		groups:  make(map[uuid.UUID]Group),
		members: make(map[string]groupmembers.GroupMember),
		deleted: make(map[uuid.UUID]bool),
	}
}

func gmKey(g, u uuid.UUID) string { return g.String() + ":" + u.String() }

func (r *memGroupRepo) Create(g Group) (Group, error)                  { return g, nil }
func (r *memGroupRepo) FindByID(id uuid.UUID) (Group, error)           { return r.groups[id], nil }
func (r *memGroupRepo) FindGroupByUserID(uuid.UUID) ([]Group, error)   { return nil, nil }
func (r *memGroupRepo) Update(uuid.UUID, string, string) error         { return nil }
func (r *memGroupRepo) Delete(id uuid.UUID) error                      { r.deleted[id] = true; delete(r.groups, id); return nil }
func (r *memGroupRepo) FindActiveMember(g, u uuid.UUID) (groupmembers.GroupMember, error) {
	m, ok := r.members[gmKey(g, u)]
	if !ok || !m.IsActive {
		return groupmembers.GroupMember{}, gorm.ErrRecordNotFound
	}
	return m, nil
}
func (r *memGroupRepo) DeactivateMember(g, u uuid.UUID) error {
	m := r.members[gmKey(g, u)]
	m.IsActive = false
	r.members[gmKey(g, u)] = m
	return nil
}

type spyGroupNotifier struct {
	groupName         string
	memberIDs         []uuid.UUID
	removedCalls      int
	deletedCalls      int
	lastRemovedTarget uuid.UUID
	lastDeletedIDs    []uuid.UUID
	lastDeletedName   string
}

func (n *spyGroupNotifier) LookupGroupName(uuid.UUID) string               { return n.groupName }
func (n *spyGroupNotifier) LookupActiveGroupMemberIDs(uuid.UUID) []uuid.UUID { return n.memberIDs }
func (n *spyGroupNotifier) NotifyGroupMemberRemoved(_, _, targetUserID uuid.UUID, _ string) {
	n.removedCalls++
	n.lastRemovedTarget = targetUserID
}
func (n *spyGroupNotifier) NotifyGroupDeleted(_, _ uuid.UUID, groupName string, affected []uuid.UUID) {
	n.deletedCalls++
	n.lastDeletedName = groupName
	n.lastDeletedIDs = affected
}

func TestGroupHooks_RemoveMemberAndDeleteSnapshot(t *testing.T) {
	repo := newMemGroupRepo()
	groupID := uuid.New()
	ownerID := uuid.New()
	memberID := uuid.New()
	member2ID := uuid.New()

	repo.groups[groupID] = Group{ID: groupID, Name: "Liburan Bali"}
	repo.members[gmKey(groupID, ownerID)] = groupmembers.GroupMember{GroupID: groupID, UserID: ownerID, Role: "owner", IsActive: true}
	repo.members[gmKey(groupID, memberID)] = groupmembers.GroupMember{GroupID: groupID, UserID: memberID, Role: "member", IsActive: true}
	repo.members[gmKey(groupID, member2ID)] = groupmembers.GroupMember{GroupID: groupID, UserID: member2ID, Role: "member", IsActive: true}

	spy := &spyGroupNotifier{
		groupName: "Liburan Bali",
		memberIDs: []uuid.UUID{ownerID, memberID, member2ID},
	}
	svc := NewService(repo, nil).WithNotifier(spy)

	// 1. Self-leave must NOT send group_member_removed to self
	if err := svc.RemoveMember(member2ID, groupID, member2ID); err != nil {
		t.Fatalf("self leave failed: %v", err)
	}
	if spy.removedCalls != 0 {
		t.Fatalf("expected 0 removed calls on self-leave, got %d", spy.removedCalls)
	}

	// 2. Owner kicks member -> must notify target
	if err := svc.RemoveMember(ownerID, groupID, memberID); err != nil {
		t.Fatalf("kick member failed: %v", err)
	}
	if spy.removedCalls != 1 || spy.lastRemovedTarget != memberID {
		t.Fatalf("expected removed notif for %s, got calls=%d target=%s", memberID, spy.removedCalls, spy.lastRemovedTarget)
	}

	// 3. Owner deletes group -> snapshot taken before delete and notified after delete
	if err := svc.Delete(ownerID, groupID); err != nil {
		t.Fatalf("delete group failed: %v", err)
	}
	if !repo.deleted[groupID] {
		t.Fatalf("expected group to be deleted")
	}
	if spy.deletedCalls != 1 || spy.lastDeletedName != "Liburan Bali" || len(spy.lastDeletedIDs) != 3 {
		t.Fatalf("unexpected delete notification: %+v", spy)
	}
}
