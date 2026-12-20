package notifications

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
)

type GroupTransferNotifyParams struct {
	ActorUserID     uuid.UUID
	Title           string
	Amount          float64
	Currency        string
	FromGroupID     *uuid.UUID
	FromAccountName string
	ToGroupID       *uuid.UUID
	ToAccountName   string
	ExpenseTxID     uuid.UUID
	IncomeTxID      uuid.UUID
}

type GroupTransactionUpdatedParams struct {
	ActorUserID   uuid.UUID
	TransactionID uuid.UUID
	GroupID       uuid.UUID
	OldGroupID    *uuid.UUID
	Title         string
	OldTitle      string
	TxType        string
	Amount        float64
	OldAmount     float64
	Currency      string
}

type Service interface {
	List(userID uuid.UUID, unreadOnly bool, page, limit int) (PaginatedNotificationsResult, error)
	GetUnreadCount(userID uuid.UUID) (int64, error)
	MarkAsRead(userID, notificationID uuid.UUID) (NotificationResponse, error)
	MarkAllAsRead(userID uuid.UUID) (int64, error)
	Delete(userID, notificationID uuid.UUID) error

	LookupGroupName(groupID uuid.UUID) string
	LookupUserName(userID uuid.UUID) string
	LookupActiveGroupMemberIDs(groupID uuid.UUID) []uuid.UUID

	NotifyGroupInvitation(invID, groupID, inviterID uuid.UUID, groupName, inviterName, inviteeEmail, role, token string, expiredAt time.Time)
	SyncPendingInvitationNotifications(userID uuid.UUID, email string)
	NotifyInvitationAccepted(invID, groupID, inviterID, accepterID uuid.UUID, role string)
	NotifyInvitationDeclined(invID, groupID, inviterID, declinerID uuid.UUID)
	NotifyGroupTransactionCreated(groupID, txID, actorID uuid.UUID, title, txType string, amount float64, currency string)
	NotifyGroupTransferCreated(params GroupTransferNotifyParams)
	NotifyGroupTransactionUpdated(params GroupTransactionUpdatedParams)
	NotifyGroupTransactionDeleted(groupID, txID, actorID uuid.UUID, title, txType string, amount float64, currency string)
	NotifyGroupMemberRemoved(groupID, actorID, targetUserID uuid.UUID, groupName string)
	NotifyGroupDeleted(groupID, actorID uuid.UUID, groupName string, affectedUserIDs []uuid.UUID)
}

type service struct {
	repo Repository
	now  func() time.Time
}

func NewService(repo Repository) *service {
	return &service{
		repo: repo,
		now:  time.Now,
	}
}

func normalizePagination(page, limit int) (int, int) {
	if page < 1 {
		page = 1
	}
	if limit <= 0 {
		limit = 15
	}
	if limit > 50 {
		limit = 50
	}
	return page, limit
}

func (s *service) List(userID uuid.UUID, unreadOnly bool, page, limit int) (PaginatedNotificationsResult, error) {
	page, limit = normalizePagination(page, limit)

	items, total, err := s.repo.ListByUser(userID, unreadOnly, page, limit)
	if err != nil {
		return PaginatedNotificationsResult{}, err
	}
	unreadCount, err := s.repo.CountUnread(userID)
	if err != nil {
		return PaginatedNotificationsResult{}, err
	}

	invitationIDs := make([]uuid.UUID, 0)
	seenInv := make(map[uuid.UUID]struct{})
	for _, item := range items {
		if item.Type == TypeGroupInvitation && item.EntityID != nil && *item.EntityID != uuid.Nil {
			if _, ok := seenInv[*item.EntityID]; !ok {
				seenInv[*item.EntityID] = struct{}{}
				invitationIDs = append(invitationIDs, *item.EntityID)
			}
		}
	}

	var invStatuses map[uuid.UUID]InvitationStatusRow
	if len(invitationIDs) > 0 {
		statuses, stErr := s.repo.GetInvitationStatuses(invitationIDs)
		if stErr != nil {
			log.Printf("[notifications] gagal memuat status undangan untuk enrichment: %v", stErr)
		} else {
			invStatuses = statuses
		}
	}

	now := s.now()
	responses := make([]NotificationResponse, 0, len(items))
	for _, item := range items {
		meta := s.enrichMetadata(item, invStatuses, now)
		responses = append(responses, FormatNotificationResponse(item, meta))
	}

	totalPages := 0
	if total > 0 {
		totalPages = int((total + int64(limit) - 1) / int64(limit))
	}

	return PaginatedNotificationsResult{
		Data:        responses,
		UnreadCount: unreadCount,
		Pagination: NotificationPagination{
			Page:       page,
			Limit:      limit,
			TotalItems: total,
			TotalPages: totalPages,
		},
	}, nil
}

func (s *service) enrichMetadata(item Notification, invStatuses map[uuid.UUID]InvitationStatusRow, now time.Time) MetadataMap {
	meta := item.Metadata.Clone()
	if item.Type != TypeGroupInvitation || item.EntityID == nil || *item.EntityID == uuid.Nil {
		return meta
	}

	effectiveStatus := "deleted"
	if invStatuses != nil {
		if row, ok := invStatuses[*item.EntityID]; ok {
			effectiveStatus = row.Status
			if row.Status == "pending" && !row.ExpiredAt.After(now) {
				effectiveStatus = "expired"
			}
		}
	} else if existingStatus, ok := meta["invitation_status"].(string); ok && existingStatus != "" {
		effectiveStatus = existingStatus
	}

	meta["invitation_status"] = effectiveStatus
	if effectiveStatus != "pending" {
		delete(meta, "invitation_token")
	}
	return meta
}

func (s *service) GetUnreadCount(userID uuid.UUID) (int64, error) {
	return s.repo.CountUnread(userID)
}

func (s *service) MarkAsRead(userID, notificationID uuid.UUID) (NotificationResponse, error) {
	item, err := s.repo.MarkAsRead(userID, notificationID, s.now())
	if err != nil {
		return NotificationResponse{}, err
	}
	var invStatuses map[uuid.UUID]InvitationStatusRow
	if item.Type == TypeGroupInvitation && item.EntityID != nil && *item.EntityID != uuid.Nil {
		if statuses, stErr := s.repo.GetInvitationStatuses([]uuid.UUID{*item.EntityID}); stErr == nil {
			invStatuses = statuses
		}
	}
	meta := s.enrichMetadata(item, invStatuses, s.now())
	return FormatNotificationResponse(item, meta), nil
}

func (s *service) MarkAllAsRead(userID uuid.UUID) (int64, error) {
	return s.repo.MarkAllAsRead(userID, s.now())
}

func (s *service) Delete(userID, notificationID uuid.UUID) error {
	return s.repo.Delete(userID, notificationID)
}

func (s *service) LookupGroupName(groupID uuid.UUID) string {
	name, err := s.repo.GetGroupNameByID(groupID)
	if err != nil || strings.TrimSpace(name) == "" {
		return "Grup"
	}
	return name
}

func (s *service) LookupUserName(userID uuid.UUID) string {
	name, err := s.repo.GetUserNameByID(userID)
	if err != nil || strings.TrimSpace(name) == "" {
		return "Anggota"
	}
	return name
}

func (s *service) LookupActiveGroupMemberIDs(groupID uuid.UUID) []uuid.UUID {
	ids, err := s.repo.GetActiveGroupMemberIDs(groupID)
	if err != nil {
		log.Printf("[notifications] gagal memuat anggota grup %s: %v", groupID, err)
		return nil
	}
	return ids
}

func roleDisplayLabel(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "admin":
		return "Admin"
	case "owner":
		return "Owner"
	default:
		return "Member"
	}
}

func txTypeLabel(txType string) string {
	if strings.EqualFold(strings.TrimSpace(txType), "income") {
		return "pemasukan"
	}
	return "pengeluaran"
}

func strPtr(v string) *string {
	return &v
}

func uuidPtr(v uuid.UUID) *uuid.UUID {
	cp := v
	return &cp
}

func (s *service) NotifyGroupInvitation(
	invID, groupID, inviterID uuid.UUID,
	groupName, inviterName, inviteeEmail, role, token string,
	expiredAt time.Time,
) {
	targetUserID, found, err := s.repo.FindUserIDByEmail(inviteeEmail)
	if err != nil {
		log.Printf("[notifications] gagal mencari user penerima undangan %s: %v", invID, err)
		return
	}
	if !found || targetUserID == inviterID {
		return
	}

	if strings.TrimSpace(groupName) == "" {
		groupName = s.LookupGroupName(groupID)
	}
	if strings.TrimSpace(inviterName) == "" {
		inviterName = s.LookupUserName(inviterID)
	}

	notif := Notification{
		UserID:      targetUserID,
		ActorUserID: uuidPtr(inviterID),
		Type:        TypeGroupInvitation,
		Title:       "Undangan bergabung ke grup",
		Message:     fmt.Sprintf("%s mengundang Anda bergabung ke grup %s sebagai %s", inviterName, groupName, roleDisplayLabel(role)),
		GroupID:     uuidPtr(groupID),
		EntityType:  strPtr(EntityInvitation),
		EntityID:    uuidPtr(invID),
		Metadata: MetadataMap{
			"group_name":        groupName,
			"actor_name":        inviterName,
			"role":              role,
			"invitation_id":     invID.String(),
			"invitation_token":  token,
			"invitation_status": "pending",
			"expired_at":        expiredAt.Format(time.RFC3339),
		},
	}
	if err := s.repo.CreateBatch([]Notification{notif}); err != nil {
		log.Printf("[notifications] gagal membuat notifikasi undangan %s: %v", invID, err)
	}
}

func (s *service) SyncPendingInvitationNotifications(userID uuid.UUID, email string) {
	rows, err := s.repo.FindPendingInvitationsByEmail(email, s.now())
	if err != nil {
		log.Printf("[notifications] gagal sinkronisasi undangan tertunda untuk user %s: %v", userID, err)
		return
	}
	if len(rows) == 0 {
		return
	}

	batch := make([]Notification, 0, len(rows))
	for _, row := range rows {
		if row.InviterUserID == userID {
			continue
		}
		exists, existsErr := s.repo.ExistsForUserEntity(userID, EntityInvitation, row.ID)
		if existsErr != nil || exists {
			continue
		}
		groupName := strings.TrimSpace(row.GroupName)
		if groupName == "" {
			groupName = "Grup"
		}
		inviterName := strings.TrimSpace(row.InviterName)
		if inviterName == "" {
			inviterName = "Anggota"
		}
		batch = append(batch, Notification{
			UserID:      userID,
			ActorUserID: uuidPtr(row.InviterUserID),
			Type:        TypeGroupInvitation,
			Title:       "Undangan bergabung ke grup",
			Message:     fmt.Sprintf("%s mengundang Anda bergabung ke grup %s sebagai %s", inviterName, groupName, roleDisplayLabel(row.Role)),
			GroupID:     uuidPtr(row.GroupID),
			EntityType:  strPtr(EntityInvitation),
			EntityID:    uuidPtr(row.ID),
			Metadata: MetadataMap{
				"group_name":        groupName,
				"actor_name":        inviterName,
				"role":              row.Role,
				"invitation_id":     row.ID.String(),
				"invitation_token":  row.Token,
				"invitation_status": "pending",
				"expired_at":        row.ExpiredAt.Format(time.RFC3339),
			},
		})
	}

	if err := s.repo.CreateBatch(batch); err != nil {
		log.Printf("[notifications] gagal menyimpan sinkronisasi undangan user %s: %v", userID, err)
	}
}

func (s *service) NotifyInvitationAccepted(invID, groupID, inviterID, accepterID uuid.UUID, role string) {
	// Automatically mark the invitee's own invitation notification as read.
	if err := s.repo.MarkEntityAsRead(accepterID, EntityInvitation, invID, s.now()); err != nil {
		log.Printf("[notifications] gagal menandai notif undangan %s sebagai dibaca: %v", invID, err)
	}

	groupName := s.LookupGroupName(groupID)
	accepterName := s.LookupUserName(accepterID)
	memberIDs := s.LookupActiveGroupMemberIDs(groupID)

	batch := make([]Notification, 0, len(memberIDs)+1)

	// 1. Notify inviter with invitation_accepted (unless self).
	if inviterID != uuid.Nil && inviterID != accepterID {
		batch = append(batch, Notification{
			UserID:      inviterID,
			ActorUserID: uuidPtr(accepterID),
			Type:        TypeInvitationAccepted,
			Title:       "Undangan grup diterima",
			Message:     fmt.Sprintf("%s menerima undangan dan bergabung ke grup %s sebagai %s", accepterName, groupName, roleDisplayLabel(role)),
			GroupID:     uuidPtr(groupID),
			EntityType:  strPtr(EntityGroup),
			EntityID:    uuidPtr(groupID),
			Metadata: MetadataMap{
				"group_name":    groupName,
				"actor_name":    accepterName,
				"role":          role,
				"invitation_id": invID.String(),
			},
		})
	}

	// 2. Notify other active group members with group_member_joined (excluding accepter AND inviter to avoid duplicate alerts).
	seen := map[uuid.UUID]struct{}{
		accepterID: {},
		inviterID:  {},
	}
	for _, memberID := range memberIDs {
		if _, skip := seen[memberID]; skip {
			continue
		}
		seen[memberID] = struct{}{}
		batch = append(batch, Notification{
			UserID:      memberID,
			ActorUserID: uuidPtr(accepterID),
			Type:        TypeGroupMemberJoined,
			Title:       "Anggota baru bergabung",
			Message:     fmt.Sprintf("%s bergabung ke grup %s sebagai %s", accepterName, groupName, roleDisplayLabel(role)),
			GroupID:     uuidPtr(groupID),
			EntityType:  strPtr(EntityGroup),
			EntityID:    uuidPtr(groupID),
			Metadata: MetadataMap{
				"group_name": groupName,
				"actor_name": accepterName,
				"role":       role,
			},
		})
	}

	if err := s.repo.CreateBatch(batch); err != nil {
		log.Printf("[notifications] gagal membuat notif penerimaan undangan %s: %v", invID, err)
	}
}

func (s *service) NotifyInvitationDeclined(invID, groupID, inviterID, declinerID uuid.UUID) {
	if err := s.repo.MarkEntityAsRead(declinerID, EntityInvitation, invID, s.now()); err != nil {
		log.Printf("[notifications] gagal menandai notif undangan %s sebagai dibaca: %v", invID, err)
	}

	if inviterID == uuid.Nil || inviterID == declinerID {
		return
	}

	groupName := s.LookupGroupName(groupID)
	declinerName := s.LookupUserName(declinerID)

	notif := Notification{
		UserID:      inviterID,
		ActorUserID: uuidPtr(declinerID),
		Type:        TypeInvitationDeclined,
		Title:       "Undangan grup ditolak",
		Message:     fmt.Sprintf("%s menolak undangan untuk bergabung ke grup %s", declinerName, groupName),
		GroupID:     uuidPtr(groupID),
		EntityType:  strPtr(EntityGroup),
		EntityID:    uuidPtr(groupID),
		Metadata: MetadataMap{
			"group_name":    groupName,
			"actor_name":    declinerName,
			"invitation_id": invID.String(),
		},
	}
	if err := s.repo.CreateBatch([]Notification{notif}); err != nil {
		log.Printf("[notifications] gagal membuat notif penolakan undangan %s: %v", invID, err)
	}
}

func (s *service) NotifyGroupTransactionCreated(groupID, txID, actorID uuid.UUID, title, txType string, amount float64, currency string) {
	memberIDs := s.LookupActiveGroupMemberIDs(groupID)
	if len(memberIDs) == 0 {
		return
	}

	groupName := s.LookupGroupName(groupID)
	actorName := s.LookupUserName(actorID)
	formattedAmount := FormatAmount(amount, currency)
	typeLabel := txTypeLabel(txType)

	batch := make([]Notification, 0, len(memberIDs))
	seen := map[uuid.UUID]struct{}{actorID: {}}
	for _, memberID := range memberIDs {
		if _, skip := seen[memberID]; skip {
			continue
		}
		seen[memberID] = struct{}{}
		batch = append(batch, Notification{
			UserID:      memberID,
			ActorUserID: uuidPtr(actorID),
			Type:        TypeGroupTransactionCreated,
			Title:       "Transaksi grup baru",
			Message:     fmt.Sprintf("%s mencatat %s \"%s\" sebesar %s di grup %s", actorName, typeLabel, strings.TrimSpace(title), formattedAmount, groupName),
			GroupID:     uuidPtr(groupID),
			EntityType:  strPtr(EntityTransaction),
			EntityID:    uuidPtr(txID),
			Metadata: MetadataMap{
				"group_name":        groupName,
				"actor_name":        actorName,
				"transaction_id":    txID.String(),
				"transaction_title": strings.TrimSpace(title),
				"transaction_type":  txType,
				"amount":            amount,
				"currency":          currency,
				"is_transfer":       false,
			},
		})
	}

	if err := s.repo.CreateBatch(batch); err != nil {
		log.Printf("[notifications] gagal membuat notif transaksi baru grup %s: %v", groupID, err)
	}
}

func (s *service) NotifyGroupTransferCreated(params GroupTransferNotifyParams) {
	if params.FromGroupID == nil && params.ToGroupID == nil {
		return
	}

	actorName := s.LookupUserName(params.ActorUserID)
	formattedAmount := FormatAmount(params.Amount, params.Currency)
	title := strings.TrimSpace(params.Title)

	// Case 1: Transfer within the exact same group -> 1 deduplicated notification per active member.
	if params.FromGroupID != nil && params.ToGroupID != nil && *params.FromGroupID == *params.ToGroupID {
		groupID := *params.FromGroupID
		groupName := s.LookupGroupName(groupID)
		members := s.LookupActiveGroupMemberIDs(groupID)
		batch := make([]Notification, 0, len(members))
		seen := map[uuid.UUID]struct{}{params.ActorUserID: {}}
		for _, memberID := range members {
			if _, skip := seen[memberID]; skip {
				continue
			}
			seen[memberID] = struct{}{}
			batch = append(batch, Notification{
				UserID:      memberID,
				ActorUserID: uuidPtr(params.ActorUserID),
				Type:        TypeGroupTransactionCreated,
				Title:       "Transfer grup baru",
				Message:     fmt.Sprintf("%s mentransfer %s dari %s ke %s di grup %s (%s)", actorName, formattedAmount, params.FromAccountName, params.ToAccountName, groupName, title),
				GroupID:     uuidPtr(groupID),
				EntityType:  strPtr(EntityTransaction),
				EntityID:    uuidPtr(params.ExpenseTxID),
				Metadata: MetadataMap{
					"group_name":        groupName,
					"actor_name":        actorName,
					"transaction_id":    params.ExpenseTxID.String(),
					"transaction_title": title,
					"transaction_type":  "transfer",
					"amount":            params.Amount,
					"currency":          params.Currency,
					"is_transfer":       true,
					"from_account_name": params.FromAccountName,
					"to_account_name":   params.ToAccountName,
				},
			})
		}
		if err := s.repo.CreateBatch(batch); err != nil {
			log.Printf("[notifications] gagal membuat notif transfer internal grup %s: %v", groupID, err)
		}
		return
	}

	// Case 2: Personal -> Group, Group -> Personal, or Group A -> Group B.
	// Deduplicate by recipient user ID so members belonging to both Group A and Group B only receive 1 combined notification.
	var fromGroupName, toGroupName string
	fromMembers := make(map[uuid.UUID]struct{})
	toMembers := make(map[uuid.UUID]struct{})

	if params.FromGroupID != nil {
		fromGroupName = s.LookupGroupName(*params.FromGroupID)
		for _, id := range s.LookupActiveGroupMemberIDs(*params.FromGroupID) {
			if id != params.ActorUserID {
				fromMembers[id] = struct{}{}
			}
		}
	}
	if params.ToGroupID != nil {
		toGroupName = s.LookupGroupName(*params.ToGroupID)
		for _, id := range s.LookupActiveGroupMemberIDs(*params.ToGroupID) {
			if id != params.ActorUserID {
				toMembers[id] = struct{}{}
			}
		}
	}

	allRecipients := make(map[uuid.UUID]struct{}, len(fromMembers)+len(toMembers))
	for id := range fromMembers {
		allRecipients[id] = struct{}{}
	}
	for id := range toMembers {
		allRecipients[id] = struct{}{}
	}
	if len(allRecipients) == 0 {
		return
	}

	batch := make([]Notification, 0, len(allRecipients))
	for recipientID := range allRecipients {
		_, inFrom := fromMembers[recipientID]
		_, inTo := toMembers[recipientID]

		switch {
		case inFrom && inTo && params.FromGroupID != nil && params.ToGroupID != nil:
			batch = append(batch, Notification{
				UserID:      recipientID,
				ActorUserID: uuidPtr(params.ActorUserID),
				Type:        TypeGroupTransactionCreated,
				Title:       "Transfer antar grup",
				Message:     fmt.Sprintf("%s mentransfer %s dari grup %s (%s) ke grup %s (%s) — %s", actorName, formattedAmount, fromGroupName, params.FromAccountName, toGroupName, params.ToAccountName, title),
				GroupID:     uuidPtr(*params.ToGroupID),
				EntityType:  strPtr(EntityTransaction),
				EntityID:    uuidPtr(params.IncomeTxID),
				Metadata: MetadataMap{
					"group_name":        toGroupName,
					"from_group_name":   fromGroupName,
					"actor_name":        actorName,
					"transaction_id":    params.IncomeTxID.String(),
					"transaction_title": title,
					"transaction_type":  "transfer",
					"amount":            params.Amount,
					"currency":          params.Currency,
					"is_transfer":       true,
					"from_account_name": params.FromAccountName,
					"to_account_name":   params.ToAccountName,
				},
			})
		case inFrom && params.FromGroupID != nil:
			batch = append(batch, Notification{
				UserID:      recipientID,
				ActorUserID: uuidPtr(params.ActorUserID),
				Type:        TypeGroupTransactionCreated,
				Title:       "Transfer keluar grup",
				Message:     fmt.Sprintf("%s mentransfer %s keluar dari rekening %s di grup %s (%s)", actorName, formattedAmount, params.FromAccountName, fromGroupName, title),
				GroupID:     uuidPtr(*params.FromGroupID),
				EntityType:  strPtr(EntityTransaction),
				EntityID:    uuidPtr(params.ExpenseTxID),
				Metadata: MetadataMap{
					"group_name":        fromGroupName,
					"actor_name":        actorName,
					"transaction_id":    params.ExpenseTxID.String(),
					"transaction_title": title,
					"transaction_type":  "expense",
					"amount":            params.Amount,
					"currency":          params.Currency,
					"is_transfer":       true,
					"from_account_name": params.FromAccountName,
					"to_account_name":   params.ToAccountName,
				},
			})
		case inTo && params.ToGroupID != nil:
			batch = append(batch, Notification{
				UserID:      recipientID,
				ActorUserID: uuidPtr(params.ActorUserID),
				Type:        TypeGroupTransactionCreated,
				Title:       "Transfer masuk grup",
				Message:     fmt.Sprintf("%s mentransfer %s masuk ke rekening %s di grup %s (%s)", actorName, formattedAmount, params.ToAccountName, toGroupName, title),
				GroupID:     uuidPtr(*params.ToGroupID),
				EntityType:  strPtr(EntityTransaction),
				EntityID:    uuidPtr(params.IncomeTxID),
				Metadata: MetadataMap{
					"group_name":        toGroupName,
					"actor_name":        actorName,
					"transaction_id":    params.IncomeTxID.String(),
					"transaction_title": title,
					"transaction_type":  "income",
					"amount":            params.Amount,
					"currency":          params.Currency,
					"is_transfer":       true,
					"from_account_name": params.FromAccountName,
					"to_account_name":   params.ToAccountName,
				},
			})
		}
	}

	if err := s.repo.CreateBatch(batch); err != nil {
		log.Printf("[notifications] gagal membuat notif transfer grup: %v", err)
	}
}

func (s *service) NotifyGroupTransactionUpdated(params GroupTransactionUpdatedParams) {
	actorName := s.LookupUserName(params.ActorUserID)
	formattedAmount := FormatAmount(params.Amount, params.Currency)
	title := strings.TrimSpace(params.Title)

	// Notify current group members if transaction belongs to a group.
	if params.GroupID != uuid.Nil {
		groupName := s.LookupGroupName(params.GroupID)
		members := s.LookupActiveGroupMemberIDs(params.GroupID)
		batch := make([]Notification, 0, len(members))
		seen := map[uuid.UUID]struct{}{params.ActorUserID: {}}
		for _, memberID := range members {
			if _, skip := seen[memberID]; skip {
				continue
			}
			seen[memberID] = struct{}{}
			batch = append(batch, Notification{
				UserID:      memberID,
				ActorUserID: uuidPtr(params.ActorUserID),
				Type:        TypeGroupTransactionUpdated,
				Title:       "Transaksi grup diubah",
				Message:     fmt.Sprintf("%s mengubah transaksi \"%s\" (%s) di grup %s", actorName, title, formattedAmount, groupName),
				GroupID:     uuidPtr(params.GroupID),
				EntityType:  strPtr(EntityTransaction),
				EntityID:    uuidPtr(params.TransactionID),
				Metadata: MetadataMap{
					"group_name":        groupName,
					"actor_name":        actorName,
					"transaction_id":    params.TransactionID.String(),
					"transaction_title": title,
					"old_title":         strings.TrimSpace(params.OldTitle),
					"transaction_type":  params.TxType,
					"amount":            params.Amount,
					"old_amount":        params.OldAmount,
					"currency":          params.Currency,
				},
			})
		}
		if err := s.repo.CreateBatch(batch); err != nil {
			log.Printf("[notifications] gagal membuat notif ubah transaksi grup %s: %v", params.GroupID, err)
		}
	}

	// Edge case: if transaction was moved out of an old group into another group/personal, notify old group members too.
	if params.OldGroupID != nil && *params.OldGroupID != uuid.Nil && *params.OldGroupID != params.GroupID {
		oldGroupName := s.LookupGroupName(*params.OldGroupID)
		oldMembers := s.LookupActiveGroupMemberIDs(*params.OldGroupID)
		batch := make([]Notification, 0, len(oldMembers))
		seen := map[uuid.UUID]struct{}{params.ActorUserID: {}}
		for _, memberID := range oldMembers {
			if _, skip := seen[memberID]; skip {
				continue
			}
			seen[memberID] = struct{}{}
			batch = append(batch, Notification{
				UserID:      memberID,
				ActorUserID: uuidPtr(params.ActorUserID),
				Type:        TypeGroupTransactionUpdated,
				Title:       "Transaksi grup diubah",
				Message:     fmt.Sprintf("%s memindahkan transaksi \"%s\" dari grup %s", actorName, strings.TrimSpace(params.OldTitle), oldGroupName),
				GroupID:     uuidPtr(*params.OldGroupID),
				EntityType:  strPtr(EntityTransaction),
				EntityID:    uuidPtr(params.TransactionID),
				Metadata: MetadataMap{
					"group_name":        oldGroupName,
					"actor_name":        actorName,
					"transaction_id":    params.TransactionID.String(),
					"transaction_title": strings.TrimSpace(params.OldTitle),
					"amount":            params.OldAmount,
					"currency":          params.Currency,
				},
			})
		}
		if err := s.repo.CreateBatch(batch); err != nil {
			log.Printf("[notifications] gagal membuat notif pindah transaksi grup lama %s: %v", *params.OldGroupID, err)
		}
	}
}

func (s *service) NotifyGroupTransactionDeleted(groupID, txID, actorID uuid.UUID, title, txType string, amount float64, currency string) {
	memberIDs := s.LookupActiveGroupMemberIDs(groupID)
	if len(memberIDs) == 0 {
		return
	}

	groupName := s.LookupGroupName(groupID)
	actorName := s.LookupUserName(actorID)
	formattedAmount := FormatAmount(amount, currency)

	batch := make([]Notification, 0, len(memberIDs))
	seen := map[uuid.UUID]struct{}{actorID: {}}
	for _, memberID := range memberIDs {
		if _, skip := seen[memberID]; skip {
			continue
		}
		seen[memberID] = struct{}{}
		batch = append(batch, Notification{
			UserID:      memberID,
			ActorUserID: uuidPtr(actorID),
			Type:        TypeGroupTransactionDeleted,
			Title:       "Transaksi grup dihapus",
			Message:     fmt.Sprintf("%s menghapus transaksi \"%s\" (%s) di grup %s", actorName, strings.TrimSpace(title), formattedAmount, groupName),
			GroupID:     uuidPtr(groupID),
			EntityType:  strPtr(EntityTransaction),
			EntityID:    uuidPtr(txID),
			Metadata: MetadataMap{
				"group_name":        groupName,
				"actor_name":        actorName,
				"transaction_id":    txID.String(),
				"transaction_title": strings.TrimSpace(title),
				"transaction_type":  txType,
				"amount":            amount,
				"currency":          currency,
			},
		})
	}

	if err := s.repo.CreateBatch(batch); err != nil {
		log.Printf("[notifications] gagal membuat notif hapus transaksi grup %s: %v", groupID, err)
	}
}

func (s *service) NotifyGroupMemberRemoved(groupID, actorID, targetUserID uuid.UUID, groupName string) {
	if targetUserID == uuid.Nil || targetUserID == actorID {
		return
	}
	if strings.TrimSpace(groupName) == "" {
		groupName = s.LookupGroupName(groupID)
	}
	actorName := s.LookupUserName(actorID)

	notif := Notification{
		UserID:      targetUserID,
		ActorUserID: uuidPtr(actorID),
		Type:        TypeGroupMemberRemoved,
		Title:       "Anda dikeluarkan dari grup",
		Message:     fmt.Sprintf("%s mengeluarkan Anda dari grup %s", actorName, groupName),
		GroupID:     uuidPtr(groupID),
		EntityType:  strPtr(EntityGroup),
		EntityID:    uuidPtr(groupID),
		Metadata: MetadataMap{
			"group_name": groupName,
			"actor_name": actorName,
		},
	}
	if err := s.repo.CreateBatch([]Notification{notif}); err != nil {
		log.Printf("[notifications] gagal membuat notif pengeluaran anggota grup %s: %v", groupID, err)
	}
}

func (s *service) NotifyGroupDeleted(groupID, actorID uuid.UUID, groupName string, affectedUserIDs []uuid.UUID) {
	if len(affectedUserIDs) == 0 {
		return
	}
	if strings.TrimSpace(groupName) == "" {
		groupName = "Grup"
	}
	actorName := s.LookupUserName(actorID)

	batch := make([]Notification, 0, len(affectedUserIDs))
	seen := map[uuid.UUID]struct{}{actorID: {}}
	for _, memberID := range affectedUserIDs {
		if memberID == uuid.Nil {
			continue
		}
		if _, skip := seen[memberID]; skip {
			continue
		}
		seen[memberID] = struct{}{}
		batch = append(batch, Notification{
			UserID:      memberID,
			ActorUserID: uuidPtr(actorID),
			Type:        TypeGroupDeleted,
			Title:       "Grup telah dihapus",
			Message:     fmt.Sprintf("%s menghapus grup %s", actorName, groupName),
			GroupID:     uuidPtr(groupID),
			EntityType:  strPtr(EntityGroup),
			EntityID:    uuidPtr(groupID),
			Metadata: MetadataMap{
				"group_name": groupName,
				"actor_name": actorName,
			},
		})
	}
	if err := s.repo.CreateBatch(batch); err != nil {
		log.Printf("[notifications] gagal membuat notif hapus grup %s: %v", groupID, err)
	}
}
