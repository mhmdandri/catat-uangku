package splitbills

import "time"

type ShareResponse struct {
	ID                    string     `json:"id"`
	UserID                *string    `json:"user_id,omitempty"`
	DisplayName           string     `json:"display_name"`
	GuestName             string     `json:"guest_name,omitempty"`
	IsPayer               bool       `json:"is_payer"`
	AmountOwed            float64    `json:"amount_owed"`
	IsPaid                bool       `json:"is_paid"`
	PaidAt                *time.Time `json:"paid_at,omitempty"`
	ReceiverTransactionID *string    `json:"receiver_transaction_id,omitempty"`
	PaymentToken          *string    `json:"payment_token,omitempty"`
	PaymentTokenExpiresAt *time.Time `json:"payment_token_expires_at,omitempty"`
	PaymentTokenUsedAt    *time.Time `json:"payment_token_used_at,omitempty"`
	PaymentMethod         string     `json:"payment_method,omitempty"`
	VerificationStatus    string     `json:"verification_status,omitempty"`
	VerificationNote      string     `json:"verification_note,omitempty"`
}

type PublicSharePaymentResponse struct {
	BillTitle       string     `json:"bill_title"`
	BillDate        string     `json:"bill_date"`
	BillDescription string     `json:"bill_description"`
	PaidByName      string     `json:"paid_by_name"`
	ParticipantName string     `json:"participant_name"`
	AmountOwed      float64    `json:"amount_owed"`
	Currency        string     `json:"currency"`
	Items           []string   `json:"items"`
	IsPaid          bool       `json:"is_paid"`
	IsExpired       bool       `json:"is_expired"`
	IsUsed          bool       `json:"is_used"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	PaymentMethod   string     `json:"payment_method,omitempty"`
	VerificationStatus string  `json:"verification_status,omitempty"`
	VerificationNote   string  `json:"verification_note,omitempty"`
}

type ItemResponse struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	UnitPrice     float64  `json:"unit_price"`
	Quantity      int      `json:"quantity"`
	LineTotal     float64  `json:"line_total"`
	AssignedNames []string `json:"assigned_names"`
}

type SplitBillResponse struct {
	ID                   string          `json:"id"`
	CreatedByUserID      string          `json:"created_by_user_id"`
	PaidByUserID         string          `json:"paid_by_user_id"`
	PaidByName           string          `json:"paid_by_name"`
	Title                string          `json:"title"`
	Description          string          `json:"description"`
	TotalAmount          float64         `json:"total_amount"`
	TaxAmount            float64         `json:"tax_amount"`
	ServiceAmount        float64         `json:"service_amount"`
	DiscountAmount       float64         `json:"discount_amount"`
	Currency             string          `json:"currency"`
	SplitType            string          `json:"split_type"`
	Date                 string          `json:"date"`
	Status               string          `json:"status"`
	ExpenseTransactionID *string         `json:"expense_transaction_id,omitempty"`
	Shares               []ShareResponse `json:"shares"`
	Items                []ItemResponse  `json:"items,omitempty"`
	CreatedAt            time.Time       `json:"created_at"`
}

type DebtorSummary struct {
	Name   string  `json:"name"`
	Amount float64 `json:"amount"`
}

type SplitBillSummaryResponse struct {
	OpenCount            int64           `json:"open_count"`
	SettledCount         int64           `json:"settled_count"`
	TotalOutstanding     float64         `json:"total_outstanding"`
	TotalCollected       float64         `json:"total_collected"`
	OutstandingByDebtor  []DebtorSummary `json:"outstanding_by_debtor"`
}
