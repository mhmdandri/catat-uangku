package invitations

import (
	"catatan-keuangan/modules/mailer"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

type spyInvitationMailer struct {
	calls      int
	lastParams mailer.GroupInvitationEmailParams
	err        error
}

func (m *spyInvitationMailer) SendGroupInvitation(_ context.Context, params mailer.GroupInvitationEmailParams) error {
	m.calls++
	m.lastParams = params
	return m.err
}

type spyInvitationNotifier struct {
	groupNames    map[uuid.UUID]string
	userNames     map[uuid.UUID]string
	invitedCalls  int
	acceptedCalls int
	declinedCalls int
	lastInvID     uuid.UUID
	lastInviterID uuid.UUID
	lastActorID   uuid.UUID
}

func (n *spyInvitationNotifier) LookupGroupName(groupID uuid.UUID) string {
	if v, ok := n.groupNames[groupID]; ok {
		return v
	}
	return "Grup"
}
func (n *spyInvitationNotifier) LookupUserName(userID uuid.UUID) string {
	if v, ok := n.userNames[userID]; ok {
		return v
	}
	return "User"
}
func (n *spyInvitationNotifier) NotifyGroupInvitation(invID, _, inviterID uuid.UUID, _, _, _, _, _ string, _ time.Time) {
	n.invitedCalls++
	n.lastInvID = invID
	n.lastInviterID = inviterID
}
func (n *spyInvitationNotifier) NotifyInvitationAccepted(invID, _, inviterID, accepterID uuid.UUID, _ string) {
	n.acceptedCalls++
	n.lastInvID = invID
	n.lastInviterID = inviterID
	n.lastActorID = accepterID
}
func (n *spyInvitationNotifier) NotifyInvitationDeclined(invID, _, inviterID, declinerID uuid.UUID) {
	n.declinedCalls++
	n.lastInvID = invID
	n.lastInviterID = inviterID
	n.lastActorID = declinerID
}

func TestSendInvitationHooks_EmailAndInAppAndBestEffortOnMailerFailure(t *testing.T) {
	repo := newRaceTestRepo()
	repo.yieldOnMut = false
	groupID := uuid.New()
	adminID := uuid.New()
	repo.admins[memberKey(groupID, adminID)] = true

	spyMail := &spyInvitationMailer{}
	spyNotif := &spyInvitationNotifier{
		groupNames: map[uuid.UUID]string{groupID: "Kas RT"},
		userNames:  map[uuid.UUID]string{adminID: "Andri"},
	}

	svc := NewService(repo, nil).WithMailer(spyMail).WithNotifier(spyNotif)

	res, err := svc.SendInvitationGroup(context.Background(), adminID, InvitationRequest{
		GroupID:      groupID,
		InviteeEmail: "Budi@Example.com",
		Role:         "member",
	})
	if err != nil {
		t.Fatalf("SendInvitationGroup failed: %v", err)
	}
	if !res.EmailSent {
		t.Fatalf("expected EmailSent=true")
	}
	if spyMail.calls != 1 || spyMail.lastParams.GroupName != "Kas RT" || spyMail.lastParams.InviterName != "Andri" {
		t.Fatalf("unexpected mailer params: %+v", spyMail.lastParams)
	}
	if spyNotif.invitedCalls != 1 {
		t.Fatalf("expected NotifyGroupInvitation to be called once, got %d", spyNotif.invitedCalls)
	}

	// Mailer failure must NOT fail invitation creation (best-effort)
	spyMail.err = errors.New("smtp timeout")
	res2, err := svc.SendInvitationGroup(context.Background(), adminID, InvitationRequest{
		GroupID:      groupID,
		InviteeEmail: "cindy@example.com",
		Role:         "admin",
	})
	if err != nil {
		t.Fatalf("expected SendInvitationGroup to succeed despite mailer error, got %v", err)
	}
	if res2.EmailSent {
		t.Fatalf("expected EmailSent=false when mailer fails")
	}
	if res2.Invitation.ID == uuid.Nil {
		t.Fatalf("expected created invitation ID")
	}
}

func TestAcceptAndDeclineInvitationTriggerNotifierHooks(t *testing.T) {
	repo := newRaceTestRepo()
	repo.yieldOnMut = false
	groupID := uuid.New()
	inviterID := uuid.New()
	accepterID := uuid.New()
	declinerID := uuid.New()

	repo.emails[accepterID] = "budi@example.com"
	repo.emails[declinerID] = "cindy@example.com"

	inv1 := Invitation{
		ID:            uuid.New(),
		GroupID:       groupID,
		InviterUserID: inviterID,
		InviteeEmail:  "budi@example.com",
		Token:         "tok-accept",
		Role:          "member",
		Status:        "pending",
		ExpiredAt:     time.Now().Add(time.Hour),
	}
	inv2 := Invitation{
		ID:            uuid.New(),
		GroupID:       groupID,
		InviterUserID: inviterID,
		InviteeEmail:  "cindy@example.com",
		Token:         "tok-decline",
		Role:          "member",
		Status:        "pending",
		ExpiredAt:     time.Now().Add(time.Hour),
	}
	repo.invitations[inv1.ID] = inv1
	repo.invitations[inv2.ID] = inv2

	spyNotif := &spyInvitationNotifier{}
	svc := NewService(repo, nil).WithNotifier(spyNotif)

	if _, err := svc.AcceptInvitationGroup(accepterID, AcceptInvitationRequest{Token: "tok-accept"}); err != nil {
		t.Fatalf("AcceptInvitationGroup failed: %v", err)
	}
	if spyNotif.acceptedCalls != 1 || spyNotif.lastInvID != inv1.ID || spyNotif.lastInviterID != inviterID || spyNotif.lastActorID != accepterID {
		t.Fatalf("unexpected accept notifier call: %+v", spyNotif)
	}

	if _, err := svc.DeclineInvitationGroup(declinerID, "tok-decline"); err != nil {
		t.Fatalf("DeclineInvitationGroup failed: %v", err)
	}
	if spyNotif.declinedCalls != 1 || spyNotif.lastInvID != inv2.ID || spyNotif.lastActorID != declinerID {
		t.Fatalf("unexpected decline notifier call: %+v", spyNotif)
	}
}

func TestPreviewByTokenSecurityAndStatusNormalization(t *testing.T) {
	repo := newRaceTestRepo()
	repo.yieldOnMut = false
	groupID := uuid.New()
	inviterID := uuid.New()
	targetUserID := uuid.New()
	otherUserID := uuid.New()

	repo.emails[targetUserID] = "budi@example.com"
	repo.emails[otherUserID] = "oranglain@example.com"

	activeInv := Invitation{
		ID:            uuid.New(),
		GroupID:       groupID,
		InviterUserID: inviterID,
		InviteeEmail:  "budi@example.com",
		Token:         "tok-preview-ok",
		Role:          "admin",
		Status:        "pending",
		ExpiredAt:     time.Now().Add(24 * time.Hour),
	}
	expiredInv := Invitation{
		ID:            uuid.New(),
		GroupID:       groupID,
		InviterUserID: inviterID,
		InviteeEmail:  "budi@example.com",
		Token:         "tok-preview-expired",
		Role:          "member",
		Status:        "pending",
		ExpiredAt:     time.Now().Add(-1 * time.Hour),
	}
	repo.invitations[activeInv.ID] = activeInv
	repo.invitations[expiredInv.ID] = expiredInv

	svc := NewService(repo, nil)

	// 1. Authorized user gets group name & details
	preview, err := svc.PreviewByToken(targetUserID, "tok-preview-ok", &groupID)
	if err != nil {
		t.Fatalf("PreviewByToken failed: %v", err)
	}
	if preview.GroupName != "Grup Test" || preview.Status != "pending" || preview.Role != "admin" {
		t.Fatalf("unexpected preview: %+v", preview)
	}

	// 2. Wrong user gets ErrForbidden with empty payload (no group info leak)
	leaked, err := svc.PreviewByToken(otherUserID, "tok-preview-ok", nil)
	if err == nil || leaked.GroupName != "" {
		t.Fatalf("expected ErrForbidden and empty group name, got err=%v leaked=%+v", err, leaked)
	}

	// 3. Expired pending invitation reports status "expired"
	expPreview, err := svc.PreviewByToken(targetUserID, "tok-preview-expired", nil)
	if err != nil {
		t.Fatalf("PreviewByToken expired failed: %v", err)
	}
	if expPreview.Status != "expired" {
		t.Fatalf("expected status expired, got %q", expPreview.Status)
	}
}
