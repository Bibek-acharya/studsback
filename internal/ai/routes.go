package ai

import (
	"time"

	"studsphere/backend/internal/shared/middleware"

	"github.com/gin-gonic/gin"
)

// The chat limit is 20 requests per minute with a burst of 5. The shared
// Limiter is a window counter rather than a token bucket, so the two numbers
// become the equivalent window: 5 requests per 15 seconds sustains 20/minute
// and never admits more than 5 at once.
const chatRateWindow = 15 * time.Second

// sessionIDKey reads session_id from the JSON body, replaying the body so the
// handler still binds it.
var sessionIDKey = middleware.JSONFieldKey("session_id")

// chatKey counts a chat request against its session id when the client sent
// one, and against the client IP otherwise. The two are prefixed differently so
// a session id can never collide with an IP in the shared key space.
func chatKey(c *gin.Context) string {
	if session := sessionIDKey(c); session != "" {
		return session
	}
	return "ip:" + middleware.ClientIPKey(c)
}

func RegisterRoutes(r *gin.Engine, h *Handler) {
	if h == nil {
		return
	}

	chatLimit := middleware.RateLimit(middleware.NewLimiter(5, chatRateWindow), chatKey)

	v1 := r.Group("/api/v1/ai")
	{
		v1.POST("/chat", chatLimit, h.Chat)
		v1.POST("/feedback", h.Feedback)
		v1.GET("/models", h.ListModels)
		v1.GET("/health", h.Health)
	}
}
