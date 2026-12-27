package groups

import (
	"catatan-keuangan/modules/common"
	groupmembers "catatan-keuangan/modules/group_members"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Service interface {
	Create(userID uuid.UUID, groupRequest GroupRequest) (Group, error)
	FindByID(userID, ID uuid.UUID) (Group, error)
	FindGroupByUserID(userID uuid.UUID) ([]Group, error)
	Update(userID, ID uuid.UUID, req GroupUpdateRequest) (Group, error)
	Delete(userID, ID uuid.UUID) error
	RemoveMember(requesterID, groupID, targetUserID uuid.UUID) error
	CountGroupTransactions(groupIDs []uuid.UUID) (int64, error)
}

type Notifier interface {
	LookupGroupName(groupID uuid.UUID) string
	LookupActiveGroupMemberIDs(groupID uuid.UUID) []uuid.UUID
	NotifyGroupMemberRemoved(groupID, actorID, targetUserID uuid.UUID, groupName string)
	NotifyGroupDeleted(groupID, actorID uuid.UUID, groupName string, affectedUserIDs []uuid.UUID)
}

type service struct {
	repository Repository
	db         *gorm.DB
	notifier   Notifier
}

func NewService(repository Repository, db *gorm.DB) *service {
	return &service{
		repository: repository,
		db:         db,
	}
}

func (s *service) WithNotifier(n Notifier) *service {
	s.notifier = n
	return s
}

func (s *service) Create(userID uuid.UUID, groupRequest GroupRequest) (Group, error) {
	name := strings.TrimSpace(groupRequest.Name)
	groupType := strings.TrimSpace(groupRequest.Type)
	if name == "" || groupType == "" {
		return Group{}, errors.New("nama dan tipe grup wajib diisi")
	}

	periodStartDay := 1
	if groupRequest.PeriodStartDay != nil {
		if err := common.ValidatePeriodStartDay(*groupRequest.PeriodStartDay); err != nil {
			return Group{}, err
		}
		periodStartDay = *groupRequest.PeriodStartDay
	}

	var newGroup Group
	err := s.db.Transaction(func(tx *gorm.DB) error {
		group := Group{
			Name:           name,
			Type:           groupType,
			PeriodStartDay: periodStartDay,
		}
		txRepo := NewRepository(tx)
		createdGroup, err := txRepo.Create(group)
		if err != nil {
			return err
		}
		creatorMember := groupmembers.GroupMember{
			GroupID:  createdGroup.ID,
			UserID:   userID,
			Role:     "owner",
			JoinedAt: time.Now(),
			IsActive: true,
		}
		if err := tx.Create(&creatorMember).Error; err != nil {
			return err
		}
		loaded, err := txRepo.FindByID(createdGroup.ID)
		if err != nil {
			return err
		}
		newGroup = loaded
		return nil
	})
	return newGroup, err
}

func (s *service) FindByID(userID, ID uuid.UUID) (Group, error) {
	if err := common.EnsureGroupMember(s.db, ID, userID); err != nil {
		return Group{}, err
	}
	return s.repository.FindByID(ID)
}

func (s *service) FindGroupByUserID(userID uuid.UUID) ([]Group, error) {
	return s.repository.FindGroupByUserID(userID)
}

func (s *service) Update(userID, ID uuid.UUID, req GroupUpdateRequest) (Group, error) {
	if err := common.EnsureGroupAdmin(s.db, ID, userID); err != nil {
		return Group{}, err
	}
	name := strings.TrimSpace(req.Name)
	groupType := strings.TrimSpace(req.Type)
	if name == "" || groupType == "" {
		return Group{}, errors.New("nama dan tipe grup wajib diisi")
	}
	if req.PeriodStartDay != nil {
		if err := common.ValidatePeriodStartDay(*req.PeriodStartDay); err != nil {
			return Group{}, err
		}
	}
	if err := s.repository.Update(ID, name, groupType, req.PeriodStartDay); err != nil {
		return Group{}, err
	}
	return s.repository.FindByID(ID)
}

func (s *service) Delete(userID, ID uuid.UUID) error {
	if s.db != nil {
		if err := common.EnsureGroupOwner(s.db, ID, userID); err != nil {
			return err
		}
	} else {
		member, err := s.repository.FindActiveMember(ID, userID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrForbidden
			}
			return err
		}
		if member.Role != "owner" {
			return common.ErrForbidden
		}
	}

	var groupName string
	var affectedMemberIDs []uuid.UUID
	if s.notifier != nil {
		groupName = s.notifier.LookupGroupName(ID)
		affectedMemberIDs = s.notifier.LookupActiveGroupMemberIDs(ID)
	}

	if err := s.repository.Delete(ID); err != nil {
		return err
	}

	if s.notifier != nil {
		s.notifier.NotifyGroupDeleted(ID, userID, groupName, affectedMemberIDs)
	}
	return nil
}

func (s *service) RemoveMember(requesterID, groupID, targetUserID uuid.UUID) error {
	requester, err := s.repository.FindActiveMember(groupID, requesterID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return common.ErrForbidden
		}
		return err
	}

	target, err := s.repository.FindActiveMember(groupID, targetUserID)
	if err != nil {
		return err
	}

	if err := canRemoveMember(requester.Role, target.Role, requesterID == targetUserID); err != nil {
		return err
	}

	var groupName string
	if requesterID != targetUserID && s.notifier != nil {
		groupName = s.notifier.LookupGroupName(groupID)
	}

	if err := s.repository.DeactivateMember(groupID, targetUserID); err != nil {
		return err
	}

	if requesterID != targetUserID && s.notifier != nil {
		s.notifier.NotifyGroupMemberRemoved(groupID, requesterID, targetUserID, groupName)
	}
	return nil
}

func canRemoveMember(requesterRole, targetRole string, isSelf bool) error {
	if isSelf {
		if requesterRole == "owner" {
			return errors.New("owner grup tidak dapat keluar; hapus grup jika ingin membubarkan")
		}
		return nil
	}

	if requesterRole != "owner" && requesterRole != "admin" {
		return common.ErrForbidden
	}
	if targetRole == "owner" {
		return common.ErrForbidden
	}
	if requesterRole == "admin" && targetRole == "admin" {
		return common.ErrForbidden
	}
	return nil
}

func (s *service) CountGroupTransactions(groupIDs []uuid.UUID) (int64, error) {
	if len(groupIDs) == 0 {
		return 0, nil
	}
	var total int64
	if err := s.db.Table("transactions").
		Where("group_id IN ?", groupIDs).
		Where("scope = ?", "group").
		Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}
