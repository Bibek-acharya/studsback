package ai

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"studsphere/backend/internal/shared/config"
)

func TestAnswerCacheExpires(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	c := newAnswerCache(30*time.Minute, func() time.Time { return now })
	c.Set("csit colleges", "answer")
	if _, ok := c.Get("csit colleges"); !ok {
		t.Fatal("expected a hit")
	}
	now = now.Add(31 * time.Minute)
	if _, ok := c.Get("csit colleges"); ok {
		t.Fatal("expected the entry to expire")
	}
}

func TestAnswerCacheEvictsOldestAtCapacity(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	c := newAnswerCache(time.Hour, func() time.Time { return now })
	for i := 0; i < maxAnswerCacheEntries; i++ {
		c.Set(fmt.Sprintf("question %d", i), "answer")
		now = now.Add(time.Second)
	}
	c.Set("newest", "answer")
	if _, ok := c.Get("question 0"); ok {
		t.Fatal("oldest entry should be evicted at capacity")
	}
	if _, ok := c.Get("newest"); !ok {
		t.Fatal("new entry should be stored")
	}
}

func TestAnswerCacheKeyNormalizesMessageAndPlan(t *testing.T) {
	a := answerCacheKey("  Which   CSIT colleges? ", queryPlan{Terms: []string{"csit", "colleges"}})
	b := answerCacheKey("which csit colleges?", queryPlan{Terms: []string{"csit", "colleges"}})
	if a != b {
		t.Fatalf("cosmetic differences split the key: %q vs %q", a, b)
	}
	c := answerCacheKey("which csit colleges?", queryPlan{Terms: []string{"csit", "colleges"}, Location: "Kathmandu"})
	if a == c {
		t.Fatal("resolved plan terms must change the key")
	}
}

// newCachedChatService builds a Chat-ready service with config and a seeded
// database, so caching tests differ only in their provider.
func newCachedChatService(t *testing.T, p Provider) *Service {
	t.Helper()
	s := newFakeService(p)
	s.db = seededDB(t)
	prev := config.AppConfig
	config.AppConfig = &config.Config{LLMEnabled: true, LLMChatTimeout: 5 * time.Second, AIRetrievalTimeout: 2 * time.Second, LLMMaxConcurrent: 1}
	t.Cleanup(func() { config.AppConfig = prev })
	return s
}

func TestChatServesRepeatedDatabaseQuestionFromCache(t *testing.T) {
	p := &fakeProvider{reply: `{"answer":"KIST offers BIT [College: KIST College]","sources":["College: KIST College"]}`}
	s := newCachedChatService(t, p)

	// The question names its own entity, so planning resolves the same plan on
	// both asks and the second one can hit the first one's entry.
	var first, second bytes.Buffer
	if err := s.Chat(context.Background(), &first, ChatRequest{Message: "KIST college Kathmandu"}); err != nil {
		t.Fatalf("first Chat: %v", err)
	}
	if err := s.Chat(context.Background(), &second, ChatRequest{Message: "KIST college Kathmandu"}); err != nil {
		t.Fatalf("second Chat: %v", err)
	}
	if p.calls != 1 {
		t.Fatalf("provider calls = %d, want 1 (second answer from cache)", p.calls)
	}
	if !strings.Contains(second.String(), "KIST offers BIT") {
		t.Fatalf("cached answer missing from second reply: %q", second.String())
	}
}

func TestChatDoesNotCacheGeneralEducationAnswer(t *testing.T) {
	p := &fakeProvider{reply: "BBA leans management; BBS is broader business study. Check the official notice or the college's page for exact dates and fees."}
	s := newCachedChatService(t, p)

	var buf bytes.Buffer
	for i := 0; i < 2; i++ {
		if err := s.Chat(context.Background(), &buf, ChatRequest{Message: "What is the difference between BBA and BBS?"}); err != nil {
			t.Fatalf("Chat %d: %v", i, err)
		}
	}
	if p.calls != 2 {
		t.Fatalf("provider calls = %d, want 2 (general answers are never cached)", p.calls)
	}
}

func TestChatDoesNotCacheValidationFallback(t *testing.T) {
	p := &fakeProvider{reply: `{"answer":"MIT is great [College: MIT]","sources":["College: MIT"]}`}
	s := newCachedChatService(t, p)

	// The question names its own entity, so both asks plan the same key and a
	// wrongly cached fallback would be served on the second one.
	var buf bytes.Buffer
	for i := 0; i < 2; i++ {
		if err := s.Chat(context.Background(), &buf, ChatRequest{Message: "KIST college Kathmandu"}); err != nil {
			t.Fatalf("Chat %d: %v", i, err)
		}
	}
	if p.calls != 2 {
		t.Fatalf("provider calls = %d, want 2 (a validation fallback is not a database answer)", p.calls)
	}
}

func TestChatDoesNotCacheUnvalidatedParseFailure(t *testing.T) {
	// A reply that is not valid JSON is shown raw, but it never passed citation
	// validation, so it must not be replayed to other students from the cache.
	p := &fakeProvider{reply: "KIST offers BIT."}
	s := newCachedChatService(t, p)

	var buf bytes.Buffer
	for i := 0; i < 2; i++ {
		if err := s.Chat(context.Background(), &buf, ChatRequest{Message: "KIST college Kathmandu"}); err != nil {
			t.Fatalf("Chat %d: %v", i, err)
		}
	}
	if p.calls != 2 {
		t.Fatalf("provider calls = %d, want 2 (an unvalidated raw reply is not cached)", p.calls)
	}
}
