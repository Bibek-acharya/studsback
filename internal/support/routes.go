package support

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"studsphere/backend/internal/notification"
	"studsphere/backend/internal/shared/response"
)

// requireUserAccount admits only callers whose JWT identifies a row in users.
// Institution and provider logins sign IDs from other tables into user_id, so
// without this gate institution 5 would own student 5's tickets.
func requireUserAccount(c *gin.Context) {
	role, _ := c.Get("user_role")
	r, _ := role.(string)
	uid := getUserID(c)
	pid, _ := c.Get("provider_id")
	p, _ := pid.(uint)
	if kind, _, ok := notification.ResolveAccount(strings.ToLower(strings.TrimSpace(r)), uid, p); !ok || kind != "user" {
		response.Error(c, http.StatusForbidden, "Help & Support is available to student accounts only")
		c.Abort()
		return
	}
	c.Next()
}

func RegisterRoutes(r *gin.Engine, authMW, roleMW gin.HandlerFunc, h *Handler) {
	if h == nil {
		return
	}
	v1 := r.Group("/api/v1")
	{
		v1.POST("/support/tickets", authMW, requireUserAccount, h.CreateTicket)
		v1.GET("/support/tickets", authMW, requireUserAccount, h.ListTickets)
		v1.GET("/support/tickets/:id", authMW, requireUserAccount, h.GetTicket)
		v1.POST("/support/tickets/:id/messages", authMW, requireUserAccount, h.Reply)
		v1.GET("/support/tickets/:id/messages/:messageId/attachment", authMW, requireUserAccount, h.DownloadAttachment)

		v1.GET("/admin/support/tickets", authMW, roleMW, h.AdminList)
		v1.GET("/admin/support/tickets/:id", authMW, roleMW, h.AdminGetTicket)
		v1.GET("/admin/support/tickets/:id/messages/:messageId/attachment", authMW, roleMW, h.AdminDownloadAttachment)
		v1.POST("/admin/support/tickets/:id/messages", authMW, roleMW, h.AdminReply)
		v1.PUT("/admin/support/tickets/:id/status", authMW, roleMW, h.AdminSetStatus)
	}
}
