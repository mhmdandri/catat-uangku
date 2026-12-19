package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newTestVerifier(t *testing.T, handler http.HandlerFunc) *TurnstileVerifier {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return &TurnstileVerifier{
		Secret:    "test-secret",
		Hostnames: map[string]struct{}{"uangku.mohaproject.tech": {}},
		Endpoint:  srv.URL,
		Client:    srv.Client(),
	}
}

func jsonReply(v any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
}

func TestTurnstileDisabledWhenNoSecret(t *testing.T) {
	v := &TurnstileVerifier{}
	if err := v.Verify(context.Background(), "", "", TurnstileActionSignup); err != nil {
		t.Fatalf("expected nil when disabled, got %v", err)
	}
}

func TestTurnstileRejectsEmptyAndOversizedToken(t *testing.T) {
	called := false
	v := newTestVerifier(t, func(w http.ResponseWriter, r *http.Request) { called = true })
	if err := v.Verify(context.Background(), "", "1.1.1.1", TurnstileActionSignup); err != ErrTurnstileFailed {
		t.Fatalf("empty token: expected ErrTurnstileFailed, got %v", err)
	}
	if err := v.Verify(context.Background(), strings.Repeat("a", 2049), "1.1.1.1", TurnstileActionSignup); err != ErrTurnstileFailed {
		t.Fatalf("oversized token: expected ErrTurnstileFailed, got %v", err)
	}
	if called {
		t.Fatal("siteverify must not be called for invalid tokens")
	}
}

func TestTurnstileRejectsWhenNoHostnamesConfigured(t *testing.T) {
	v := newTestVerifier(t, jsonReply(map[string]any{"success": true}))
	v.Hostnames = map[string]struct{}{}
	if err := v.Verify(context.Background(), "tok", "", TurnstileActionSignup); err != ErrTurnstileFailed {
		t.Fatalf("expected ErrTurnstileFailed, got %v", err)
	}
}

func TestTurnstileSuccess(t *testing.T) {
	v := newTestVerifier(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("secret") != "test-secret" || r.Form.Get("response") != "tok" || r.Form.Get("remoteip") != "1.1.1.1" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		jsonReply(map[string]any{"success": true, "action": "signup", "hostname": "uangku.mohaproject.tech"})(w, r)
	})
	if err := v.Verify(context.Background(), "tok", "1.1.1.1", TurnstileActionSignup); err != nil {
		t.Fatalf("expected success, got %v", err)
	}
}

func TestTurnstileRejectsBadResults(t *testing.T) {
	cases := map[string]map[string]any{
		"success false":  {"success": false, "action": "signup", "hostname": "uangku.mohaproject.tech", "error-codes": []string{"invalid-input-response"}},
		"wrong action":   {"success": true, "action": "login", "hostname": "uangku.mohaproject.tech"},
		"wrong hostname": {"success": true, "action": "signup", "hostname": "evil.example.com"},
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			v := newTestVerifier(t, jsonReply(body))
			if err := v.Verify(context.Background(), "tok", "", TurnstileActionSignup); err != ErrTurnstileFailed {
				t.Fatalf("expected ErrTurnstileFailed, got %v", err)
			}
		})
	}
}

func TestTurnstileLoginActionAndCrossActionRejected(t *testing.T) {
	v := newTestVerifier(t, jsonReply(map[string]any{
		"success":  true,
		"action":   "login",
		"hostname": "uangku.mohaproject.tech",
	}))
	if err := v.Verify(context.Background(), "tok", "1.1.1.1", TurnstileActionLogin); err != nil {
		t.Fatalf("expected login success, got %v", err)
	}
	if err := v.Verify(context.Background(), "tok", "1.1.1.1", TurnstileActionSignup); err != ErrTurnstileFailed {
		t.Fatalf("expected cross-action signup to fail, got %v", err)
	}
}

func TestTurnstileFailsClosedOnUpstreamError(t *testing.T) {
	v := newTestVerifier(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	if err := v.Verify(context.Background(), "tok", "", TurnstileActionSignup); err != ErrTurnstileFailed {
		t.Fatalf("expected ErrTurnstileFailed, got %v", err)
	}
}
