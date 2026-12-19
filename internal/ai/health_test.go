package ai

import (
	"bytes"
	"context"
	"testing"
	"time"

	"studsphere/backend/internal/shared/config"
)

func TestHealthSnapshot(t *testing.T) {
	var b healthBuffer
	b.record("answer", 1200*time.Millisecond)
	b.record("fallback", 23000*time.Millisecond)
	b.record("error", 45000*time.Millisecond)

	got := b.snapshot()
	if got.Answers != 1 || got.Fallbacks != 1 || got.Errors != 1 {
		t.Fatalf("counts = answers %d fallbacks %d errors %d, want 1/1/1", got.Answers, got.Fallbacks, got.Errors)
	}
	if got.P50 != 23000 || got.P95 != 45000 || got.Max != 45000 {
		t.Fatalf("latency = p50 %d p95 %d max %d, want 23000/45000/45000", got.P50, got.P95, got.Max)
	}
}

func TestChatRecordsHealthOutcomes(t *testing.T) {
	s := newFakeService(&fakeProvider{})
	config.AppConfig = &config.Config{LLMEnabled: true, LLMChatTimeout: time.Second, AIRetrievalTimeout: time.Second, LLMMaxConcurrent: 1}
	defer func() { config.AppConfig = nil }()

	var buf bytes.Buffer
	if err := s.Chat(context.Background(), &buf, ChatRequest{Message: "hi"}); err != nil {
		t.Fatalf("greeting chat: %v", err)
	}
	if err := s.Chat(context.Background(), &buf, ChatRequest{Message: "  "}); err == nil {
		t.Fatal("blank message should error")
	}

	got := s.health.snapshot()
	if got.Answers != 1 || got.Fallbacks != 0 || got.Errors != 1 {
		t.Fatalf("counts = answers %d fallbacks %d errors %d, want 1/0/1", got.Answers, got.Fallbacks, got.Errors)
	}
}

func TestPercentile(t *testing.T) {
	three := []time.Duration{1200, 23000, 45000}
	ten := []time.Duration{10, 20, 30, 40, 50, 60, 70, 80, 90, 100}

	tests := []struct {
		name   string
		sorted []time.Duration
		p      int
		want   time.Duration
	}{
		{name: "empty is zero", sorted: nil, p: 95, want: 0},
		{name: "one value is every percentile", sorted: []time.Duration{7}, p: 50, want: 7},
		{name: "p0 is the minimum", sorted: three, p: 0, want: 1200},
		{name: "p50 of three", sorted: three, p: 50, want: 23000},
		{name: "p95 of three is the maximum", sorted: three, p: 95, want: 45000},
		{name: "p100 is the maximum", sorted: three, p: 100, want: 45000},
		{name: "p50 of ten", sorted: ten, p: 50, want: 50},
		{name: "p90 of ten", sorted: ten, p: 90, want: 90},
		{name: "p95 of ten rounds up", sorted: ten, p: 95, want: 100},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := percentile(tt.sorted, tt.p); got != tt.want {
				t.Fatalf("percentile(%v, %d) = %v, want %v", tt.sorted, tt.p, got, tt.want)
			}
		})
	}
}
