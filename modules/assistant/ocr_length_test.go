package assistant

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestServiceAllowsLongOCRReceiptWithinLimit(t *testing.T) {
	userID := uuid.New()
	longOCR := "[HASIL OCR STRUK]\n" + strings.Repeat("INDOMARET — Baris item struk Rp1.000\n", 160)
	if n := len([]rune(longOCR)); n <= maxMessageLength || n > maxOCRMessageLength {
		t.Fatalf("test setup invalid, length=%d", n)
	}
	llm := &fakeLLMClient{responses: []CompletionResult{{Content: "Siap, Nata catat struknya."}}}
	svc := NewService(llm, &fakeExecutor{}, NewRateLimiter(10), 2048)

	if _, err := svc.Chat(context.Background(), userID, ChatRequest{Message: longOCR}); err != nil {
		t.Fatalf("long OCR receipt should be accepted, got error: %v", err)
	}
}

func TestServiceRejectsLongOCRAboveLimit(t *testing.T) {
	userID := uuid.New()
	tooLongOCR := "[HASIL OCR STRUK]\n" + strings.Repeat("x", maxOCRMessageLength+10)
	llm := &fakeLLMClient{responses: []CompletionResult{{Content: "Siap."}}}
	svc := NewService(llm, &fakeExecutor{}, NewRateLimiter(10), 2048)

	if _, err := svc.Chat(context.Background(), userID, ChatRequest{Message: tooLongOCR}); !errors.Is(err, ErrOCRMessageTooLong) {
		t.Fatalf("expected ErrOCRMessageTooLong, got %v", err)
	}
}

func TestServiceStillRejectsLongNonOCRMessage(t *testing.T) {
	userID := uuid.New()
	llm := &fakeLLMClient{responses: []CompletionResult{{Content: "Siap."}}}
	svc := NewService(llm, &fakeExecutor{}, NewRateLimiter(10), 2048)

	if _, err := svc.Chat(context.Background(), userID, ChatRequest{Message: strings.Repeat("a", maxMessageLength+1)}); !errors.Is(err, ErrMessageTooLong) {
		t.Fatalf("expected ErrMessageTooLong, got %v", err)
	}
}
