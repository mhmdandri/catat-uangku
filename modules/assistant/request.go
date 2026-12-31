package assistant

type ChatHistoryMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatRequest struct {
	Message   string               `json:"message" binding:"required"`
	History   []ChatHistoryMessage `json:"history"`
	VoiceMode bool                 `json:"voice_mode"`
}
