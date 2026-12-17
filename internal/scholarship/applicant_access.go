package scholarship

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"studsphere/backend/internal/notification"
	"studsphere/backend/internal/shared/response"
)

// requireApplicantAccount gates the applicant-facing routes to accounts from
// the users table. Ownership below is compared by numeric id, and institution
// and provider ids come from other tables, so without this an institution
// whose id equals a student's would pass as that student.
func requireApplicantAccount(c *gin.Context) {
	role := strings.ToLower(strings.TrimSpace(c.GetString("user_role")))
	id, _ := c.Get("user_id")
	uid, _ := id.(uint)
	kind, _, ok := notification.ResolveAccount(role, uid, 0)
	// "user" is the role older student tokens carry.
	if role == "user" {
		kind, ok = "user", true
	}
	if !ok || kind != "user" || uid == 0 {
		response.Error(c, http.StatusForbidden, "This is available to student accounts only")
		c.Abort()
		return
	}
	c.Next()
}
