package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	maxToolSteps        = 4
	maxHistoryItems     = 8
	maxMessageLength    = 1500
	maxOCRMessageLength = 10000
	ocrMessagePrefix    = "[HASIL OCR STRUK]"
)

var (
	ErrRateLimited       = errors.New("terlalu banyak pesan dalam satu menit, coba sebentar lagi ya")
	ErrEmptyMessage      = errors.New("pesan tidak boleh kosong")
	ErrMessageTooLong    = errors.New("pesan terlalu panjang, maksimal 1500 karakter ya")
	ErrOCRMessageTooLong = errors.New("teks struk terlalu panjang untuk dibaca, coba foto lebih dekat atau ketik catatan manual ya")
)

type Service interface {
	Chat(ctx context.Context, userID uuid.UUID, req ChatRequest) (ChatResponse, error)
	Suggestions(ctx context.Context, userID uuid.UUID) ([]string, error)
}

type service struct {
	client    LLMClient
	executor  ToolExecutor
	limiter   *RateLimiter
	maxTokens int
	nowFn     func() time.Time
}

func NewService(client LLMClient, executor ToolExecutor, limiter *RateLimiter, maxTokens int) Service {
	if maxTokens <= 0 {
		maxTokens = 2048
	}
	return &service{
		client:    client,
		executor:  executor,
		limiter:   limiter,
		maxTokens: maxTokens,
		nowFn:     time.Now,
	}
}

func (s *service) Suggestions(ctx context.Context, userID uuid.UUID) ([]string, error) {
	if provider, ok := s.executor.(StarterSuggestionsProvider); ok {
		prompts, err := provider.StarterSuggestions(ctx, userID)
		if err == nil && len(prompts) > 0 {
			return prompts, nil
		}
	}
	return DefaultStarterPrompts(), nil
}

func (s *service) Chat(ctx context.Context, userID uuid.UUID, req ChatRequest) (ChatResponse, error) {
	startedAt := time.Now()
	message := strings.TrimSpace(req.Message)
	if message == "" {
		return ChatResponse{}, ErrEmptyMessage
	}
	// Pesan berisi hasil OCR struk boleh lebih panjang dari chat biasa karena
	// satu struk bisa memuat banyak item; batas khusus ini mencegah 400 palsu.
	if strings.HasPrefix(message, ocrMessagePrefix) {
		if len([]rune(message)) > maxOCRMessageLength {
			return ChatResponse{}, ErrOCRMessageTooLong
		}
	} else if len([]rune(message)) > maxMessageLength {
		return ChatResponse{}, ErrMessageTooLong
	}

	if s.limiter != nil && !s.limiter.Allow(userID) {
		return ChatResponse{}, ErrRateLimited
	}

	snapshot := map[string]any{}
	if s.executor != nil {
		snapshot = s.executor.InitialSnapshot(ctx, userID)
	}

	messages := make([]LLMMessage, 0, 2+maxHistoryItems)
	messages = append(messages, LLMMessage{
		Role:    "system",
		Content: BuildSystemPromptForMode(s.nowFn(), snapshot, req.VoiceMode),
	})

	history := req.History
	if len(history) > maxHistoryItems {
		history = history[len(history)-maxHistoryItems:]
	}
	for _, h := range history {
		role := strings.ToLower(strings.TrimSpace(h.Role))
		if role != "user" && role != "assistant" {
			continue
		}
		content := strings.TrimSpace(h.Content)
		if content == "" {
			continue
		}
		if len([]rune(content)) > maxMessageLength {
			content = string([]rune(content)[:maxMessageLength])
		}
		messages = append(messages, LLMMessage{Role: role, Content: content})
	}
	// Bukti transfer (OCR) dibaca deterministik dulu supaya nominal transfer
	// tidak tertukar dengan total transaksi yang sudah termasuk biaya admin.
	proof := ParseTransferProofOCR(message)
	userContent := message
	if proof.IsTransferProof {
		userContent = enrichTransferProofMessage(message, proof)
	}
	messages = append(messages, LLMMessage{Role: "user", Content: userContent})

	tools := AssistantToolDefinitions()
	var (
		usedTools  []string
		drafts     []AssistantAction
		quickLinks []QuickLink
	)
	quickLink := detectQuickLink(message)

	buildResponse := func(reply, emotion string) ChatResponse {
		drafts, changed := applyTransferProofGuard(ctx, userID, s.executor, proof, drafts)
		reply = decorateTransferFeeReply(reply, proof, changed)
		var primary *AssistantAction
		if len(drafts) > 0 {
			p := drafts[0]
			primary = &p
		}
		return ChatResponse{
			Reply:            reply,
			Emotion:          emotion,
			Action:           primary,
			Actions:          drafts,
			QuickLink:        quickLink,
			QuickLinks:       quickLinks,
			UsedTools:        usedTools,
			SuggestedPrompts: BuildSuggestedPrompts(usedTools, len(drafts)),
		}
	}

	for step := 0; step < maxToolSteps; step++ {
		res, err := s.client.Complete(ctx, CompletionRequest{
			Messages:  messages,
			Tools:     tools,
			MaxTokens: s.maxTokens,
		})
		if err != nil {
			log.Printf("[assistant] error step=%d duration_ms=%d tools=%v err=%v", step, time.Since(startedAt).Milliseconds(), usedTools, err)
			return ChatResponse{}, err
		}

		if len(res.ToolCalls) == 0 {
			rawReply, parsedDraft := parseStructuredFallback(res.Content)
			if len(drafts) == 0 && parsedDraft != nil {
				drafts = append(drafts, *parsedDraft)
			}
			reply, emotion := extractEmotionAndClean(rawReply)
			log.Printf("[assistant] ok steps=%d duration_ms=%d tools=%v drafts=%d emotion=%s", step+1, time.Since(startedAt).Milliseconds(), usedTools, len(drafts), emotion)
			return buildResponse(reply, emotion), nil
		}

		messages = append(messages, LLMMessage{
			Role:      "assistant",
			Content:   res.Content,
			ToolCalls: res.ToolCalls,
		})

		for _, tc := range res.ToolCalls {
			var (
				toolOutput string
				draft      *TransactionDraftAction
			)
			if tc.Function.Name == "simulate_purchase" && !conversationMentionsPrice(message, req.History) {
				// Guard: never simulate a purchase with a price the user never mentioned.
				toolOutput = mustJSON(map[string]any{
					"error": "harga barang belum disebutkan pengguna. Jangan menebak harga; tanyakan harga terlebih dahulu ke pengguna.",
				})
			} else {
				usedTools = append(usedTools, tc.Function.Name)
				var execErr error
				toolOutput, draft, execErr = s.executor.Execute(ctx, userID, tc)
				if execErr != nil {
					toolOutput = mustJSON(map[string]any{"error": execErr.Error()})
				}
				quickLinks = mergeQuickLinks(quickLinks, buildQuickLinksFromToolResult(tc.Function.Name, tc.Function.Arguments, toolOutput))
				if draft != nil {
					drafts = append(drafts, *draft)
				}
			}
			messages = append(messages, LLMMessage{
				Role:       "tool",
				ToolCallID: tc.ID,
				Content:    toolOutput,
			})
		}
	}

	// Final synthesis without tools if maxToolSteps was exhausted
	finalRes, err := s.client.Complete(ctx, CompletionRequest{
		Messages:  messages,
		MaxTokens: s.maxTokens,
	})
	if err != nil {
		if len(drafts) > 0 {
			return buildResponse(
				"Siap, Nata sudah siapkan drafnya ya. Silakan cek kartu konfirmasi lalu tekan Setujui supaya tercatat.",
				"happy",
			), nil
		}
		return ChatResponse{}, err
	}

	rawReply, parsedDraft := parseStructuredFallback(finalRes.Content)
	if len(drafts) == 0 && parsedDraft != nil {
		drafts = append(drafts, *parsedDraft)
	}
	reply, emotion := extractEmotionAndClean(rawReply)
	return buildResponse(reply, emotion), nil
}

func parseStructuredFallback(raw string) (string, *TransactionDraftAction) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "Maaf, Nata belum menangkap maksudmu dengan jelas. Boleh diulang dengan kalimat singkat ya?", nil
	}

	cleaned := stripCodeFence(trimmed)
	if strings.HasPrefix(cleaned, "{") {
		var parsed struct {
			Reply  string                  `json:"reply"`
			Action *TransactionDraftAction `json:"action"`
		}
		if err := json.Unmarshal([]byte(cleaned), &parsed); err == nil && strings.TrimSpace(parsed.Reply) != "" {
			if parsed.Action != nil && parsed.Action.Type != "create_transaction" && parsed.Action.Type != "create_transfer" {
				parsed.Action = nil
			}
			return parsed.Reply, parsed.Action
		}
	}

	return trimmed, nil
}

func stripCodeFence(s string) string {
	trimmed := strings.TrimSpace(s)
	if !strings.HasPrefix(trimmed, "```") {
		return trimmed
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) < 2 {
		return trimmed
	}
	lines = lines[1:]
	if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "```" {
		lines = lines[:len(lines)-1]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

var (
	htmlTagRe    = regexp.MustCompile(`(?i)</?(?:i|b|em|strong|u|br|p|span|div)\s*/?>`)
	emotionTagRe = regexp.MustCompile(`(?i)\[\[\s*emotion\s*:\s*([a-z_]+)\s*\]\]`)
)

var allowedEmotions = map[string]bool{
	"happy":      true,
	"balanced":   true,
	"empathetic": true,
	"cautious":   true,
	"confused":   true,
}

var deleteIntentRe = regexp.MustCompile(`(?i)\b(hapus|delete|buang|remove)\b`)

func detectQuickLink(userMessage string) *QuickLink {
	if !deleteIntentRe.MatchString(userMessage) {
		return nil
	}
	lower := strings.ToLower(userMessage)
	if strings.Contains(lower, "rekening") || strings.Contains(lower, "akun") {
		return &QuickLink{Label: "Buka Halaman Rekening", Href: "/dashboard/accounts"}
	}
	return &QuickLink{Label: "Buka Halaman Transaksi", Href: "/dashboard/transactions"}
}

func extractEmotionAndClean(raw string) (string, string) {
	emotion := "balanced"
	if matches := emotionTagRe.FindAllStringSubmatch(raw, -1); len(matches) > 0 {
		candidate := strings.ToLower(strings.TrimSpace(matches[len(matches)-1][1]))
		if allowedEmotions[candidate] {
			emotion = candidate
		}
	}
	cleaned := emotionTagRe.ReplaceAllString(raw, "")
	cleaned = htmlTagRe.ReplaceAllString(cleaned, "")
	return strings.TrimSpace(cleaned), emotion
}
