package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type LLMMessage struct {
	Role       string     `json:"role"`
	Content    any        `json:"content,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
}

type ToolCall struct {
	ID           string           `json:"id"`
	Type         string           `json:"type"`
	Function     ToolCallFunction `json:"function"`
	ExtraContent json.RawMessage  `json:"extra_content,omitempty"`
}

type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type ToolDefinition struct {
	Type     string             `json:"type"`
	Function ToolFunctionSchema `json:"function"`
}

type ToolFunctionSchema struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

type CompletionRequest struct {
	Messages  []LLMMessage
	Tools     []ToolDefinition
	MaxTokens int
}

type CompletionResult struct {
	Content   string
	ToolCalls []ToolCall
}

type LLMClient interface {
	Complete(ctx context.Context, req CompletionRequest) (CompletionResult, error)
}

type OpenAICompatClient struct {
	baseURL    string
	apiKey     string
	model      string
	maxTokens  int
	httpClient *http.Client
}

func NewOpenAICompatClient(baseURL, apiKey, model string, maxTokens int) *OpenAICompatClient {
	if maxTokens <= 0 {
		maxTokens = 2048
	}
	return &OpenAICompatClient{
		baseURL:   strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		apiKey:    strings.TrimSpace(apiKey),
		model:     strings.TrimSpace(model),
		maxTokens: maxTokens,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

func (c *OpenAICompatClient) Complete(ctx context.Context, req CompletionRequest) (CompletionResult, error) {
	if c.baseURL == "" || c.model == "" {
		return CompletionResult{}, errors.New("konfigurasi NATA_AI_BASE_URL atau NATA_AI_MODEL belum lengkap")
	}
	if c.apiKey == "" {
		return CompletionResult{}, errors.New("konfigurasi NATA_AI_API_KEY belum tersedia")
	}

	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = c.maxTokens
	}

	payload := map[string]any{
		"model":       c.model,
		"messages":    req.Messages,
		"max_tokens":  maxTokens,
		"temperature": 0.4,
		"stream":      false,
	}
	if len(req.Tools) > 0 {
		payload["tools"] = req.Tools
		payload["tool_choice"] = "auto"
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return CompletionResult{}, fmt.Errorf("gagal encode request AI: %w", err)
	}

	endpoint := c.baseURL + "/chat/completions"
	for attempt := 0; attempt < 2; attempt++ {
		res, retryable, err := c.doCompleteOnce(ctx, endpoint, body)
		if err == nil {
			return res, nil
		}
		if !retryable || attempt == 1 {
			return CompletionResult{}, err
		}
		select {
		case <-ctx.Done():
			return CompletionResult{}, ctx.Err()
		case <-time.After(400 * time.Millisecond):
		}
	}
	return CompletionResult{}, errors.New("gagal menghubungi provider AI")
}

func (c *OpenAICompatClient) doCompleteOnce(ctx context.Context, endpoint string, body []byte) (CompletionResult, bool, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return CompletionResult{}, false, fmt.Errorf("gagal membuat request AI: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return CompletionResult{}, true, fmt.Errorf("gagal menghubungi provider AI: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return CompletionResult{}, true, fmt.Errorf("gagal membaca respons AI: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		retryable := resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests
		return CompletionResult{}, retryable, fmt.Errorf("provider AI mengembalikan status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}

	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	trimmedBody := strings.TrimSpace(string(respBody))
	if trimmedBody == "" {
		return CompletionResult{}, true, errors.New("respons provider AI kosong")
	}
	if strings.Contains(contentType, "text/event-stream") || strings.HasPrefix(trimmedBody, "data:") {
		res, err := parseSSEResponse(trimmedBody)
		if err != nil {
			return CompletionResult{}, true, err
		}
		if res.Content == "" && len(res.ToolCalls) == 0 {
			return CompletionResult{}, true, errors.New("respons SSE provider AI kosong")
		}
		return res, false, nil
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content   any        `json:"content"`
				ToolCalls []ToolCall `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}

	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return CompletionResult{}, true, fmt.Errorf("gagal parse respons JSON AI: %w", err)
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return CompletionResult{}, false, fmt.Errorf("error provider AI: %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return CompletionResult{}, true, errors.New("respons provider AI tidak memiliki pilihan jawaban")
	}

	msg := parsed.Choices[0].Message
	content := extractStringContent(msg.Content)
	if strings.TrimSpace(content) == "" && len(msg.ToolCalls) == 0 {
		return CompletionResult{}, true, errors.New("respons provider AI tidak berisi teks maupun tool call")
	}
	return CompletionResult{
		Content:   strings.TrimSpace(content),
		ToolCalls: msg.ToolCalls,
	}, false, nil
}

func parseSSEResponse(body string) (CompletionResult, error) {
	var (
		contentBuilder strings.Builder
		toolCallMap    = map[int]*ToolCall{}
		toolOrder      []int
	)

	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}

		var chunk struct {
			Choices []struct {
				Delta struct {
					Content   any `json:"content"`
					ToolCalls []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Type     string `json:"type"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			continue
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta
		if text := extractStringContent(delta.Content); text != "" {
			contentBuilder.WriteString(text)
		}
		for _, tc := range delta.ToolCalls {
			entry, exists := toolCallMap[tc.Index]
			if !exists {
				entry = &ToolCall{
					ID:   tc.ID,
					Type: tc.Type,
				}
				toolCallMap[tc.Index] = entry
				toolOrder = append(toolOrder, tc.Index)
			}
			if tc.ID != "" {
				entry.ID = tc.ID
			}
			if tc.Type != "" {
				entry.Type = tc.Type
			}
			if tc.Function.Name != "" {
				entry.Function.Name += tc.Function.Name
			}
			if tc.Function.Arguments != "" {
				entry.Function.Arguments += tc.Function.Arguments
			}
		}
	}

	toolCalls := make([]ToolCall, 0, len(toolOrder))
	for _, idx := range toolOrder {
		toolCalls = append(toolCalls, *toolCallMap[idx])
	}

	return CompletionResult{
		Content:   strings.TrimSpace(contentBuilder.String()),
		ToolCalls: toolCalls,
	}, nil
}

func extractStringContent(raw any) string {
	switch v := raw.(type) {
	case string:
		return v
	case []any:
		var b strings.Builder
		for _, part := range v {
			if m, ok := part.(map[string]any); ok {
				if text, ok := m["text"].(string); ok {
					b.WriteString(text)
				}
			}
		}
		return b.String()
	default:
		return ""
	}
}
