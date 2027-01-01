package transactions

import (
	"catatan-keuangan/modules/attachments"
	"catatan-keuangan/modules/categories"
	transactionlines "catatan-keuangan/modules/transaction_lines"
	"math"
	"sort"

	"github.com/google/uuid"
)

type TransactionResponse struct {
	ID               uuid.UUID                                  `json:"id"`
	GroupID          *uuid.UUID                                 `json:"group_id"`
	CategoryID       uuid.UUID                                  `json:"category_id"`
	CreatedByUserID  uuid.UUID                                  `json:"created_by_user_id"`
	Title            string                                     `json:"title"`
	Date             string                                     `json:"date"`
	Type             string                                     `json:"type"`
	TotalAmount      float64                                    `json:"total_amount"`
	Scope            string                                     `json:"scope"`
	IsTransfer       bool                                       `json:"is_transfer"`
	TransferID       *uuid.UUID                                 `json:"transfer_id,omitempty"`
	Description      *string                                    `json:"description,omitempty"`
	Category         categories.CategoryMini                    `json:"category"`
	TransactionLines []transactionlines.TransactionLineResponse `json:"transaction_lines,omitempty"`
	Attachments      []attachments.AttachmentResponse           `json:"attachments,omitempty"`
}

type CategoryExpenseSummary struct {
	CategoryID uuid.UUID `json:"category_id"`
	Name       string    `json:"name"`
	Color      string    `json:"color"`
	Icon       string    `json:"icon"`
	Amount     float64   `json:"amount"`
}

type TransactionSummary struct {
	TotalCount        int64                    `json:"totalCount"`
	TotalIncome       float64                  `json:"totalIncome"`
	TotalExpense      float64                  `json:"totalExpense"`
	ExpenseByCategory []CategoryExpenseSummary `json:"expense_by_category"`
}

type TransactionPagination struct {
	Page       int   `json:"page"`
	Limit      int   `json:"limit"`
	TotalItems int64 `json:"total_items"`
	TotalPages int   `json:"total_pages"`
}

func FormatTransactionResponse(t Transactions) TransactionResponse {
	return TransactionResponse{
		ID:               t.ID,
		GroupID:          t.GroupID,
		CategoryID:       t.CategoryID,
		CreatedByUserID:  t.CreatedByUserID,
		Title:            t.Title,
		Date:             t.Date.Format("2006-01-02"),
		Type:             t.Type,
		TotalAmount:      t.TotalAmount,
		Scope:            t.Scope,
		IsTransfer:       t.IsTransfer,
		TransferID:       t.TransferID,
		Description:      t.Description,
		Category:         categories.FormatCategoryMini(t.Category),
		TransactionLines: transactionlines.FormatTransactionLineResponses(t.TransactionLines),
		Attachments:      attachments.FormatAttachmentResponses(t.Attachments),
	}
}

func FormatTransactionResponses(ts []Transactions) []TransactionResponse {
	formatted := make([]TransactionResponse, 0, len(ts))
	for _, t := range ts {
		formatted = append(formatted, FormatTransactionResponse(t))
	}
	return formatted
}

func BuildTransactionSummary(ts []Transactions) TransactionSummary {
	var totalIncome float64
	var totalExpense float64
	byCategory := make(map[uuid.UUID]*CategoryExpenseSummary)

	for _, t := range ts {
		switch t.Type {
		case "income":
			totalIncome += t.TotalAmount
		case "expense":
			amt := math.Abs(t.TotalAmount)
			totalExpense += amt
			catID := t.CategoryID
			if catID == uuid.Nil {
				catID = t.Category.ID
			}
			entry, exists := byCategory[catID]
			if !exists {
				name := t.Category.Name
				if name == "" {
					name = "Lainnya"
				}
				color := "#6B7280"
				if t.Category.Color != nil && *t.Category.Color != "" {
					color = *t.Category.Color
				}
				icon := t.Category.Icon
				if icon == "" {
					icon = "Circle"
				}
				entry = &CategoryExpenseSummary{
					CategoryID: catID,
					Name:       name,
					Color:      color,
					Icon:       icon,
				}
				byCategory[catID] = entry
			}
			entry.Amount += amt
		}
	}

	expenseByCategory := make([]CategoryExpenseSummary, 0, len(byCategory))
	for _, entry := range byCategory {
		expenseByCategory = append(expenseByCategory, *entry)
	}
	sort.Slice(expenseByCategory, func(i, j int) bool {
		if expenseByCategory[i].Amount != expenseByCategory[j].Amount {
			return expenseByCategory[i].Amount > expenseByCategory[j].Amount
		}
		return expenseByCategory[i].Name < expenseByCategory[j].Name
	})

	return TransactionSummary{
		TotalCount:        int64(len(ts)),
		TotalIncome:       totalIncome,
		TotalExpense:      totalExpense,
		ExpenseByCategory: expenseByCategory,
	}
}
