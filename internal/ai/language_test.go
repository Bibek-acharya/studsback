package ai

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"studsphere/backend/internal/shared/config"
)

func TestDetectLanguage(t *testing.T) {
	cases := map[string]lang{
		"Tell me about KIST College": langEnglish,
		"काठमाडौंमा BBA पढ्न कुन कलेज राम्रो छ?": langNepali,
		"bba padhna kati paisa lagcha?": langRomanizedNepali,
	}
	for msg, want := range cases {
		if got := detectLanguage(msg); got != want {
			t.Errorf("detectLanguage(%q) = %v, want %v", msg, got, want)
		}
	}
}

func TestTranslateForRetrievalPassesEnglishThrough(t *testing.T) {
	withPlanningModel(t)
	p := &fakeProvider{reply: "unused"}
	s := newFakeService(p)

	got := s.translateForRetrieval(context.Background(), "Tell me about KIST College", langEnglish)
	if got != "Tell me about KIST College" {
		t.Fatalf("got %q, want the message unchanged", got)
	}
	if p.calls != 0 {
		t.Fatalf("English message must not call the provider, calls = %d", p.calls)
	}
}

func TestTranslateForRetrievalTranslatesNonEnglish(t *testing.T) {
	withPlanningModel(t)
	s := newFakeService(&fakeProvider{reply: " Which college is good for BBA in Kathmandu? "})

	got := s.translateForRetrieval(context.Background(), "काठमाडौंमा BBA पढ्न कुन कलेज राम्रो छ?", langNepali)
	if got != "Which college is good for BBA in Kathmandu?" {
		t.Fatalf("got %q, want the trimmed English translation", got)
	}
}

func TestTranslateForRetrievalFallsBackOnError(t *testing.T) {
	withPlanningModel(t)
	s := newFakeService(failingProvider{err: errors.New("provider down")})

	msg := "bba padhna kati paisa lagcha?"
	if got := s.translateForRetrieval(context.Background(), msg, langRomanizedNepali); got != msg {
		t.Fatalf("got %q, want the original message on error", got)
	}
}

func TestSystemPromptAsksForTheStudentLanguage(t *testing.T) {
	s := &Service{}
	want := "Reply in the same language the student used (Nepali, Romanized Nepali, or English)."
	if prompt := s.buildSystemPrompt(""); !strings.Contains(prompt, want) {
		t.Fatalf("system prompt missing the language rule:\n%s", prompt)
	}
	if !strings.Contains(generalEducationPrompt, want) {
		t.Fatalf("general education prompt missing the language rule:\n%s", generalEducationPrompt)
	}
}

// A non-English message costs one translation call before the answer; the
// answer itself still uses the original message.
func TestChatTranslatesNonEnglishMessageForRetrieval(t *testing.T) {
	p := &fakeProvider{reply: "KIST College"}
	s := newFakeService(p)
	s.db = seededDB(t)
	prev := config.AppConfig
	config.AppConfig = &config.Config{LLMEnabled: true, LLMModel: "test-model", LLMChatTimeout: 5 * time.Second, AIRetrievalTimeout: 2 * time.Second, LLMMaxConcurrent: 1}
	t.Cleanup(func() { config.AppConfig = prev })

	var buf bytes.Buffer
	if err := s.Chat(context.Background(), &buf, ChatRequest{Message: "काठमाडौंमा BBA पढ्न कुन कलेज राम्रो छ?"}); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if p.calls != 2 {
		t.Fatalf("provider calls = %d, want 2 (translation then answer)", p.calls)
	}
}

// A Nepali general education question retrieves nothing, so classification
// decides the path: it must run on the translated message, because the English
// keyword rules would call the original off-topic and return the fixed scope
// reply instead of a general answer.
func TestChatClassifiesTranslatedNepaliGeneralQuestion(t *testing.T) {
	p := &fakeProvider{reply: "How to prepare for the entrance exam?"}
	s := newFakeService(p)
	s.db = seededDB(t)
	prev := config.AppConfig
	config.AppConfig = &config.Config{LLMEnabled: true, LLMModel: "test-model", LLMChatTimeout: 5 * time.Second, AIRetrievalTimeout: 2 * time.Second, LLMMaxConcurrent: 1}
	t.Cleanup(func() { config.AppConfig = prev })

	var buf bytes.Buffer
	if err := s.Chat(context.Background(), &buf, ChatRequest{Message: "इन्ट्रेन्स परीक्षाको तयारी कसरी गर्ने?"}); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	out := buf.String()
	if strings.Contains(out, "I help with colleges") {
		t.Fatalf("Nepali education question got the off-topic scope reply: %q", out)
	}
	if p.calls != 2 {
		t.Fatalf("provider calls = %d, want 2 (translation then general answer)", p.calls)
	}
}
