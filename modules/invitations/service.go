package invitations

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"catatan-keuangan/modules/common"
	groupmembers "catatan-keuangan/modules/group_members"
	"catatan-keuangan/modules/mailer"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Notifier interface {
	LookupGroupName(groupID uuid.UUID) string
	LookupUserName(userID uuid.UUID) string
	NotifyGroupInvitation(invID, groupID, inviterID uuid.UUID, groupName, inviterName, inviteeEmail, role, token string, expiredAt time.Time)
	NotifyInvitationAccepted(invID, groupID, inviterID, accepterID uuid.UUID, role string)
	NotifyInvitationDeclined(invID, groupID, inviterID, declinerID uuid.UUID)
}

type SendInvitationResult struct {
	Invitation Invitation
	EmailSent  bool
}

type Service interface {
	SendInvitationGroup(ctx context.Context, userID uuid.UUID, invitationRequest InvitationRequest) (SendInvitationResult, error)
	AcceptInvitationGroup(userID uuid.UUID, acceptRequest AcceptInvitationRequest) (Invitation, error)
	DeclineInvitationGroup(userID uuid.UUID, token string) (Invitation, error)
	RevokeInvitation(userID, invitationID uuid.UUID) error
	GetPendingForUser(userID uuid.UUID) ([]PendingInvitationResponse, error)
	GetPendingByGroup(userID, groupID uuid.UUID) ([]Invitation, error)
	PreviewByToken(userID uuid.UUID, rawToken string, expectedGroupID *uuid.UUID) (InvitationPreviewResponse, error)
}

type service struct {
	repository Repository
	db         *gorm.DB
	mailer     mailer.GroupInvitationMailer
	notifier   Notifier
}

func NewService(repository Repository, db *gorm.DB) *service {
	return &service{repository: repository, db: db}
}

func (s *service) WithMailer(m mailer.GroupInvitationMailer) *service {
	s.mailer = m
	return s
}

func (s *service) WithNotifier(n Notifier) *service {
	s.notifier = n
	return s
}

func (s *service) SendInvitationGroup(ctx context.Context, userID uuid.UUID, invitationRequest InvitationRequest) (SendInvitationResult, error) {
	if s.db != nil {
		if err := common.EnsureGroupAdmin(s.db, invitationRequest.GroupID, userID); err != nil {
			return SendInvitationResult{}, err
		}
	} else {
		if err := s.repository.EnsureGroupAdmin(invitationRequest.GroupID, userID); err != nil {
			return SendInvitationResult{}, err
		}
	}

	inviteeEmail := strings.TrimSpace(strings.ToLower(invitationRequest.InviteeEmail))
	if inviteeEmail == "" {
		return SendInvitationResult{}, errors.New("email undangan wajib diisi")
	}

	alreadyMember, err := s.repository.IsEmailAlreadyMember(invitationRequest.GroupID, inviteeEmail)
	if err != nil {
		return SendInvitationResult{}, err
	}
	if alreadyMember {
		return SendInvitationResult{}, ErrInviteeAlreadyMember
	}

	if _, err := s.repository.FindActivePendingByGroupAndEmail(invitationRequest.GroupID, inviteeEmail); err == nil {
		return SendInvitationResult{}, ErrDuplicatePendingInvitation
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return SendInvitationResult{}, err
	}

	token := uuid.New().String()
	expired := time.Now().Add(48 * time.Hour)

	invitation := Invitation{
		GroupID:       invitationRequest.GroupID,
		InviterUserID: userID,
		InviteeEmail:  inviteeEmail,
		Token:         token,
		Role:          invitationRequest.Role,
		Status:        "pending",
		ExpiredAt:     expired,
	}
	created, err := s.repository.SendInvitationGroup(invitation)
	if err != nil {
		return SendInvitationResult{}, err
	}

	groupName := "Grup"
	inviterName := "Seseorang"
	if s.notifier != nil {
		groupName = s.notifier.LookupGroupName(created.GroupID)
		inviterName = s.notifier.LookupUserName(userID)
		s.notifier.NotifyGroupInvitation(
			created.ID,
			created.GroupID,
			userID,
			groupName,
			inviterName,
			created.InviteeEmail,
			created.Role,
			created.Token,
			created.ExpiredAt,
		)
	}

	emailSent := false
	if s.mailer != nil {
		if ctx == nil {
			ctx = context.Background()
		}
		mailCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		sendErr := s.mailer.SendGroupInvitation(mailCtx, mailer.GroupInvitationEmailParams{
			ToEmail:        created.InviteeEmail,
			GroupName:      groupName,
			InviterName:    inviterName,
			Role:           created.Role,
			InviteURL:      mailer.BuildGroupInvitationURL(created.Token, created.GroupID.String()),
			Token:          created.Token,
			ExpiresAt:      created.ExpiredAt,
			ExpiresInHours: 48,
		})
		if sendErr == nil {
			emailSent = true
		} else if !errors.Is(sendErr, mailer.ErrMailerNotConfigured) {
			// Never log raw token or invitee PII.
			log.Printf("[invitations] gagal mengirim email undangan invitation_id=%s group_id=%s: %v", created.ID, created.GroupID, sendErr)
		}
	}

	return SendInvitationResult{
		Invitation: created,
		EmailSent:  emailSent,
	}, nil
}

func (s *service) AcceptInvitationGroup(userID uuid.UUID, acceptRequest AcceptInvitationRequest) (Invitation, error) {
	token := strings.TrimSpace(acceptRequest.Token)
	if token == "" {
		return Invitation{}, errors.New("token undangan wajib diisi")
	}
	invitation, err := s.repository.FindByToken(token)
	if err != nil {
		return Invitation{}, err
	}

	email, err := s.repository.GetUserEmailByID(userID)
	if err != nil {
		return Invitation{}, err
	}

	if err := validatePendingInvitation(invitation, acceptRequest.GroupID, email, time.Now()); err != nil {
		return Invitation{}, err
	}

	memberExists, err := s.repository.IsUserAlreadyMember(invitation.GroupID, userID)
	if err != nil {
		return Invitation{}, err
	}
	if memberExists {
		return Invitation{}, ErrAlreadyGroupMember
	}

	member := groupmembers.GroupMember{
		GroupID:  invitation.GroupID,
		UserID:   userID,
		Role:     invitation.Role,
		JoinedAt: time.Now(),
		IsActive: true,
	}
	accepted, err := s.repository.AcceptInvitationGroup(invitation, member)
	if err != nil {
		return Invitation{}, err
	}
	if s.notifier != nil {
		s.notifier.NotifyInvitationAccepted(accepted.ID, accepted.GroupID, accepted.InviterUserID, userID, accepted.Role)
	}
	return accepted, nil
}

func (s *service) DeclineInvitationGroup(userID uuid.UUID, rawToken string) (Invitation, error) {
	token := strings.TrimSpace(rawToken)
	if token == "" {
		return Invitation{}, errors.New("token undangan wajib diisi")
	}
	invitation, err := s.repository.FindByToken(token)
	if err != nil {
		return Invitation{}, err
	}

	email, err := s.repository.GetUserEmailByID(userID)
	if err != nil {
		return Invitation{}, err
	}

	if err := validatePendingInvitation(invitation, nil, email, time.Now()); err != nil {
		return Invitation{}, err
	}

	declined, err := s.repository.UpdateStatusIfPending(invitation.ID, "declined", true)
	if err != nil {
		return Invitation{}, err
	}
	if s.notifier != nil {
		s.notifier.NotifyInvitationDeclined(declined.ID, declined.GroupID, declined.InviterUserID, userID)
	}
	return declined, nil
}

func (s *service) RevokeInvitation(userID, invitationID uuid.UUID) error {
	invitation, err := s.repository.FindByID(invitationID)
	if err != nil {
		return err
	}
	if err := s.repository.EnsureGroupAdmin(invitation.GroupID, userID); err != nil {
		return err
	}
	if invitation.Status != "pending" {
		return ErrInvitationNotPending
	}
	_, err = s.repository.UpdateStatusIfPending(invitation.ID, "revoked", false)
	return err
}

func (s *service) GetPendingForUser(userID uuid.UUID) ([]PendingInvitationResponse, error) {
	email, err := s.repository.GetUserEmailByID(userID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(email) == "" {
		return []PendingInvitationResponse{}, nil
	}
	list, err := s.repository.FindPendingByEmail(email)
	if err != nil {
		return nil, err
	}
	if list == nil {
		return []PendingInvitationResponse{}, nil
	}
	return list, nil
}

func (s *service) GetPendingByGroup(userID, groupID uuid.UUID) ([]Invitation, error) {
	if err := common.EnsureGroupAdmin(s.db, groupID, userID); err != nil {
		return nil, err
	}
	list, err := s.repository.FindPendingByGroupID(groupID)
	if err != nil {
		return nil, err
	}
	if list == nil {
		return []Invitation{}, nil
	}
	return list, nil
}

func (s *service) PreviewByToken(userID uuid.UUID, rawToken string, expectedGroupID *uuid.UUID) (InvitationPreviewResponse, error) {
	token := strings.TrimSpace(rawToken)
	if token == "" {
		return InvitationPreviewResponse{}, errors.New("token undangan wajib diisi")
	}

	preview, err := s.repository.FindPreviewByToken(token)
	if err != nil {
		return InvitationPreviewResponse{}, err
	}

	email, err := s.repository.GetUserEmailByID(userID)
	if err != nil {
		return InvitationPreviewResponse{}, err
	}
	if strings.TrimSpace(email) == "" || !strings.EqualFold(strings.TrimSpace(email), preview.InviteeEmail) {
		return InvitationPreviewResponse{}, common.ErrForbidden
	}

	if expectedGroupID != nil && *expectedGroupID != uuid.Nil && preview.GroupID != *expectedGroupID {
		return InvitationPreviewResponse{}, errors.New("invitation invalid")
	}

	if preview.Status == "pending" && !preview.ExpiredAt.After(time.Now()) {
		preview.Status = "expired"
	}

	return preview, nil
}

func validatePendingInvitation(inv Invitation, expectedGroupID *uuid.UUID, userEmail string, now time.Time) error {
	if expectedGroupID != nil && *expectedGroupID != uuid.Nil && inv.GroupID != *expectedGroupID {
		return errors.New("invitation invalid")
	}
	if inv.Status != "pending" {
		return errors.New("invitation invalid")
	}
	if now.After(inv.ExpiredAt) {
		return errors.New("invitation expired")
	}
	if strings.TrimSpace(userEmail) == "" || !strings.EqualFold(strings.TrimSpace(userEmail), inv.InviteeEmail) {
		return common.ErrForbidden
	}
	return nil
}
