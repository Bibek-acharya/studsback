package notification

import (
	"testing"
	"time"
)

func TestSummarizeAggregate(t *testing.T) {
	cases := []struct {
		names []string
		total int
		want  string
	}{
		{nil, 0, "Someone"},
		{[]string{""}, 1, "Someone"},
		{[]string{"Alice"}, 1, "Alice"},
		{[]string{"Alice", "Bob"}, 2, "Alice and Bob"},
		{[]string{"Alice", "Bob"}, 3, "Alice, Bob and 1 more"},
		{[]string{"Alice", "Bob"}, 10, "Alice, Bob and 8 more"},
		{[]string{"Alice"}, 2, "Alice and 1 more"},
	}
	for _, c := range cases {
		if got := summarizeAggregate(c.names, c.total); got != c.want {
			t.Errorf("summarizeAggregate(%v, %d) = %q, want %q", c.names, c.total, got, c.want)
		}
	}
}

func TestAggregateOccurrenceKeyIsDayBucketed(t *testing.T) {
	late := time.Date(2026, 12, 8, 23, 59, 0, 0, time.UTC)
	nextDay := late.Add(2 * time.Minute)
	if got := aggregateOccurrenceKey("forum_like:1", late); got != "agg:forum_like:1:20261208" {
		t.Fatalf("key = %q", got)
	}
	if aggregateOccurrenceKey("forum_like:1", late) == aggregateOccurrenceKey("forum_like:1", nextDay) {
		t.Fatal("a new UTC day must start a new group")
	}
}
