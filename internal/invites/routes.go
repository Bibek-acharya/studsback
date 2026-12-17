package invites

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"studsphere/backend/internal/notification"
	"studsphere/backend/internal/shared/httpx"
	"studsphere/backend/internal/shared/middleware"
)

// requireStudent admits only callers whose JWT identifies a row in users.
// Institution and provider logins sign IDs from other tables into user_id, so
// without this gate institution 5 would own student 5's invites.
func requireStudent(c *gin.Context) {
	uid, ok := httpx.CurrentUserID(c)
	if !ok || uid == 0 {
		refuse(c, http.StatusUnauthorized, "unauthorized", "Authentication required")
		c.Abort()
		return
	}
	role, _ := c.Get("user_role")
	r, _ := role.(string)
	pid, _ := c.Get("provider_id")
	p, _ := pid.(uint)
	if kind, _, ok := notification.ResolveAccount(strings.ToLower(strings.TrimSpace(r)), uid, p); !ok || kind != "user" {
		refuse(c, http.StatusForbidden, "forbidden", "Email invites are available to student accounts only")
		c.Abort()
		return
	}
	c.Next()
}

// RegisterRoutes mounts the student invite endpoints and the public opt-out
// endpoint. It mounts nothing when the handler has no token secret.
func RegisterRoutes(r *gin.Engine, authMW gin.HandlerFunc, h *Handler) {
	if h == nil || !h.svc.enabled() {
		return
	}
	// One counter for both routes: each of them can put mail in the queue.
	perIP := middleware.RateLimit(middleware.NewLimiter(30, time.Hour), middleware.ClientIPKey)
	g := r.Group("/api/v1/referrals/invites", authMW, requireStudent)
	g.GET("", h.List)
	g.POST("", perIP, h.Send)
	g.POST("/:id/resend", perIP, h.Resend)
	g.DELETE("/:id", h.Cancel)

	r.POST("/api/v1/invites/opt-out",
		middleware.RateLimit(middleware.NewLimiter(optOutPerIPHourly, time.Hour), middleware.ClientIPKey),
		h.OptOut)
}
