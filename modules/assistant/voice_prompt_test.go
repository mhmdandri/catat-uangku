package assistant

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

func TestBuildSystemPromptForModeVoiceAddendum(t *testing.T) {
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	snapshot := map[string]any{"account_count": 1}

	chatPrompt := BuildSystemPromptForMode(now, snapshot, false)
	if strings.Contains(chatPrompt, "MODE PANGGILAN SUARA") {
		t.Fatal("voice addendum must not appear in chat mode prompt")
	}

	voicePrompt := BuildSystemPromptForMode(now, snapshot, true)
	for _, snippet := range []string{
		"MODE PANGGILAN SUARA",
		"maksimal 2 kalimat pendek",
		"Aturan daftar bullet di atas TIDAK berlaku",
		"Jangan gunakan markdown, bullet",
		"Ajukan paling banyak satu pertanyaan",
		"bisa salah dengar",
		"tombol Setujui atau Batal",
		"Rp3.002.500",
		"Jangan menawarkan quick link",
		"compare_periods",
	} {
		if !strings.Contains(voicePrompt, snippet) {
			t.Fatalf("voice prompt missing %q", snippet)
		}
	}
}

func TestServiceUsesVoicePromptOnlyWhenVoiceMode(t *testing.T) {
	userID := uuid.New()
	llm := &recordingLLMClient{responses: []CompletionResult{{Content: "Halo, Nata siap bantu."}}}
	svc := NewService(llm, &fakeExecutor{}, NewRateLimiter(10), 2048)

	if _, err := svc.Chat(context.Background(), userID, ChatRequest{Message: "halo", VoiceMode: true}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(llm.requests) == 0 || len(llm.requests[0].Messages) == 0 {
		t.Fatal("expected recorded completion request with system prompt")
	}
	systemContent, _ := llm.requests[0].Messages[0].Content.(string)
	if !strings.Contains(systemContent, "MODE PANGGILAN SUARA") {
		t.Fatalf("voice_mode=true should append voice addendum, got prompt tail: %q", systemContent[len(systemContent)-120:])
	}

	llm2 := &recordingLLMClient{responses: []CompletionResult{{Content: "Halo."}}}
	svc2 := NewService(llm2, &fakeExecutor{}, NewRateLimiter(10), 2048)
	if _, err := svc2.Chat(context.Background(), userID, ChatRequest{Message: "halo"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	chatSystemContent, _ := llm2.requests[0].Messages[0].Content.(string)
	if strings.Contains(chatSystemContent, "MODE PANGGILAN SUARA") {
		t.Fatal("chat mode must not include voice addendum")
	}
}

func TestSystemPromptStaysCompact(t *testing.T) {
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	snapshot := map[string]any{"account_count": 1}
	base := BuildSystemPromptForMode(now, snapshot, false)
	voice := BuildSystemPromptForMode(now, snapshot, true)
	if n := utf8.RuneCountInString(base); n > 12000 {
		t.Fatalf("base system prompt too long: %d runes (target <= 12000)", n)
	}
	if n := utf8.RuneCountInString(voice); n > 13500 {
		t.Fatalf("voice system prompt too long: %d runes (target <= 13500)", n)
	}
}

func TestSystemPromptUsesDraftWording(t *testing.T) {
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	snapshot := map[string]any{"account_count": 1}
	for _, voice := range []bool{false, true} {
		prompt := BuildSystemPromptForMode(now, snapshot, voice)
		if strings.Contains(strings.ToLower(prompt), "kartu konfirmasi") {
			t.Fatalf("voice=%v: prompt masih menyebut kartu konfirmasi", voice)
		}
		for _, snippet := range []string{"draf pengeluaran", "draf pemasukan", "draf transfer", "kartu draf"} {
			if !strings.Contains(prompt, snippet) {
				t.Fatalf("voice=%v: prompt tidak menyebut %q", voice, snippet)
			}
		}
	}
}
