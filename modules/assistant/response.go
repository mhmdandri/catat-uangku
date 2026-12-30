package assistant

type AssistantAction struct {
	Type          string  `json:"type"` // "create_transaction" | "create_transfer"
	TxType        string  `json:"tx_type,omitempty"`
	Scope         string  `json:"scope,omitempty"` // "personal" | "group"
	GroupID       *string `json:"group_id,omitempty"`
	GroupName     string  `json:"group_name,omitempty"`
	Title         string  `json:"title"`
	Amount        float64 `json:"amount"`
	CategoryID    *string `json:"category_id,omitempty"`
	AccountID     *string `json:"account_id,omitempty"`
	FromAccountID *string `json:"from_account_id,omitempty"`
	ToAccountID   *string `json:"to_account_id,omitempty"`
	Description   string  `json:"description"`
	Date          string  `json:"date"`
}

// TransactionDraftAction kept as alias for readability across tests/callers.
type TransactionDraftAction = AssistantAction

type QuickLink struct {
	Label string `json:"label"`
	Href  string `json:"href"`
}

type ChatResponse struct {
	Reply            string            `json:"reply"`
	Emotion          string            `json:"emotion,omitempty"` // "happy" | "balanced" | "empathetic" | "cautious" | "confused"
	Action           *AssistantAction  `json:"action"`
	Actions          []AssistantAction `json:"actions,omitempty"`
	QuickLink        *QuickLink        `json:"quick_link,omitempty"`
	QuickLinks       []QuickLink       `json:"quick_links,omitempty"`
	UsedTools        []string          `json:"used_tools,omitempty"`
	SuggestedPrompts []string          `json:"suggested_prompts,omitempty"`
}
