package ai

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"studsphere/backend/internal/shared/config"

	"github.com/gin-gonic/gin"
)

// newChatTestRouter mounts the real AI routes, so the rate-limit test exercises
// the middleware wiring in RegisterRoutes instead of a hand-built copy of it.
func newChatTestRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)

	// NewService reads AppConfig, which must not be nil. Restored afterwards so
	// this test leaves the package's globals as it found them.
	prevConfig := config.AppConfig
	if prevConfig == nil {
		config.AppConfig = &config.Config{}
	}
	t.Cleanup(func() { config.AppConfig = prevConfig })

	router := gin.New()
	RegisterRoutes(router, NewHandler(NewService(nil)))
	return router
}

// TestChatRateLimited verifies POST /chat carries the rate limit: the sixth
// rapid request from one session is refused, another session is not, and
// requests without a session id fall back to the client IP.
func TestChatRateLimited(t *testing.T) {
	router := newChatTestRouter(t)

	post := func(sessionID string) *httptest.ResponseRecorder {
		body := `{"session_id":"` + sessionID + `"}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/ai/chat", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "10.0.0.1:1234"
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	// 20 requests/minute with a burst of 5: five requests spend the allowance
	// and the sixth is refused before it ever reaches the handler.
	for i := 0; i < 5; i++ {
		if w := post("sai_1"); w.Code == http.StatusTooManyRequests {
			t.Fatalf("request %d: status = 429, want it under the limit", i+1)
		}
	}
	if w := post("sai_1"); w.Code != http.StatusTooManyRequests {
		t.Fatalf("6th request: status = %d, want 429", w.Code)
	}

	// A different session has its own budget, even behind the same IP.
	if w := post("sai_2"); w.Code == http.StatusTooManyRequests {
		t.Errorf("different session: status = 429, want its own budget")
	}

	// Without a session id the client IP is the key, so one IP shares one
	// budget no matter what the body says.
	for i := 0; i < 5; i++ {
		if w := post(""); w.Code == http.StatusTooManyRequests {
			t.Fatalf("keyless request %d: status = 429, want it under the limit", i+1)
		}
	}
	if w := post(""); w.Code != http.StatusTooManyRequests {
		t.Errorf("6th keyless request: status = %d, want 429", w.Code)
	}
}
