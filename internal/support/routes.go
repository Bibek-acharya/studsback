package support

import "github.com/gin-gonic/gin"

func RegisterRoutes(r *gin.Engine, authMW, roleMW gin.HandlerFunc, h *Handler) {
	if h == nil {
		return
	}
	v1 := r.Group("/api/v1")
	{
		v1.POST("/support/tickets", authMW, h.CreateTicket)
		v1.GET("/support/tickets", authMW, h.ListTickets)
		v1.GET("/support/tickets/:id", authMW, h.GetTicket)
		v1.POST("/support/tickets/:id/messages", authMW, h.Reply)
		v1.GET("/support/tickets/:id/messages/:messageId/attachment", authMW, h.DownloadAttachment)

		v1.GET("/admin/support/tickets", authMW, roleMW, h.AdminList)
		v1.POST("/admin/support/tickets/:id/messages", authMW, roleMW, h.AdminReply)
		v1.PUT("/admin/support/tickets/:id/status", authMW, roleMW, h.AdminSetStatus)
	}
}
