package mailer

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMailAPIMailer_GroupInvitationStrictContractAndEscaping(t *testing.T) {
	var receivedAPIKey string
	var receivedBody map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		receivedAPIKey = r.Header.Get("X-API-Key")
		if r.Header.Get("Authorization") != "" {
			t.Errorf("did not expect Authorization header")
		}
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		var strict struct {
			To        string `json:"to"`
			Subject   string `json:"subject"`
			Text      string `json:"text"`
			HTML      string `json:"html"`
			FromEmail string `json:"from_email"`
			FromName  string `json:"from_name"`
		}
		if err := dec.Decode(&strict); err != nil {
			http.Error(w, "unknown field: "+err.Error(), http.StatusBadRequest)
			return
		}
		receivedBody = map[string]any{
			"to":         strict.To,
			"subject":    strict.Subject,
			"text":       strict.Text,
			"html":       strict.HTML,
			"from_email": strict.FromEmail,
			"from_name":  strict.FromName,
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"success"}`))
	}))
	defer server.Close()

	t.Setenv("MAIL_API_URL", server.URL)
	t.Setenv("MAIL_API_KEY", "invite-key-999")
	t.Setenv("MAIL_FROM_EMAIL", "no-reply@mohaproject.tech")
	t.Setenv("MAIL_FROM_NAME", "CatatUangku")
	t.Setenv("FRONTEND_URL", "https://uangku.mohaproject.tech/")

	m := NewMailAPIMailer()
	inviteURL := BuildGroupInvitationURL("tok-123", "grp-456")
	expectedURL := "https://uangku.mohaproject.tech/dashboard/groups?accept_token=tok-123&group_id=grp-456"
	if inviteURL != expectedURL {
		t.Fatalf("expected %q, got %q", expectedURL, inviteURL)
	}

	err := m.SendGroupInvitation(context.Background(), GroupInvitationEmailParams{
		ToEmail:        "invitee@example.com",
		GroupName:      `Keluarga <script>alert(1)</script>`,
		InviterName:    "Andri",
		Role:           "admin",
		InviteURL:      inviteURL,
		Token:          "tok-123",
		ExpiresAt:      time.Date(2026, 12, 22, 11, 0, 0, 0, time.UTC),
		ExpiresInHours: 48,
	})
	if err != nil {
		t.Fatalf("SendGroupInvitation failed: %v", err)
	}
	if receivedAPIKey != "invite-key-999" {
		t.Fatalf("expected X-API-Key invite-key-999, got %q", receivedAPIKey)
	}
	if receivedBody["to"] != "invitee@example.com" {
		t.Fatalf("unexpected recipient: %v", receivedBody["to"])
	}
	htmlBody := receivedBody["html"].(string)
	textBody := receivedBody["text"].(string)

	if strings.Contains(htmlBody, "<script>") {
		t.Fatalf("expected HTML escaping for group name, got unescaped script tag")
	}
	if !strings.Contains(htmlBody, "&lt;script&gt;") {
		t.Fatalf("expected escaped group name in HTML body")
	}
	if !strings.Contains(htmlBody, "tok-123") || !strings.Contains(textBody, "tok-123") {
		t.Fatalf("expected manual token in both HTML and text body")
	}
	if !strings.Contains(htmlBody, "48 jam") || !strings.Contains(textBody, "48 jam") {
		t.Fatalf("expected 48 jam expiry note in email")
	}
	if !strings.Contains(htmlBody, "Admin") || !strings.Contains(htmlBody, "Andri") {
		t.Fatalf("expected inviter name and role label in email")
	}
	if !strings.Contains(htmlBody, "accept_token=tok-123&amp;group_id=grp-456") {
		t.Fatalf("expected escaped invitation URL in HTML body: %s", htmlBody)
	}
}

func TestMailAPIMailer_NotConfiguredReturnsSentinel(t *testing.T) {
	t.Setenv("MAIL_API_URL", "")
	m := NewMailAPIMailer()

	if m.IsConfigured() {
		t.Fatalf("expected IsConfigured false")
	}
	err := m.SendGroupInvitation(context.Background(), GroupInvitationEmailParams{
		ToEmail:   "test@example.com",
		GroupName: "Grup A",
		Token:     "secret-token",
	})
	if !errors.Is(err, ErrMailerNotConfigured) {
		t.Fatalf("expected ErrMailerNotConfigured, got %v", err)
	}
}

func TestMailAPIMailer_RetriesTransient5xxAndDoesNotLeakToken(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		if n == 1 {
			http.Error(w, "temporary upstream failure", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	t.Setenv("MAIL_API_URL", server.URL)
	m := NewMailAPIMailer()

	if err := m.SendGroupInvitation(context.Background(), GroupInvitationEmailParams{
		ToEmail:   "u@example.com",
		GroupName: "Grup B",
		InviteURL: "https://example.com/dashboard/groups?accept_token=super-secret-token",
		Token:     "super-secret-token",
	}); err != nil {
		t.Fatalf("expected retry to succeed, got %v", err)
	}
	if attempts.Load() != 2 {
		t.Fatalf("expected 2 attempts, got %d", attempts.Load())
	}

	// Now verify persistent 500 error does not leak token
	failServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "internal error", http.StatusInternalServerError)
	}))
	defer failServer.Close()

	t.Setenv("MAIL_API_URL", failServer.URL)
	failMailer := NewMailAPIMailer()
	err := failMailer.SendGroupInvitation(context.Background(), GroupInvitationEmailParams{
		ToEmail:   "u@example.com",
		GroupName: "Grup B",
		InviteURL: "https://example.com/dashboard/groups?accept_token=super-secret-token",
		Token:     "super-secret-token",
	})
	if err == nil {
		t.Fatalf("expected error on persistent 500")
	}
	if strings.Contains(err.Error(), "super-secret-token") {
		t.Fatalf("error message leaked token: %v", err)
	}
}
