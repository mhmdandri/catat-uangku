package invitations

import (
	"catatan-keuangan/modules/common"
	groupmembers "catatan-keuangan/modules/group_members"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type raceTestRepo struct {
	mu          sync.Mutex
	invitations map[uuid.UUID]Invitation
	members     map[string]groupmembers.GroupMember
	emails      map[uuid.UUID]string
	admins      map[string]bool
	yieldOnMut  bool
}

func newRaceTestRepo() *raceTestRepo {
	return &raceTestRepo{
		invitations: make(map[uuid.UUID]Invitation),
		members:     make(map[string]groupmembers.GroupMember),
		emails:      make(map[uuid.UUID]string),
		admins:      make(map[string]bool),
		yieldOnMut:  true,
	}
}

func memberKey(groupID, userID uuid.UUID) string {
	return fmt.Sprintf("%s:%s", groupID, userID)
}

func (r *raceTestRepo) SendInvitationGroup(invitation Invitation) (Invitation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if invitation.ID == uuid.Nil {
		invitation.ID = uuid.New()
	}
	r.invitations[invitation.ID] = invitation
	return invitation, nil
}

func (r *raceTestRepo) AcceptInvitationGroup(invitation Invitation, member groupmembers.GroupMember) (Invitation, error) {
	if r.yieldOnMut {
		runtime.Gosched()
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	cur, ok := r.invitations[invitation.ID]
	if !ok {
		return Invitation{}, gorm.ErrRecordNotFound
	}
	if cur.Status != "pending" || !cur.ExpiredAt.After(time.Now()) {
		return Invitation{}, ErrInvitationNotPendingOrExpired
	}
	key := memberKey(member.GroupID, member.UserID)
	if existing, exists := r.members[key]; exists && existing.IsActive {
		return Invitation{}, ErrAlreadyGroupMember
	}
	cur.Status = "accepted"
	r.invitations[invitation.ID] = cur
	member.ID = uuid.New()
	member.IsActive = true
	r.members[key] = member
	return cur, nil
}

func (r *raceTestRepo) FindByID(id uuid.UUID) (Invitation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	inv, ok := r.invitations[id]
	if !ok {
		return Invitation{}, gorm.ErrRecordNotFound
	}
	return inv, nil
}

func (r *raceTestRepo) FindByToken(token string) (Invitation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, inv := range r.invitations {
		if inv.Token == token {
			return inv, nil
		}
	}
	return Invitation{}, gorm.ErrRecordNotFound
}

func (r *raceTestRepo) FindPreviewByToken(token string) (InvitationPreviewResponse, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, inv := range r.invitations {
		if inv.Token == token {
			return InvitationPreviewResponse{
				ID:             inv.ID,
				GroupID:        inv.GroupID,
				GroupName:      "Grup Test",
				GroupType:      "family",
				GroupCreatedAt: time.Now().Add(-72 * time.Hour),
				MemberCount:    2,
				InviterUserID:  inv.InviterUserID,
				InviterName:    "Pengundang",
				InviteeEmail:   inv.InviteeEmail,
				Role:           inv.Role,
				Status:         inv.Status,
				ExpiredAt:      inv.ExpiredAt,
				CreatedAt:      inv.CreatedAt,
			}, nil
		}
	}
	return InvitationPreviewResponse{}, gorm.ErrRecordNotFound
}

func (r *raceTestRepo) FindActivePendingByGroupAndEmail(groupID uuid.UUID, email string) (Invitation, error) {
	return Invitation{}, gorm.ErrRecordNotFound
}

func (r *raceTestRepo) FindPendingByEmail(email string) ([]PendingInvitationResponse, error) {
	return nil, nil
}

func (r *raceTestRepo) FindPendingByGroupID(groupID uuid.UUID) ([]Invitation, error) {
	return nil, nil
}

func (r *raceTestRepo) UpdateStatusIfPending(id uuid.UUID, status string, requireNotExpired bool) (Invitation, error) {
	if r.yieldOnMut {
		runtime.Gosched()
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	cur, ok := r.invitations[id]
	if !ok {
		return Invitation{}, gorm.ErrRecordNotFound
	}
	if cur.Status != "pending" || (requireNotExpired && !cur.ExpiredAt.After(time.Now())) {
		if requireNotExpired {
			return Invitation{}, ErrInvitationNotPendingOrExpired
		}
		return Invitation{}, ErrInvitationNotPending
	}
	cur.Status = status
	r.invitations[id] = cur
	return cur, nil
}

func (r *raceTestRepo) EnsureGroupAdmin(groupID, userID uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.admins[memberKey(groupID, userID)] {
		return common.ErrForbidden
	}
	return nil
}

func (r *raceTestRepo) IsUserAlreadyMember(groupID, userID uuid.UUID) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m, ok := r.members[memberKey(groupID, userID)]
	return ok && m.IsActive, nil
}

func (r *raceTestRepo) IsEmailAlreadyMember(groupID uuid.UUID, email string) (bool, error) {
	return false, nil
}

func (r *raceTestRepo) GetUserEmailByID(userID uuid.UUID) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.emails[userID], nil
}

func TestValidatePendingInvitation(t *testing.T) {
	groupA := uuid.New()
	groupB := uuid.New()
	now := time.Now()

	base := Invitation{
		ID:           uuid.New(),
		GroupID:      groupA,
		InviteeEmail: "budi@example.com",
		Status:       "pending",
		ExpiredAt:    now.Add(1 * time.Hour),
	}

	if err := validatePendingInvitation(base, nil, "BUDI@example.com", now); err != nil {
		t.Fatalf("expected case-insensitive email and nil expected group to succeed, got %v", err)
	}
	if err := validatePendingInvitation(base, &groupA, "budi@example.com", now); err != nil {
		t.Fatalf("expected matching group to succeed, got %v", err)
	}
	if err := validatePendingInvitation(base, &groupB, "budi@example.com", now); err == nil {
		t.Fatalf("expected mismatch group error")
	}

	accepted := base
	accepted.Status = "accepted"
	if err := validatePendingInvitation(accepted, nil, "budi@example.com", now); err == nil {
		t.Fatalf("expected error for non-pending status")
	}

	expired := base
	expired.ExpiredAt = now.Add(-1 * time.Minute)
	if err := validatePendingInvitation(expired, nil, "budi@example.com", now); err == nil {
		t.Fatalf("expected error for expired invitation")
	}

	if err := validatePendingInvitation(base, nil, "other@example.com", now); !errors.Is(err, common.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for wrong email, got %v", err)
	}
}

func TestConcurrentAcceptVsRevoke(t *testing.T) {
	const iterations = 40
	acceptWins := 0
	revokeWins := 0

	for i := 0; i < iterations; i++ {
		repo := newRaceTestRepo()
		groupID := uuid.New()
		adminID := uuid.New()
		inviteeID := uuid.New()
		invID := uuid.New()
		token := "tok-" + uuid.NewString()

		repo.emails[inviteeID] = "budi@example.com"
		repo.admins[memberKey(groupID, adminID)] = true
		repo.invitations[invID] = Invitation{
			ID:           invID,
			GroupID:      groupID,
			InviteeEmail: "budi@example.com",
			Token:        token,
			Role:         "member",
			Status:       "pending",
			ExpiredAt:    time.Now().Add(time.Hour),
		}

		svc := NewService(repo, nil)

		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)

		var acceptErr, revokeErr error
		go func() {
			defer wg.Done()
			<-start
			_, acceptErr = svc.AcceptInvitationGroup(inviteeID, AcceptInvitationRequest{Token: token})
		}()
		go func() {
			defer wg.Done()
			<-start
			revokeErr = svc.RevokeInvitation(adminID, invID)
		}()

		close(start)
		wg.Wait()

		switch {
		case acceptErr == nil && revokeErr != nil:
			acceptWins++
			if !errors.Is(revokeErr, ErrInvitationNotPending) {
				t.Fatalf("iter %d: expected ErrInvitationNotPending, got %v", i, revokeErr)
			}
			if got := repo.invitations[invID].Status; got != "accepted" {
				t.Fatalf("iter %d: expected status accepted, got %q", i, got)
			}
			if len(repo.members) != 1 {
				t.Fatalf("iter %d: expected 1 group member, got %d", i, len(repo.members))
			}
		case revokeErr == nil && acceptErr != nil:
			revokeWins++
			if !errors.Is(acceptErr, ErrInvitationNotPendingOrExpired) && acceptErr.Error() != "invitation invalid" {
				t.Fatalf("iter %d: expected non-pending error, got %v", i, acceptErr)
			}
			if got := repo.invitations[invID].Status; got != "revoked" {
				t.Fatalf("iter %d: expected status revoked, got %q", i, got)
			}
			if len(repo.members) != 0 {
				t.Fatalf("iter %d: expected 0 group members when revoked, got %d", i, len(repo.members))
			}
		default:
			t.Fatalf("iter %d: expected strictly one winner, got acceptErr=%v revokeErr=%v", i, acceptErr, revokeErr)
		}
	}

	if acceptWins == 0 && revokeWins == 0 {
		t.Fatalf("expected at least one completed race")
	}
}

func TestConcurrentAcceptVsDecline(t *testing.T) {
	const iterations = 40
	for i := 0; i < iterations; i++ {
		repo := newRaceTestRepo()
		groupID := uuid.New()
		inviteeID := uuid.New()
		invID := uuid.New()
		token := "tok-" + uuid.NewString()

		repo.emails[inviteeID] = "budi@example.com"
		repo.invitations[invID] = Invitation{
			ID:           invID,
			GroupID:      groupID,
			InviteeEmail: "budi@example.com",
			Token:        token,
			Role:         "member",
			Status:       "pending",
			ExpiredAt:    time.Now().Add(time.Hour),
		}

		svc := NewService(repo, nil)
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)

		var acceptErr, declineErr error
		go func() {
			defer wg.Done()
			<-start
			_, acceptErr = svc.AcceptInvitationGroup(inviteeID, AcceptInvitationRequest{Token: token})
		}()
		go func() {
			defer wg.Done()
			<-start
			_, declineErr = svc.DeclineInvitationGroup(inviteeID, token)
		}()

		close(start)
		wg.Wait()

		if (acceptErr == nil) == (declineErr == nil) {
			t.Fatalf("iter %d: expected strictly one winner, got acceptErr=%v declineErr=%v", i, acceptErr, declineErr)
		}
		if acceptErr == nil && (repo.invitations[invID].Status != "accepted" || len(repo.members) != 1) {
			t.Fatalf("iter %d: inconsistent accepted state: status=%s members=%d", i, repo.invitations[invID].Status, len(repo.members))
		}
		if declineErr == nil && (repo.invitations[invID].Status != "declined" || len(repo.members) != 0) {
			t.Fatalf("iter %d: inconsistent declined state: status=%s members=%d", i, repo.invitations[invID].Status, len(repo.members))
		}
	}
}

func TestConcurrentDoubleAccept(t *testing.T) {
	const iterations = 40
	for i := 0; i < iterations; i++ {
		repo := newRaceTestRepo()
		groupID := uuid.New()
		inviteeID := uuid.New()
		invID := uuid.New()
		token := "tok-" + uuid.NewString()

		repo.emails[inviteeID] = "budi@example.com"
		repo.invitations[invID] = Invitation{
			ID:           invID,
			GroupID:      groupID,
			InviteeEmail: "budi@example.com",
			Token:        token,
			Role:         "member",
			Status:       "pending",
			ExpiredAt:    time.Now().Add(time.Hour),
		}

		svc := NewService(repo, nil)
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)

		errs := make([]error, 2)
		for g := 0; g < 2; g++ {
			idx := g
			go func() {
				defer wg.Done()
				<-start
				_, errs[idx] = svc.AcceptInvitationGroup(inviteeID, AcceptInvitationRequest{Token: token})
			}()
		}

		close(start)
		wg.Wait()

		successes := 0
		for _, err := range errs {
			if err == nil {
				successes++
			}
		}
		if successes != 1 || len(repo.members) != 1 || repo.invitations[invID].Status != "accepted" {
			t.Fatalf("iter %d: expected 1 success & 1 member, got successes=%d members=%d errs=%v", i, successes, len(repo.members), errs)
		}
	}
}
