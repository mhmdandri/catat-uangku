package splitbills

import (
	"catatan-keuangan/modules/assistant"
	"catatan-keuangan/modules/common"
	"catatan-keuangan/modules/transactions"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func generatePaymentToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func formatIDR(amount float64) string {
	rounded := int64(amount + 0.5)
	if rounded < 0 {
		rounded = -rounded
	}
	s := fmt.Sprintf("%d", rounded)
	var b strings.Builder
	n := len(s)
	for i := 0; i < n; i++ {
		if i > 0 && (n-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteByte(s[i])
	}
	return "Rp" + b.String()
}

var (
	ErrNotFound       = errors.New("split bill tidak ditemukan")
	ErrAlreadySettled = errors.New("bagian ini sudah ditandai lunas")
	ErrLinkExpired    = errors.New("link konfirmasi sudah kedaluwarsa atau sudah digunakan")
)

type Service interface {
	Create(userID uuid.UUID, req CreateSplitBillRequest) (SplitBillResponse, error)
	List(userID uuid.UUID, statusFilter string) ([]SplitBillResponse, error)
	GetByID(userID, billID uuid.UUID) (SplitBillResponse, error)
	Summary(userID uuid.UUID) (SplitBillSummaryResponse, error)
	SettleShare(userID, shareID uuid.UUID, req SettleShareRequest) (SplitBillResponse, error)
	Delete(userID, billID uuid.UUID) error
	GetSharePaymentLinkToken(userID, shareID uuid.UUID) (string, error)
	GetPublicShareByToken(token string) (PublicSharePaymentResponse, error)
	ConfirmPublicPayment(ctx context.Context, token string, req ConfirmPaymentRequest, aiClient assistant.LLMClient) (PublicSharePaymentResponse, error)
}

type service struct {
	db            *gorm.DB
	txService     transactions.Service
}

func NewService(db *gorm.DB, txService transactions.Service) Service {
	return &service{
		db:        db,
		txService: txService,
	}
}

func (s *service) Create(userID uuid.UUID, req CreateSplitBillRequest) (SplitBillResponse, error) {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return SplitBillResponse{}, errors.New("judul split bill wajib diisi")
	}

	splitType := strings.ToLower(strings.TrimSpace(req.SplitType))
	if splitType != "equal" && splitType != "itemized" {
		return SplitBillResponse{}, errors.New("split_type harus equal atau itemized")
	}
	if len(req.Participants) < 2 {
		return SplitBillResponse{}, errors.New("minimal 2 peserta untuk split bill")
	}

	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency == "" {
		currency = "IDR"
	}

	billDate := time.Now().In(common.JakartaLocation())
	if rawDate := strings.TrimSpace(req.Date); rawDate != "" {
		if parsed, err := time.ParseInLocation("2006-01-02", rawDate, common.JakartaLocation()); err == nil {
			now := time.Now().In(common.JakartaLocation())
			if parsed.Format("2006-01-02") != now.Format("2006-01-02") {
				billDate = parsed.Add(12 * time.Hour)
			}
		}
	}

	// Resolve payer participant
	payerIdx := 0
	payerKey := ""
	keyToName := make(map[string]string, len(req.Participants))
	for i, p := range req.Participants {
		name := strings.TrimSpace(p.Name)
		if name == "" && !p.IsPayer {
			return SplitBillResponse{}, errors.New("nama semua peserta wajib diisi")
		}
		key := strings.TrimSpace(p.Key)
		if key == "" {
			key = fmt.Sprintf("p-%d", i)
			req.Participants[i].Key = key
		}
		if p.IsPayer {
			payerIdx = i
			payerKey = key
		}
		keyToName[key] = name
	}
	if payerKey == "" {
		payerKey = req.Participants[0].Key
	}

	var (
		shareAmounts []float64
		totalAmount  float64
		err          error
	)

	if splitType == "equal" {
		totalAmount = req.TotalAmount
		shareAmounts, err = CalculateEqualShares(totalAmount, len(req.Participants), payerIdx)
		if err != nil {
			return SplitBillResponse{}, err
		}
	} else {
		shareAmounts, totalAmount, err = CalculateItemizedShares(
			req.Participants,
			req.Items,
			req.TaxAmount,
			req.ServiceAmount,
			req.DiscountAmount,
			payerKey,
		)
		if err != nil {
			return SplitBillResponse{}, err
		}
	}

	// Look up creator name for payer label
	var creatorName string
	s.db.Table("users").Select("COALESCE(name, '')").Where("id = ?", userID).Scan(&creatorName)
	if strings.TrimSpace(creatorName) == "" {
		creatorName = "Saya"
	}

	// Optionally record real expense transaction on payer's account first
	var expenseTxID *uuid.UUID
	if req.RecordExpense {
		if req.AccountID == nil || req.CategoryID == nil {
			return SplitBillResponse{}, errors.New("rekening dan kategori wajib dipilih jika ingin mencatat pengeluaran")
		}
		if s.txService == nil {
			return SplitBillResponse{}, errors.New("layanan transaksi tidak tersedia")
		}
		desc := fmt.Sprintf("Split bill: %s (%d peserta)", title, len(req.Participants))
		if trimmedDesc := strings.TrimSpace(req.Description); trimmedDesc != "" {
			desc = trimmedDesc
		}
		tx, txErr := s.txService.Create(userID, transactions.TransactionRequest{
			CategoryID:  *req.CategoryID,
			AccountID:   *req.AccountID,
			Title:       fmt.Sprintf("%s [Split Bill]", title),
			Type:        "expense",
			TotalAmount: totalAmount,
			Scope:       "personal",
			Description: &desc,
		})
		if txErr != nil {
			return SplitBillResponse{}, fmt.Errorf("gagal mencatat pengeluaran rekening: %w", txErr)
		}
		id := tx.ID
		expenseTxID = &id
	}

	bill := SplitBill{
		CreatedByUserID:      userID,
		PaidByUserID:         userID,
		Title:                title,
		Description:          strings.TrimSpace(req.Description),
		TotalAmount:          totalAmount,
		TaxAmount:            req.TaxAmount,
		ServiceAmount:        req.ServiceAmount,
		DiscountAmount:       req.DiscountAmount,
		Currency:             currency,
		SplitType:            splitType,
		Date:                 billDate,
		Status:               "open",
		ExpenseTransactionID: expenseTxID,
	}

	now := time.Now().In(common.JakartaLocation())
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&bill).Error; err != nil {
			return err
		}

		allPaid := true
		for i, p := range req.Participants {
			isPayer := i == payerIdx
			share := SplitBillShare{
				SplitBillID: bill.ID,
				IsPayer:     isPayer,
				AmountOwed:  shareAmounts[i],
				IsPaid:      isPayer,
			}
			if isPayer {
				uid := userID
				share.UserID = &uid
				share.PaidAt = &now
			} else {
				// Optional lookup if participant provided a registered Natakas email
				if email := strings.ToLower(strings.TrimSpace(p.UserEmail)); email != "" {
					var matchedID uuid.UUID
					if err := tx.Table("users").Select("id").Where("LOWER(email) = ?", email).Scan(&matchedID).Error; err == nil && matchedID != uuid.Nil {
						uid := matchedID
						share.UserID = &uid
					}
				}
				share.GuestName = strings.TrimSpace(p.Name)
				token := generatePaymentToken()
				expiresAt := now.Add(7 * 24 * time.Hour)
				share.PaymentToken = &token
				share.PaymentTokenExpiresAt = &expiresAt
				share.VerificationStatus = "none"
				allPaid = false
			}
			if err := tx.Create(&share).Error; err != nil {
				return err
			}
		}

		if splitType == "itemized" {
			for _, item := range req.Items {
				qty := item.Quantity
				if qty <= 0 {
					qty = 1
				}
				names := make([]string, 0, len(item.ParticipantKeys))
				seen := map[string]bool{}
				for _, pk := range item.ParticipantKeys {
					pk = strings.TrimSpace(pk)
					if seen[pk] {
						continue
					}
					seen[pk] = true
					if nm := strings.TrimSpace(keyToName[pk]); nm != "" {
						names = append(names, nm)
					} else {
						names = append(names, creatorName)
					}
				}
				rawAssigned, _ := json.Marshal(names)
				dbItem := SplitBillItem{
					SplitBillID:     bill.ID,
					Name:            strings.TrimSpace(item.Name),
					UnitPrice:       item.UnitPrice,
					Quantity:        qty,
					AssignedIndices: string(rawAssigned),
				}
				if err := tx.Create(&dbItem).Error; err != nil {
					return err
				}
			}
		}

		if allPaid {
			return tx.Model(&SplitBill{}).Where("id = ?", bill.ID).Update("status", "settled").Error
		}
		return nil
	})
	if err != nil {
		return SplitBillResponse{}, err
	}

	return s.GetByID(userID, bill.ID)
}

func (s *service) List(userID uuid.UUID, statusFilter string) ([]SplitBillResponse, error) {
	q := s.db.Preload("Shares").Preload("Items").
		Where("created_by_user_id = ? OR paid_by_user_id = ?", userID, userID)

	st := strings.ToLower(strings.TrimSpace(statusFilter))
	if st == "open" || st == "settled" {
		q = q.Where("status = ?", st)
	}

	var bills []SplitBill
	if err := q.Order("date DESC, created_at DESC").Find(&bills).Error; err != nil {
		return nil, err
	}

	userNames := s.loadUserNames(bills)
	res := make([]SplitBillResponse, 0, len(bills))
	for _, b := range bills {
		res = append(res, toBillResponse(b, userNames))
	}
	return res, nil
}

func (s *service) GetByID(userID, billID uuid.UUID) (SplitBillResponse, error) {
	var bill SplitBill
	err := s.db.Preload("Shares").Preload("Items").
		Where("id = ? AND (created_by_user_id = ? OR paid_by_user_id = ?)", billID, userID, userID).
		First(&bill).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return SplitBillResponse{}, ErrNotFound
		}
		return SplitBillResponse{}, err
	}
	userNames := s.loadUserNames([]SplitBill{bill})
	return toBillResponse(bill, userNames), nil
}

func (s *service) Summary(userID uuid.UUID) (SplitBillSummaryResponse, error) {
	bills, err := s.List(userID, "")
	if err != nil {
		return SplitBillSummaryResponse{}, err
	}

	var summary SplitBillSummaryResponse
	debtorMap := map[string]float64{}

	for _, b := range bills {
		if b.Status == "settled" {
			summary.SettledCount++
		} else {
			summary.OpenCount++
		}
		for _, sh := range b.Shares {
			if sh.IsPayer {
				continue
			}
			if sh.IsPaid {
				summary.TotalCollected += sh.AmountOwed
			} else {
				summary.TotalOutstanding += sh.AmountOwed
				debtorMap[sh.DisplayName] += sh.AmountOwed
			}
		}
	}

	debtors := make([]DebtorSummary, 0, len(debtorMap))
	for name, amt := range debtorMap {
		debtors = append(debtors, DebtorSummary{Name: name, Amount: amt})
	}
	sort.Slice(debtors, func(i, j int) bool {
		if debtors[i].Amount != debtors[j].Amount {
			return debtors[i].Amount > debtors[j].Amount
		}
		return debtors[i].Name < debtors[j].Name
	})
	summary.OutstandingByDebtor = debtors
	return summary, nil
}

func (s *service) SettleShare(userID, shareID uuid.UUID, req SettleShareRequest) (SplitBillResponse, error) {
	var share SplitBillShare
	if err := s.db.First(&share, "id = ?", shareID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return SplitBillResponse{}, ErrNotFound
		}
		return SplitBillResponse{}, err
	}

	var bill SplitBill
	if err := s.db.First(&bill, "id = ? AND (created_by_user_id = ? OR paid_by_user_id = ?)", share.SplitBillID, userID, userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return SplitBillResponse{}, ErrNotFound
		}
		return SplitBillResponse{}, err
	}
	if share.IsPaid {
		return SplitBillResponse{}, ErrAlreadySettled
	}

	var receiverTxID *uuid.UUID
	if req.RecordIncome {
		if req.AccountID == nil || req.CategoryID == nil {
			return SplitBillResponse{}, errors.New("rekening dan kategori wajib dipilih jika ingin mencatat pelunasan")
		}
		if s.txService == nil {
			return SplitBillResponse{}, errors.New("layanan transaksi tidak tersedia")
		}
		debtorName := strings.TrimSpace(share.GuestName)
		if debtorName == "" && share.UserID != nil {
			s.db.Table("users").Select("COALESCE(name, '')").Where("id = ?", *share.UserID).Scan(&debtorName)
		}
		if debtorName == "" {
			debtorName = "Teman"
		}
		desc := fmt.Sprintf("Pelunasan split bill %s dari %s", bill.Title, debtorName)
		tx, txErr := s.txService.Create(userID, transactions.TransactionRequest{
			CategoryID:  *req.CategoryID,
			AccountID:   *req.AccountID,
			Title:       fmt.Sprintf("Pelunasan %s (%s)", bill.Title, debtorName),
			Type:        "income",
			TotalAmount: share.AmountOwed,
			Scope:       "personal",
			Description: &desc,
		})
		if txErr != nil {
			return SplitBillResponse{}, fmt.Errorf("gagal mencatat pelunasan ke rekening: %w", txErr)
		}
		id := tx.ID
		receiverTxID = &id
	}

	now := time.Now().In(common.JakartaLocation())
	err := s.db.Transaction(func(tx *gorm.DB) error {
		// Conditional update prevents double-settlement under concurrent clicks
		updates := map[string]any{
			"is_paid":             true,
			"paid_at":             now,
			"verification_status": "verified",
		}
		if receiverTxID != nil {
			updates["receiver_transaction_id"] = *receiverTxID
		}
		res := tx.Model(&SplitBillShare{}).
			Where("id = ? AND is_paid = false", share.ID).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrAlreadySettled
		}

		var unpaidCount int64
		if err := tx.Model(&SplitBillShare{}).
			Where("split_bill_id = ? AND is_paid = false", bill.ID).
			Count(&unpaidCount).Error; err != nil {
			return err
		}
		if unpaidCount == 0 {
			return tx.Model(&SplitBill{}).Where("id = ?", bill.ID).Update("status", "settled").Error
		}
		return nil
	})
	if err != nil {
		return SplitBillResponse{}, err
	}

	return s.GetByID(userID, bill.ID)
}

func (s *service) Delete(userID, billID uuid.UUID) error {
	res := s.db.Where("id = ? AND created_by_user_id = ?", billID, userID).Delete(&SplitBill{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *service) GetSharePaymentLinkToken(userID, shareID uuid.UUID) (string, error) {
	var share SplitBillShare
	if err := s.db.First(&share, "id = ?", shareID).Error; err != nil {
		return "", ErrNotFound
	}
	var bill SplitBill
	if err := s.db.First(&bill, "id = ? AND (created_by_user_id = ? OR paid_by_user_id = ?)", share.SplitBillID, userID, userID).Error; err != nil {
		return "", ErrNotFound
	}
	if share.IsPaid {
		return "", ErrAlreadySettled
	}
	now := time.Now().In(common.JakartaLocation())
	needNew := share.PaymentToken == nil || strings.TrimSpace(*share.PaymentToken) == "" ||
		share.PaymentTokenUsedAt != nil ||
		(share.PaymentTokenExpiresAt != nil && now.After(*share.PaymentTokenExpiresAt))
	if needNew {
		token := generatePaymentToken()
		exp := now.Add(7 * 24 * time.Hour)
		if err := s.db.Model(&SplitBillShare{}).Where("id = ?", share.ID).Updates(map[string]any{
			"payment_token":            token,
			"payment_token_expires_at": exp,
			"payment_token_used_at":    nil,
			"payment_method":           "",
			"verification_status":      "none",
			"verification_note":        "",
		}).Error; err != nil {
			return "", err
		}
		return token, nil
	}
	return *share.PaymentToken, nil
}

func (s *service) GetPublicShareByToken(token string) (PublicSharePaymentResponse, error) {
	tok := strings.TrimSpace(token)
	if tok == "" {
		return PublicSharePaymentResponse{}, ErrNotFound
	}
	var share SplitBillShare
	if err := s.db.Where("payment_token = ?", tok).First(&share).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return PublicSharePaymentResponse{}, ErrNotFound
		}
		return PublicSharePaymentResponse{}, err
	}
	var bill SplitBill
	if err := s.db.Preload("Items").First(&bill, "id = ?", share.SplitBillID).Error; err != nil {
		return PublicSharePaymentResponse{}, ErrNotFound
	}

	userNames := s.loadUserNames([]SplitBill{bill})
	paidByName := userNames[bill.PaidByUserID]
	if paidByName == "" {
		paidByName = "Pembuat"
	}
	participantName := strings.TrimSpace(share.GuestName)
	if participantName == "" && share.UserID != nil {
		participantName = userNames[*share.UserID]
	}
	if participantName == "" {
		participantName = "Peserta"
	}

	personItems := make([]string, 0)
	if bill.SplitType == "itemized" {
		target := strings.ToLower(strings.TrimSpace(participantName))
		for _, it := range bill.Items {
			var assigned []string
			_ = json.Unmarshal([]byte(it.AssignedIndices), &assigned)
			matched := false
			for _, n := range assigned {
				if strings.ToLower(strings.TrimSpace(n)) == target {
					matched = true
					break
				}
			}
			if matched {
				qtyLabel := ""
				if it.Quantity > 1 {
					qtyLabel = fmt.Sprintf("%dx ", it.Quantity)
				}
				sharedLabel := ""
				if len(assigned) > 1 {
					sharedLabel = fmt.Sprintf(" (÷%d)", len(assigned))
				}
				personItems = append(personItems, fmt.Sprintf("%s%s%s", qtyLabel, it.Name, sharedLabel))
			}
		}
	}

	now := time.Now().In(common.JakartaLocation())
	isExpired := share.PaymentTokenExpiresAt != nil && now.After(*share.PaymentTokenExpiresAt)
	isUsed := share.PaymentTokenUsedAt != nil

	return PublicSharePaymentResponse{
		BillTitle:          bill.Title,
		BillDate:           bill.Date.Format("2006-01-02"),
		BillDescription:    bill.Description,
		PaidByName:         paidByName,
		ParticipantName:    participantName,
		AmountOwed:         share.AmountOwed,
		Currency:           bill.Currency,
		Items:              personItems,
		IsPaid:             share.IsPaid,
		IsExpired:          isExpired,
		IsUsed:             isUsed,
		ExpiresAt:          share.PaymentTokenExpiresAt,
		PaymentMethod:      share.PaymentMethod,
		VerificationStatus: share.VerificationStatus,
		VerificationNote:   share.VerificationNote,
	}, nil
}

func (s *service) ConfirmPublicPayment(ctx context.Context, token string, req ConfirmPaymentRequest, aiClient assistant.LLMClient) (PublicSharePaymentResponse, error) {
	tok := strings.TrimSpace(token)
	var share SplitBillShare
	if err := s.db.Where("payment_token = ?", tok).First(&share).Error; err != nil {
		return PublicSharePaymentResponse{}, ErrNotFound
	}

	now := time.Now().In(common.JakartaLocation())
	if share.IsPaid || share.PaymentTokenUsedAt != nil || (share.PaymentTokenExpiresAt != nil && now.After(*share.PaymentTokenExpiresAt)) {
		return PublicSharePaymentResponse{}, ErrLinkExpired
	}

	method := strings.ToLower(strings.TrimSpace(req.PaymentMethod))
	if method != "transfer" && method != "cash" {
		return PublicSharePaymentResponse{}, errors.New("metode pembayaran harus transfer atau cash")
	}

	verStatus := "pending_review"
	verNote := strings.TrimSpace(req.Note)
	if method == "cash" {
		if verNote == "" {
			verNote = "Pembayaran tunai (cash) — menunggu verifikasi pembuat split bill"
		}
	} else {
		if strings.TrimSpace(req.OCRText) != "" && aiClient != nil {
			ver, err := VerifyTransferProofWithAI(ctx, aiClient, req.OCRText, share.AmountOwed)
			if err == nil {
				if ver.IsMatch {
					verStatus = "ocr_matched"
					verNote = fmt.Sprintf("Terbaca %s (nominal sesuai). Menunggu konfirmasi akhir.", formatIDR(ver.DetectedAmount))
				} else if ver.DetectedAmount > 0 {
					verStatus = "ocr_mismatch"
					verNote = fmt.Sprintf("Terbaca %s (tagihan %s). Perlu dicek manual.", formatIDR(ver.DetectedAmount), formatIDR(share.AmountOwed))
				} else {
					verStatus = "pending_review"
					verNote = "Nominal bukti transfer kurang jelas terbaca. Perlu dicek manual."
				}
			} else {
				verStatus = "pending_review"
				verNote = "Bukti transfer dikirim — menunggu verifikasi manual pembuat."
			}
		} else if verNote == "" {
			verNote = "Transfer dilaporkan — menunggu verifikasi pembuat split bill"
		}
	}

	res := s.db.Model(&SplitBillShare{}).
		Where("id = ? AND payment_token_used_at IS NULL AND is_paid = false", share.ID).
		Updates(map[string]any{
			"payment_token_used_at": now,
			"payment_method":        method,
			"verification_status":   verStatus,
			"verification_note":     verNote,
		})
	if res.Error != nil {
		return PublicSharePaymentResponse{}, res.Error
	}
	if res.RowsAffected == 0 {
		return PublicSharePaymentResponse{}, ErrLinkExpired
	}

	return s.GetPublicShareByToken(tok)
}

func (s *service) loadUserNames(bills []SplitBill) map[uuid.UUID]string {
	idsMap := map[uuid.UUID]bool{}
	for _, b := range bills {
		idsMap[b.PaidByUserID] = true
		for _, sh := range b.Shares {
			if sh.UserID != nil {
				idsMap[*sh.UserID] = true
			}
		}
	}
	ids := make([]uuid.UUID, 0, len(idsMap))
	for id := range idsMap {
		ids = append(ids, id)
	}
	out := map[uuid.UUID]string{}
	if len(ids) == 0 {
		return out
	}
	type uRow struct {
		ID   uuid.UUID
		Name string
	}
	var rows []uRow
	s.db.Table("users").Select("id, name").Where("id IN ?", ids).Scan(&rows)
	for _, r := range rows {
		out[r.ID] = r.Name
	}
	return out
}

func toBillResponse(b SplitBill, userNames map[uuid.UUID]string) SplitBillResponse {
	paidByName := userNames[b.PaidByUserID]
	if paidByName == "" {
		paidByName = "Saya"
	}

	shares := make([]ShareResponse, 0, len(b.Shares))
	for _, sh := range b.Shares {
		displayName := strings.TrimSpace(sh.GuestName)
		if sh.UserID != nil {
			if nm := strings.TrimSpace(userNames[*sh.UserID]); nm != "" && (sh.IsPayer || displayName == "") {
				displayName = nm
			}
		}
		if displayName == "" {
			displayName = "Peserta"
		}
		var uidPtr, rxTxPtr *string
		if sh.UserID != nil {
			s := sh.UserID.String()
			uidPtr = &s
		}
		if sh.ReceiverTransactionID != nil {
			s := sh.ReceiverTransactionID.String()
			rxTxPtr = &s
		}
		shares = append(shares, ShareResponse{
			ID:                    sh.ID.String(),
			UserID:                uidPtr,
			DisplayName:           displayName,
			GuestName:             sh.GuestName,
			IsPayer:               sh.IsPayer,
			AmountOwed:            sh.AmountOwed,
			IsPaid:                sh.IsPaid,
			PaidAt:                sh.PaidAt,
			ReceiverTransactionID: rxTxPtr,
			PaymentToken:          sh.PaymentToken,
			PaymentTokenExpiresAt: sh.PaymentTokenExpiresAt,
			PaymentTokenUsedAt:    sh.PaymentTokenUsedAt,
			PaymentMethod:         sh.PaymentMethod,
			VerificationStatus:    sh.VerificationStatus,
			VerificationNote:      sh.VerificationNote,
		})
	}
	sort.Slice(shares, func(i, j int) bool {
		if shares[i].IsPayer != shares[j].IsPayer {
			return shares[i].IsPayer
		}
		return shares[i].DisplayName < shares[j].DisplayName
	})

	items := make([]ItemResponse, 0, len(b.Items))
	for _, it := range b.Items {
		var assigned []string
		_ = json.Unmarshal([]byte(it.AssignedIndices), &assigned)
		items = append(items, ItemResponse{
			ID:            it.ID.String(),
			Name:          it.Name,
			UnitPrice:     it.UnitPrice,
			Quantity:      it.Quantity,
			LineTotal:     it.UnitPrice * float64(it.Quantity),
			AssignedNames: assigned,
		})
	}

	var expPtr *string
	if b.ExpenseTransactionID != nil {
		s := b.ExpenseTransactionID.String()
		expPtr = &s
	}

	return SplitBillResponse{
		ID:                   b.ID.String(),
		CreatedByUserID:      b.CreatedByUserID.String(),
		PaidByUserID:         b.PaidByUserID.String(),
		PaidByName:           paidByName,
		Title:                b.Title,
		Description:          b.Description,
		TotalAmount:          b.TotalAmount,
		TaxAmount:            b.TaxAmount,
		ServiceAmount:        b.ServiceAmount,
		DiscountAmount:       b.DiscountAmount,
		Currency:             b.Currency,
		SplitType:            b.SplitType,
		Date:                 b.Date.Format("2006-01-02"),
		Status:               b.Status,
		ExpenseTransactionID: expPtr,
		Shares:               shares,
		Items:                items,
		CreatedAt:            b.CreatedAt,
	}
}
