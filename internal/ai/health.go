package ai

import (
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// healthWindow is how many recent chat outcomes the health snapshot covers.
const healthWindow = 500

// healthOutcome is one finished chat: how it ended and how long it took.
type healthOutcome struct {
	result string
	total  time.Duration
}

// healthBuffer is a fixed-size ring of the most recent chat outcomes. Its zero
// value is ready to use, so every Service records even when built by hand.
type healthBuffer struct {
	mu       sync.Mutex
	outcomes [healthWindow]healthOutcome
	next     int
	size     int
}

// record adds one finished chat to the ring, dropping the oldest when full.
// result is one of answer, fallback or error.
func (b *healthBuffer) record(result string, total time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.outcomes[b.next] = healthOutcome{result: result, total: total}
	b.next = (b.next + 1) % healthWindow
	if b.size < healthWindow {
		b.size++
	}
}

// healthSnapshot is the aggregate served by GET /api/v1/ai/health. Latencies
// are milliseconds over the outcomes currently in the window.
type healthSnapshot struct {
	Answers   int   `json:"answers"`
	Fallbacks int   `json:"fallbacks"`
	Errors    int   `json:"errors"`
	P50       int64 `json:"p50_ms"`
	P95       int64 `json:"p95_ms"`
	Max       int64 `json:"max_ms"`
}

// snapshot aggregates the outcomes currently in the window.
func (b *healthBuffer) snapshot() healthSnapshot {
	b.mu.Lock()
	recent := make([]healthOutcome, b.size)
	oldest := (b.next - b.size + healthWindow) % healthWindow
	for i := range recent {
		recent[i] = b.outcomes[(oldest+i)%healthWindow]
	}
	b.mu.Unlock()

	var snap healthSnapshot
	latencies := make([]time.Duration, 0, len(recent))
	for _, o := range recent {
		switch o.result {
		case "answer":
			snap.Answers++
		case "fallback":
			snap.Fallbacks++
		case "error":
			snap.Errors++
		}
		latencies = append(latencies, o.total)
	}
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	if n := len(latencies); n > 0 {
		snap.P50 = percentile(latencies, 50).Milliseconds()
		snap.P95 = percentile(latencies, 95).Milliseconds()
		snap.Max = latencies[n-1].Milliseconds()
	}
	return snap
}

// percentile returns the nearest-rank p-th percentile (p in 0..100) of sorted,
// which must be sorted ascending. It returns 0 when sorted is empty.
func percentile(sorted []time.Duration, p int) time.Duration {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	rank := (p*n + 99) / 100 // ceil(p/100 * n)
	if rank < 1 {
		rank = 1
	}
	if rank > n {
		rank = n
	}
	return sorted[rank-1]
}

// Health handles GET /api/v1/ai/health: aggregate chat outcomes and latency
// percentiles over the last 500 chats. It is public, read-only aggregate data;
// no question, answer or per-user content is ever included.
//
// Alert thresholds:
//   - latency: p95 above 5 s for 15 minutes
//   - fallbacks: fallback share above 30% over 100 requests
//   - errors: error rate above 5%
func (h *Handler) Health(c *gin.Context) {
	c.JSON(http.StatusOK, h.service.health.snapshot())
}
