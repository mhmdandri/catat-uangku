package handler

import (
	"bytes"
	"catatan-keuangan/modules/assistant"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type stubAssistantService struct {
	res assistant.ChatResponse
	err error
}

func (s *stubAssistantService) Chat(context.Context, uuid.UUID, assistant.ChatRequest) (assistant.ChatResponse, error) {
	return s.res, s.err
}

func (s *stubAssistantService) Suggestions(context.Context, uuid.UUID) ([]string, error) {
	return nil, nil
}

func TestAssistantHandlerChatErrorStatus(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		name       string
		svcErr     error
		wantStatus int
		wantError  string
	}{
		{"pesan kosong", assistant.ErrEmptyMessage, http.StatusBadRequest, assistant.ErrEmptyMessage.Error()},
		{"pesan terlalu panjang", assistant.ErrMessageTooLong, http.StatusBadRequest, assistant.ErrMessageTooLong.Error()},
		{"teks OCR terlalu panjang", assistant.ErrOCRMessageTooLong, http.StatusBadRequest, assistant.ErrOCRMessageTooLong.Error()},
		{"rate limit", assistant.ErrRateLimited, http.StatusTooManyRequests, assistant.ErrRateLimited.Error()},
		{"error provider", errors.New("provider down"), http.StatusBadGateway, "Nata sedang istirahat sebentar. Coba kirim lagi ya."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := NewAssistantHandler(&stubAssistantService{err: tc.svcErr})
			router := gin.New()
			router.POST("/assistant/chat", func(c *gin.Context) {
				c.Set("userID", uuid.New().String())
				handler.Chat(c)
			})

			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/assistant/chat", bytes.NewBufferString(`{"message":"halo"}`))
			req.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status: want %d, got %d (%s)", tc.wantStatus, rec.Code, rec.Body.String())
			}
			var body struct {
				Error string `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if body.Error != tc.wantError {
				t.Fatalf("error: want %q, got %q", tc.wantError, body.Error)
			}
		})
	}
}
