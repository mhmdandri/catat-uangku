package splitbills

import "github.com/google/uuid"

type ParticipantInput struct {
	Key       string `json:"key"`        // unique client-side key (e.g., "payer", "guest-1")
	Name      string `json:"name"`       // display name (required for guests)
	IsPayer   bool   `json:"is_payer"`   // true for the creator/payer who covered the bill
	UserEmail string `json:"user_email"` // optional: link to registered Natakas user if exists
}

type ItemInput struct {
	Name            string   `json:"name"`
	UnitPrice       float64  `json:"unit_price"`
	Quantity        int      `json:"quantity"`
	ParticipantKeys []string `json:"participant_keys"` // keys from Participants sharing this item
}

type CreateSplitBillRequest struct {
	Title          string             `json:"title" binding:"required"`
	Description    string             `json:"description"`
	SplitType      string             `json:"split_type" binding:"required"` // "equal" | "itemized"
	TotalAmount    float64            `json:"total_amount"`                  // required for "equal"; computed for "itemized"
	TaxAmount      float64            `json:"tax_amount"`
	ServiceAmount  float64            `json:"service_amount"`
	DiscountAmount float64            `json:"discount_amount"`
	Currency       string             `json:"currency"`
	Date           string             `json:"date"` // YYYY-MM-DD (default today WIB)
	Participants   []ParticipantInput `json:"participants" binding:"required"`
	Items          []ItemInput        `json:"items"`

	// Optional ledger/account recording when creating the bill
	RecordExpense bool       `json:"record_expense"`
	AccountID     *uuid.UUID `json:"account_id"`
	CategoryID    *uuid.UUID `json:"category_id"`
}

type SettleShareRequest struct {
	RecordIncome bool       `json:"record_income"`
	AccountID    *uuid.UUID `json:"account_id"`
	CategoryID   *uuid.UUID `json:"category_id"`
}

type ConfirmPaymentRequest struct {
	PaymentMethod string `json:"payment_method" binding:"required"` // "transfer" | "cash"
	OCRText       string `json:"ocr_text"`
	Note          string `json:"note"`
}
