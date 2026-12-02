package invitations

import (
	"errors"
	"strings"
	"time"

	"catatan-keuangan/modules/common"
	groupmembers "catatan-keuangan/modules/group_members"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Service interface {
	SendInvitationGroup(userID uuid.UUID, invitationRequest InvitationRequest) (Invitation, error)
	AcceptInvitationGroup(userID uuid.UUID, acceptRequest AcceptInvitationRequest) (Invitation, error)
	DeclineInvitationGroup(userID uuid.UUID, token string) (Invitation, error)
	RevokeInvitation(userID, invitationID uuid.UUID) error
	GetPendingForUser(userID uuid.UUID) ([]PendingInvitationResponse, error)
	GetPendingByGroup(userID, groupID uuid.UUID) ([]Invitation, error)
}

type service struct {
	repository Repository
	db         *gorm.DB
}

func NewService(repository Repository, db *gorm.DB) *service {
	return &service{repository: repository, db: db}
}

func (s *service) SendInvitationGroup(userID uuid.UUID, invitationRequest InvitationRequest) (Invitation, error) {
	if err := common.EnsureGroupAdmin(s.db, invitationRequest.GroupID, userID); err != nil {
		return Invitation{}, err
	}

	inviteeEmail := strings.TrimSpace(strings.ToLower(invitationRequest.InviteeEmail))
	if inviteeEmail == "" {
		return Invitation{}, errors.New("email undangan wajib diisi")
	}

	alreadyMember, err := s.repository.IsEmailAlreadyMember(invitationRequest.GroupID, inviteeEmail)
	if err != nil {
		return Invitation{}, err
	}
	if alreadyMember {
		return Invitation{}, errors.New("user dengan email tersebut sudah menjadi anggota grup")
	}

	if _, err := s.repository.FindActivePendingByGroupAndEmail(invitationRequest.GroupID, inviteeEmail); err == nil {
		return Invitation{}, errors.New("undangan aktif untuk email ini sudah dikirim")
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return Invitation{}, err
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
	return s.repository.SendInvitationGroup(invitation)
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
		return Invitation{}, errors.New("user already joined this group")
	}

	invitation.Status = "accepted"
	member := groupmembers.GroupMember{
		GroupID:  invitation.GroupID,
		UserID:   userID,
		Role:     invitation.Role,
		JoinedAt: time.Now(),
		IsActive: true,
	}
	return s.repository.AcceptInvitationGroup(invitation, member)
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

	return s.repository.UpdateStatus(invitation.ID, "declined")
}

func (s *service) RevokeInvitation(userID, invitationID uuid.UUID) error {
	invitation, err := s.repository.FindByID(invitationID)
	if err != nil {
		return err
	}
	if err := common.EnsureGroupAdmin(s.db, invitation.GroupID, userID); err != nil {
		return err
	}
	if invitation.Status != "pending" {
		return errors.New("undangan tidak dalam status pending")
	}
	_, err = s.repository.UpdateStatus(invitation.ID, "revoked")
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
